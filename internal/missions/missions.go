// Package missions lädt, prüft und zieht die geheimen Missionen.
package missions

import (
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"strconv"
	"strings"
)

//go:embed missions.json
var embedded []byte

// Typen einer Mission. Jede Person bekommt je eine.
const (
	TypeSentence = "satz"
	TypeQuirk    = "eigenart"
)

// Tags, die einen Schalter beim Erstellen voraussetzen.
const (
	TagSilvester = "silvester"
	TagEssen     = "essen"
)

// minUntagged Einträge je Typ müssen immer verwendbar sein. So reicht die
// Liste auch ohne Schalter für die größte Runde.
const minUntagged = 12

// Mission ist ein Eintrag der Missionsliste.
type Mission struct {
	ID    string   `json:"id"`
	Type  string   `json:"typ"`
	Title string   `json:"titel"`
	Hint  string   `json:"hinweis"`
	Tags  []string `json:"tags"`
}

// Options steuern die Auswahl und die Platzhalter.
type Options struct {
	Silvester bool
	Essen     bool
	Year      int
}

// List ist eine geprüfte Missionsliste.
type List struct {
	sentences []Mission
	quirks    []Mission
	warnings  []string
}

// Load liest die Datei unter path oder, wenn path leer ist, die eingebettete Liste.
func Load(path string) (*List, error) {
	data := embedded
	if path != "" {
		var err error
		if data, err = os.ReadFile(path); err != nil {
			return nil, fmt.Errorf("missions: Datei lesen: %w", err)
		}
	}
	return Parse(data)
}

// Parse prüft die Liste und meldet alle Fehler auf einmal.
func Parse(data []byte) (*List, error) {
	var all []Mission
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, fmt.Errorf("missions: Liste ist kein gültiges JSON: %w", err)
	}

	l := &List{}
	var errs []error
	seen := make(map[string]bool, len(all))
	untagged := map[string]int{}
	for i, m := range all {
		where := fmt.Sprintf("Eintrag %d (id %q)", i+1, m.ID)
		switch {
		case strings.TrimSpace(m.ID) == "":
			errs = append(errs, fmt.Errorf("%s: id fehlt", where))
		case seen[m.ID]:
			errs = append(errs, fmt.Errorf("%s: id ist doppelt", where))
		}
		seen[m.ID] = true
		if strings.TrimSpace(m.Title) == "" {
			errs = append(errs, fmt.Errorf("%s: titel ist leer", where))
		}
		if strings.TrimSpace(m.Hint) == "" {
			errs = append(errs, fmt.Errorf("%s: hinweis ist leer", where))
		}
		switch m.Type {
		case TypeSentence:
			l.sentences = append(l.sentences, m)
		case TypeQuirk:
			l.quirks = append(l.quirks, m)
		default:
			errs = append(errs, fmt.Errorf("%s: typ %q ist weder %q noch %q", where, m.Type, TypeSentence, TypeQuirk))
		}
		if len(m.Tags) == 0 {
			untagged[m.Type]++
		}
		for _, t := range m.Tags {
			if t != TagSilvester && t != TagEssen {
				l.warnings = append(l.warnings, fmt.Sprintf("%s: Tag %q ist unbekannt, die Mission wird nie gezogen", where, t))
			}
		}
	}
	for _, typ := range []string{TypeSentence, TypeQuirk} {
		if n := untagged[typ]; n < minUntagged {
			errs = append(errs, fmt.Errorf("typ %q: nur %d Einträge ohne Tag, nötig sind mindestens %d", typ, n, minUntagged))
		}
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("missions: Liste ist ungültig: %w", errors.Join(errs...))
	}
	return l, nil
}

// Warnings nennt Auffälligkeiten, die den Start nicht verhindern.
func (l *List) Warnings() []string { return l.warnings }

// Len ist die Anzahl aller Missionen.
func (l *List) Len() int { return len(l.sentences) + len(l.quirks) }

// Draw zieht für n Personen je einen Satz und eine Eigenart, ohne Wiederholung.
func (l *List) Draw(n int, o Options) ([][2]Mission, error) {
	s, err := pick(l.sentences, n, o)
	if err != nil {
		return nil, err
	}
	q, err := pick(l.quirks, n, o)
	if err != nil {
		return nil, err
	}
	out := make([][2]Mission, n)
	for i := range out {
		out[i] = [2]Mission{s[i], q[i]}
	}
	return out, nil
}

func pick(from []Mission, n int, o Options) ([]Mission, error) {
	var pool []Mission
	for _, m := range from {
		if o.allows(m.Tags) {
			pool = append(pool, m)
		}
	}
	if len(pool) < n {
		return nil, fmt.Errorf("missions: zu wenige Missionen: %d von %d", len(pool), n)
	}
	// Fisher-Yates, nur die ersten n Plätze.
	for i := range n {
		r, err := rand.Int(rand.Reader, big.NewInt(int64(len(pool)-i)))
		if err != nil {
			return nil, fmt.Errorf("missions: Zufallszahl: %w", err)
		}
		j := i + int(r.Int64())
		pool[i], pool[j] = pool[j], pool[i]
	}
	fill := strings.NewReplacer(
		"{jahr}", strconv.Itoa(o.Year),
		"{naechstes_jahr}", strconv.Itoa(o.Year+1),
	)
	for i := range n {
		pool[i].Title = fill.Replace(pool[i].Title)
		pool[i].Hint = fill.Replace(pool[i].Hint)
	}
	return pool[:n], nil
}

// allows meldet, ob alle Tags zu den gesetzten Schaltern passen.
func (o Options) allows(tags []string) bool {
	for _, t := range tags {
		if !(t == TagSilvester && o.Silvester || t == TagEssen && o.Essen) {
			return false
		}
	}
	return true
}
