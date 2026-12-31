package store

import (
	"bytes"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/svncloud-solutions/geheime-mission/internal/game"
	"github.com/svncloud-solutions/geheime-mission/internal/missions"
)

type clock struct{ ns atomic.Int64 }

func newClock() *clock {
	c := &clock{}
	c.ns.Store(time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC).UnixNano())
	return c
}
func (c *clock) Now() time.Time        { return time.Unix(0, c.ns.Load()).UTC() }
func (c *clock) Add(d time.Duration)   { c.ns.Add(int64(d)) }
func quiet() *slog.Logger              { return slog.New(slog.DiscardHandler) }
func files(t *testing.T, d string) int { t.Helper(); f, _ := os.ReadDir(d); return len(f) }

func open(t *testing.T, dir string, c *clock) *File {
	t.Helper()
	f, err := Open(dir, 10, c.Now, quiet())
	if err != nil {
		t.Fatal(err)
	}
	return f
}

func create(t *testing.T, f *File, c *clock) string {
	t.Helper()
	g, err := game.New([]string{"Anna", "Ben", "Cem", "Dana"}, c.Now().Add(3*time.Hour), c.Now(), missions.Options{Year: 2026})
	if err != nil {
		t.Fatal(err)
	}
	if err := f.Create(g); err != nil {
		t.Fatal(err)
	}
	return g.ID
}

func get(t *testing.T, f *File, id string) (g *game.Game) {
	t.Helper()
	if err := f.View(id, func(x *game.Game) { g = x.Clone() }); err != nil {
		t.Fatal(err)
	}
	return g
}

func TestConcurrentClaimHasOneWinner(t *testing.T) {
	c := newClock()
	f := open(t, t.TempDir(), c)
	id := create(t, f, c)
	var won, lost atomic.Int32
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			err := f.Update(id, func(g *game.Game) error { _, err := g.Claim(0, "", ""); return err })
			switch {
			case err == nil:
				won.Add(1)
			case errors.Is(err, game.ErrTaken):
				lost.Add(1)
			default:
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 || lost.Load() != 49 {
		t.Errorf("%d Gewinner, %d Verlierer", won.Load(), lost.Load())
	}
}

func TestConcurrentStartDrawsOnce(t *testing.T) {
	c := newClock()
	f := open(t, t.TempDir(), c)
	id := create(t, f, c)
	l, err := missions.Load("")
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		if err := f.Update(id, func(g *game.Game) error { _, err := g.Claim(i, "", ""); return err }); err != nil {
			t.Fatal(err)
		}
	}
	before := get(t, f, id).Rev
	var draws sync.Map
	var wg sync.WaitGroup
	for range 50 {
		wg.Go(func() {
			if err := f.Update(id, func(g *game.Game) error {
				err := g.Start(l, time.Time{}, c.Now())
				draws.Store(fmt.Sprint(g.Players[0].Missions, g.Players[3].Missions), true)
				return err
			}); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	n := 0
	draws.Range(func(any, any) bool { n++; return true })
	g := get(t, f, id)
	if n != 1 || g.Rev != before+1 {
		t.Errorf("%d Auslosungen, Rev %d nach %d", n, g.Rev, before)
	}
	seen := map[string]bool{}
	for _, p := range g.Players {
		for _, m := range p.Missions {
			if seen[m.Text] {
				t.Errorf("%s doppelt", m.Text)
			}
			seen[m.Text] = true
		}
	}
}

func TestReloadKeepsEverything(t *testing.T) {
	c, dir := newClock(), t.TempDir()
	f := open(t, dir, c)
	id := create(t, f, c)
	var tok string
	err := f.Update(id, func(g *game.Game) (err error) {
		if tok, err = g.Claim(1, "", "k"); err != nil {
			return err
		}
		if _, err = g.Claim(2, "", ""); err != nil {
			return err
		}
		l, err := missions.Load("")
		if err != nil {
			return err
		}
		return g.Start(l, time.Time{}, c.Now())
	})
	if err != nil {
		t.Fatal(err)
	}
	want := get(t, f, id)
	got := get(t, open(t, dir, c), id)
	if !reflect.DeepEqual(want, got) {
		t.Errorf("nach dem Neustart anders:\n%+v\n%+v", want, got)
	}
	if got.PlayerByToken(tok) != 1 {
		t.Error("Anmeldung ging verloren")
	}
	raw, err := os.ReadFile(filepath.Join(dir, id+ext))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), tok) {
		t.Error("Sitzungstoken liegt im Klartext in der Datei")
	}
}

func TestExpiredGamesDisappear(t *testing.T) {
	c, dir := newClock(), t.TempDir()
	f := open(t, dir, c)
	id := create(t, f, c)
	c.Add(game.Validity)
	if err := f.View(id, func(*game.Game) {}); !errors.Is(err, ErrNotFound) {
		t.Errorf("View vor dem Aufräumen: %v", err)
	}
	if err := f.Update(id, func(*game.Game) error { t.Error("fn aufgerufen"); return nil }); !errors.Is(err, ErrNotFound) {
		t.Errorf("Update vor dem Aufräumen: %v", err)
	}
	if n, err := f.Sweep(); n != 1 || err != nil {
		t.Errorf("Sweep: %d %v", n, err)
	}
	if f.Len() != 0 || files(t, dir) != 0 {
		t.Errorf("%d Spiele, %d Dateien übrig", f.Len(), files(t, dir))
	}
}

func TestSweepKeepsLiveGamesAndRunsOnOpen(t *testing.T) {
	c, dir := newClock(), t.TempDir()
	f := open(t, dir, c)
	create(t, f, c)
	c.Add(game.Validity - time.Hour)
	young := create(t, f, c)
	c.Add(time.Hour)
	f = open(t, dir, c)
	if f.Len() != 1 || files(t, dir) != 1 {
		t.Errorf("%d Spiele, %d Dateien", f.Len(), files(t, dir))
	}
	get(t, f, young)
}

func TestBrokenFilesAreSkippedAndReported(t *testing.T) {
	c, dir := newClock(), t.TempDir()
	f := open(t, dir, c)
	id := create(t, f, c)
	broken, empty, stolen := game.NewID(), game.NewID(), game.NewID()
	good, _ := os.ReadFile(filepath.Join(dir, id+ext))
	for name, data := range map[string][]byte{
		broken + ext:      good[:len(good)/2],
		empty + ext:       []byte("{}"),
		stolen + ext:      good,
		id + ext + tmpExt: []byte("halb"),
		"notiz.txt":       []byte("fremd"),
	} {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	old := time.Now().Add(-1000 * time.Hour)
	if err := os.Chtimes(filepath.Join(dir, broken+ext), old, old); err != nil {
		t.Fatal(err)
	}
	var log bytes.Buffer
	f, err := Open(dir, 10, time.Now, slog.New(slog.NewJSONHandler(&log, nil)))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(log.String(), "übersprungen") != 3 {
		t.Errorf("Log: %s", log.String())
	}
	for _, x := range []string{id, broken, empty, stolen} {
		if strings.Contains(log.String(), x) {
			t.Error("vollständige Spiel-ID im Log")
		}
	}
	if _, err := os.Stat(filepath.Join(dir, broken+ext)); !errors.Is(err, os.ErrNotExist) {
		t.Error("alte defekte Datei liegt noch da")
	}
	if _, err := os.Stat(filepath.Join(dir, "notiz.txt")); err != nil {
		t.Error("fremde Datei wurde angefasst")
	}
	_ = f
}

func TestCapacity(t *testing.T) {
	c := newClock()
	f := open(t, t.TempDir(), c)
	for range 10 {
		create(t, f, c)
	}
	g, _ := game.New([]string{"A", "B", "C"}, c.Now().Add(time.Hour), c.Now(), missions.Options{})
	if err := f.Create(g); !errors.Is(err, ErrFull) {
		t.Errorf("elftes Spiel: %v", err)
	}
}

func TestFailedWriteKeepsOldState(t *testing.T) {
	c, dir := newClock(), t.TempDir()
	f := open(t, dir, c)
	id := create(t, f, c)
	// Ein Verzeichnis an der Stelle der temporären Datei lässt das Schreiben auch für root scheitern.
	if err := os.Mkdir(f.path(id)+tmpExt, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.path(id)+tmpExt, "x"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	err := f.Update(id, func(g *game.Game) error { _, err := g.Claim(0, "", ""); return err })
	if err == nil || strings.Contains(err.Error(), id) {
		t.Fatalf("Fehler %v", err)
	}
	if g := get(t, f, id); g.Players[0].Claimed() {
		t.Error("ungesicherter Stand wurde übernommen")
	}
}

func TestUpdateSavesFailedLogin(t *testing.T) {
	c, dir := newClock(), t.TempDir()
	f := open(t, dir, c)
	id := create(t, f, c)
	_ = f.Update(id, func(g *game.Game) error { _, err := g.Claim(0, "", ""); return err })
	_ = f.Update(id, func(g *game.Game) error { _, err := g.Login(0, "", "xx", c.Now()); return err })
	if g := get(t, open(t, dir, c), id); g.Players[0].Fails != 1 {
		t.Error("Fehlversuch übersteht den Neustart nicht")
	}
}

func TestOpenNeedsWritableDir(t *testing.T) {
	p := filepath.Join(t.TempDir(), "datei")
	if err := os.WriteFile(p, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(p, 1, time.Now, quiet()); err == nil {
		t.Error("Datei als Datenverzeichnis angenommen")
	}
}
