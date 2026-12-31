// Package missions lädt, prüft und zieht die geheimen Missionen.
package missions

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"math/big"
	"os"
	"slices"
	"strconv"
	"strings"
)

// Die Beispielliste gilt, solange niemand eine eigene hinterlegt.
//
//go:embed beispiel.json
var example []byte

// Kind ist die Kategorie einer Mission.
type Kind string

// Kategorien. Jede Person bekommt einen Satz und dazu eine Reaktion oder eine Aufgabe.
const (
	Sentence Kind = "satz"
	Reaction Kind = "reaktion"
	Task     Kind = "aufgabe"
)

// Themes sind die wählbaren Themen einer Runde. Das erste ist der Standard.
var Themes = []string{"party", "silvester", "weihnachten", "ostern", "fruehling", "sommer", "festival"}

// OnlyEssen gilt, wenn die Runde zusammen isst.
const OnlyEssen = "essen"

// minFree Einträge je Hälfte müssen ohne Bedingung verwendbar sein, sonst käme
// nicht einmal die kleinste Runde zustande.
const minFree = 2

// ErrTooFew meldet, dass die Liste für die Runde nicht reicht.
var ErrTooFew = errors.New("missions: zu wenige Missionen für diese Runde")

// Mission ist ein Eintrag der Missionsliste.
type Mission struct {
	Kind Kind     `json:"art,omitempty"`
	Text string   `json:"text"`
	Hint string   `json:"hinweis"`
	Only []string `json:"nur,omitempty"`
}

// Options steuern die Auswahl und die Platzhalter.
type Options struct {
	Theme string `json:"theme"`
	Essen bool   `json:"essen"`
	Year  int    `json:"year"`
}

// List ist eine geprüfte Missionsliste.
type List struct {
	sentences []Mission
	others    []Mission // Reaktionen und Aufgaben
	example   bool
}

// Load liest die Datei unter path oder, wenn path leer ist, die Beispielliste.
func Load(path string) (*List, error) {
	if path == "" {
		l, err := Parse(example)
		if l != nil {
			l.example = true
		}
		return l, err
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("missions: Datei lesen: %w", err)
	}
	return Parse(data)
}

// Parse prüft die Liste und meldet alle Fehler auf einmal.
func Parse(data []byte) (*List, error) {
	type entry struct {
		Text string   `json:"text"`
		Hint string   `json:"hinweis"`
		Only []string `json:"nur"`
	}
	var file struct {
		Sentences []entry `json:"saetze"`
		Reactions []entry `json:"reaktionen"`
		Tasks     []entry `json:"aufgaben"`
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields() // Tippfehler in Feldnamen melden statt übergehen
	if err := dec.Decode(&file); err != nil {
		return nil, fmt.Errorf("missions: Liste ist kein gültiges JSON mit saetze, reaktionen und aufgaben: %w", err)
	}

	l := &List{}
	var errs []error
	seen := map[string]bool{}
	read := func(name string, kind Kind, entries []entry, to *[]Mission) {
		for i, e := range entries {
			where := fmt.Sprintf("%s, Eintrag %d", name, i+1)
			e.Text, e.Hint = strings.TrimSpace(e.Text), strings.TrimSpace(e.Hint)
			if e.Text == "" {
				errs = append(errs, fmt.Errorf("%s: text ist leer", where))
			} else if seen[e.Text] {
				errs = append(errs, fmt.Errorf("%s: text %q kommt doppelt vor", where, e.Text))
			}
			seen[e.Text] = true
			if e.Hint == "" {
				errs = append(errs, fmt.Errorf("%s: hinweis ist leer", where))
			}
			for _, o := range e.Only {
				if o != OnlyEssen && !slices.Contains(Themes, o) {
					errs = append(errs, fmt.Errorf("%s: nur kennt %q nicht, möglich sind %s und %s", where, o, strings.Join(Themes, ", "), OnlyEssen))
				}
			}
			*to = append(*to, Mission{Kind: kind, Text: e.Text, Hint: e.Hint, Only: e.Only})
		}
	}
	read("saetze", Sentence, file.Sentences, &l.sentences)
	read("reaktionen", Reaction, file.Reactions, &l.others)
	read("aufgaben", Task, file.Tasks, &l.others)

	if n := len(usable(l.sentences, Options{})); n < minFree {
		errs = append(errs, fmt.Errorf("saetze: nur %d Einträge ohne „nur“, nötig sind mindestens %d", n, minFree))
	}
	if n := len(usable(l.others, Options{})); n < minFree {
		errs = append(errs, fmt.Errorf("reaktionen und aufgaben: zusammen nur %d Einträge ohne „nur“, nötig sind mindestens %d", n, minFree))
	}
	if len(errs) > 0 {
		return nil, fmt.Errorf("missions: Liste ist ungültig: %w", errors.Join(errs...))
	}
	return l, nil
}

// IsExample meldet, ob nur die Beispielliste geladen ist.
func (l *List) IsExample() bool { return l.example }

// Len ist die Anzahl aller Missionen.
func (l *List) Len() int { return len(l.sentences) + len(l.others) }

// Capacity ist die größte Runde, für die die Liste mit diesen Schaltern reicht.
func (l *List) Capacity(o Options) int {
	return min(len(usable(l.sentences, o)), len(usable(l.others, o)))
}

// Draw zieht für n Personen je zwei Missionen, ohne Wiederholung.
func (l *List) Draw(n int, o Options) ([][2]Mission, error) {
	s, err := pick(usable(l.sentences, o), n, o.Year)
	if err != nil {
		return nil, err
	}
	other, err := pick(usable(l.others, o), n, o.Year)
	if err != nil {
		return nil, err
	}
	out := make([][2]Mission, n)
	for i := range out {
		out[i] = [2]Mission{s[i], other[i]}
	}
	return out, nil
}

// usable liefert eine neue Liste der Einträge, die zur Runde passen.
func usable(from []Mission, o Options) []Mission {
	return slices.DeleteFunc(slices.Clone(from), func(m Mission) bool { return !m.fits(o) })
}

// fits prüft die Bedingungen: Von mehreren Themen genügt eines, „essen“ muss
// zusätzlich zutreffen.
func (m Mission) fits(o Options) bool {
	themed, match := false, false
	for _, c := range m.Only {
		if c == OnlyEssen {
			if !o.Essen {
				return false
			}
			continue
		}
		themed = true
		match = match || c == o.Theme
	}
	return !themed || match
}

func pick(pool []Mission, n, year int) ([]Mission, error) {
	if len(pool) < n {
		return nil, ErrTooFew
	}
	fill := strings.NewReplacer("{jahr}", strconv.Itoa(year), "{naechstes_jahr}", strconv.Itoa(year+1))
	// Fisher-Yates, nur die ersten n Plätze.
	for i := range n {
		r, err := rand.Int(rand.Reader, big.NewInt(int64(len(pool)-i)))
		if err != nil {
			return nil, fmt.Errorf("missions: Zufallszahl: %w", err)
		}
		j := i + int(r.Int64())
		pool[i], pool[j] = pool[j], pool[i]
		pool[i].Text, pool[i].Hint = fill.Replace(pool[i].Text), fill.Replace(pool[i].Hint)
	}
	return pool[:n], nil
}
