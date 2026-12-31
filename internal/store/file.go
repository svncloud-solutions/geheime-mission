package store

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/svncloud-solutions/geheime-mission/internal/game"
)

const (
	ext    = ".json"
	tmpExt = ".tmp"
)

// File hält alle Spiele im Arbeitsspeicher und sichert jedes in einer eigenen JSON-Datei.
type File struct {
	dir string
	max int
	now func() time.Time
	log *slog.Logger

	mu    sync.RWMutex // schützt games, nie zusammen mit einem Schreibvorgang gehalten
	games map[string]*entry
}

type entry struct {
	mu   sync.RWMutex
	g    *game.Game // wird nur als Ganzes ersetzt, nie verändert
	gone bool
}

var _ Store = (*File)(nil)

// Open lädt alle Spiele aus dir. Defekte Dateien werden gemeldet und übersprungen.
func Open(dir string, max int, now func() time.Time, log *slog.Logger) (*File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("store: Datenverzeichnis: %w", err)
	}
	f := &File{dir: dir, max: max, now: now, log: log, games: map[string]*entry{}}

	// Lieber jetzt scheitern als beim ersten Spiel.
	probe := filepath.Join(dir, "schreibtest"+tmpExt)
	if err := os.WriteFile(probe, nil, 0o600); err != nil {
		return nil, fmt.Errorf("store: Datenverzeichnis ist nicht beschreibbar: %w", err)
	}

	files, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("store: Datenverzeichnis: %w", err)
	}
	broken := 0
	for _, d := range files {
		path := filepath.Join(dir, d.Name())
		switch {
		case d.IsDir():
		case strings.HasSuffix(d.Name(), tmpExt):
			// Rest eines abgebrochenen Schreibvorgangs, die eigentliche Datei ist unversehrt.
			_ = os.Remove(path)
		case strings.HasSuffix(d.Name(), ext):
			g, err := load(path, strings.TrimSuffix(d.Name(), ext))
			if err != nil {
				broken++
				log.Error("defekte Spieldatei übersprungen", "file", shorten(d.Name()), "error", withoutPath(err))
				f.dropOld(path, d)
				continue
			}
			f.games[g.ID] = &entry{g: g}
		}
	}
	log.Info("Spiele geladen", "games", len(f.games), "broken", broken)
	if _, err := f.Sweep(); err != nil {
		log.Error("Aufräumen beim Start", "error", err)
	}
	return f, nil
}

// dropOld entfernt defekte Dateien, die älter sind, als ein Spiel leben kann.
func (f *File) dropOld(path string, d fs.DirEntry) {
	if info, err := d.Info(); err == nil && f.now().Sub(info.ModTime()) > game.MaxLife {
		_ = os.Remove(path)
	}
}

func load(path, id string) (*game.Game, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	g := &game.Game{}
	if err := json.Unmarshal(data, g); err != nil {
		return nil, err
	}
	if g.ID != id || !game.ValidID(id) {
		return nil, errors.New("store: Inhalt passt nicht zum Dateinamen")
	}
	if err := g.Check(); err != nil {
		return nil, err
	}
	return g, nil
}

func (f *File) find(id string) (*entry, error) {
	f.mu.RLock()
	defer f.mu.RUnlock()
	e, ok := f.games[id]
	if !ok {
		return nil, ErrNotFound
	}
	return e, nil
}

// alive setzt voraus, dass e gesperrt ist.
func (f *File) alive(e *entry) bool { return !e.gone && !e.g.Expired(f.now()) }

// Create legt ein neues Spiel ab.
func (f *File) Create(g *game.Game) error {
	e := &entry{g: g.Clone()}
	e.mu.Lock()
	defer e.mu.Unlock()

	f.mu.Lock()
	if len(f.games) >= f.max {
		f.mu.Unlock()
		return ErrFull
	}
	f.games[g.ID] = e
	f.mu.Unlock()

	if err := f.write(e.g); err != nil {
		e.gone = true
		f.mu.Lock()
		delete(f.games, g.ID)
		f.mu.Unlock()
		return err
	}
	return nil
}

// View ruft fn mit dem aktuellen Stand auf.
func (f *File) View(id string, fn func(*game.Game)) error {
	e, err := f.find(id)
	if err != nil {
		return err
	}
	e.mu.RLock()
	defer e.mu.RUnlock()
	if !f.alive(e) {
		return ErrNotFound
	}
	fn(e.g)
	return nil
}

// Each ruft fn nacheinander mit jedem Spiel auf.
func (f *File) Each(fn func(*game.Game)) {
	for _, id := range f.ids() {
		_ = f.View(id, fn) // inzwischen abgelaufene Spiele entfallen
	}
}

func (f *File) ids() []string {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return slices.Collect(maps.Keys(f.games))
}

// Update verändert ein Spiel atomar und sichert es.
func (f *File) Update(id string, fn func(*game.Game) error) error {
	e, err := f.find(id)
	if err != nil {
		return err
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if !f.alive(e) {
		return ErrNotFound
	}
	next := e.g.Clone()
	fnErr := fn(next)
	if next.Rev == e.g.Rev {
		return fnErr
	}
	if err := f.write(next); err != nil {
		return err
	}
	e.g = next
	return fnErr
}

// Sweep entfernt abgelaufene Spiele aus Speicher und Dateisystem.
func (f *File) Sweep() (int, error) {
	n := 0
	var errs []error
	for _, id := range f.ids() {
		removed, err := f.remove(id)
		if err != nil {
			errs = append(errs, err)
		}
		if removed {
			n++
		}
	}
	return n, errors.Join(errs...)
}

func (f *File) remove(id string) (bool, error) {
	e, err := f.find(id)
	if err != nil {
		return false, nil
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.gone || !e.g.Expired(f.now()) {
		return false, nil
	}
	// Scheitert das Löschen, bleibt der Eintrag für den nächsten Lauf stehen.
	if err := os.Remove(f.path(id)); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, fmt.Errorf("store: löschen: %w", withoutPath(err))
	}
	e.gone = true
	f.mu.Lock()
	delete(f.games, id)
	f.mu.Unlock()
	return true, nil
}

// Len ist die Anzahl der verwahrten Spiele.
func (f *File) Len() int {
	f.mu.RLock()
	defer f.mu.RUnlock()
	return len(f.games)
}

func (f *File) path(id string) string { return filepath.Join(f.dir, id+ext) }

// write ersetzt die Datei atomar. Der Aufrufer hält die Sperre des Spiels,
// deshalb genügt ein fester Name für die temporäre Datei.
func (f *File) write(g *game.Game) error {
	data, err := json.Marshal(g)
	if err != nil {
		return fmt.Errorf("store: kodieren: %w", err)
	}
	tmp := f.path(g.ID) + tmpExt
	if err := writeSync(tmp, data); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store: sichern: %w", withoutPath(err))
	}
	if err := os.Rename(tmp, f.path(g.ID)); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("store: sichern: %w", withoutPath(err))
	}
	// Ab hier gilt der neue Stand. Das Verzeichnis zu synchronisieren macht das
	// Umbenennen absturzsicher; nicht jedes Dateisystem kann das.
	if d, err := os.Open(f.dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}

func writeSync(path string, data []byte) error {
	w, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	_, err = w.Write(data)
	return errors.Join(err, w.Sync(), w.Close())
}

// shorten kürzt eine Spiel-ID für das Log. Die volle ID ist das Zugangsgeheimnis.
func shorten(id string) string { return id[:min(4, len(id))] + "…" }

// withoutPath entfernt den Dateipfad aus Fehlern, denn er enthält die Spiel-ID.
func withoutPath(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return fmt.Errorf("%s: %w", pe.Op, pe.Err)
	}
	var le *os.LinkError
	if errors.As(err, &le) {
		return fmt.Errorf("%s: %w", le.Op, le.Err)
	}
	return err
}
