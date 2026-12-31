package missions

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func valid() []Mission {
	var all []Mission
	for i := range minUntagged {
		all = append(all,
			Mission{ID: fmt.Sprintf("s%d", i), Type: TypeSentence, Title: "t", Hint: "h"},
			Mission{ID: fmt.Sprintf("e%d", i), Type: TypeQuirk, Title: "t", Hint: "h"})
	}
	return all
}

func parse(t *testing.T, all []Mission) (*List, error) {
	t.Helper()
	b, err := json.Marshal(all)
	if err != nil {
		t.Fatal(err)
	}
	return Parse(b)
}

func TestEmbeddedList(t *testing.T) {
	l, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if len(l.Warnings()) != 0 {
		t.Errorf("Warnungen: %v", l.Warnings())
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]struct {
		change func([]Mission) []Mission
		want   string
	}{
		"doppelte id":     {func(m []Mission) []Mission { m[1].ID = m[0].ID; return m }, "doppelt"},
		"leere id":        {func(m []Mission) []Mission { m[0].ID = ""; return m }, "id fehlt"},
		"falscher typ":    {func(m []Mission) []Mission { return append(m, Mission{ID: "x", Type: "lied", Title: "t", Hint: "h"}) }, "weder"},
		"leerer titel":    {func(m []Mission) []Mission { m[0].Title = " "; return m }, "titel ist leer"},
		"leerer hinweis":  {func(m []Mission) []Mission { m[0].Hint = ""; return m }, "hinweis ist leer"},
		"zu wenige frei":  {func(m []Mission) []Mission { m[0].Tags = []string{TagEssen}; return m }, "nur 11 Einträge"},
		"gar keine liste": {func([]Mission) []Mission { return nil }, "nur 0 Einträge"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := parse(t, c.change(valid()))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Fehler %v, erwartet %q", err, c.want)
			}
		})
	}
	if _, err := Parse([]byte("{")); err == nil {
		t.Error("kaputtes JSON angenommen")
	}
}

func TestUnknownTagWarns(t *testing.T) {
	l, err := parse(t, append(valid(), Mission{ID: "x", Type: TypeQuirk, Title: "t", Hint: "h", Tags: []string{"garten"}}))
	if err != nil || len(l.Warnings()) != 1 {
		t.Fatalf("err %v, Warnungen %v", err, l.Warnings())
	}
}

func TestLoadFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m.json")
	b, _ := json.Marshal(valid())
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if l, err := Load(p); err != nil || l.Len() != 24 {
		t.Fatalf("%v %v", l, err)
	}
	if _, err := Load(p + "x"); err == nil {
		t.Error("fehlende Datei angenommen")
	}
}

func TestDrawTagsAndPlaceholders(t *testing.T) {
	l, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []Options{{Year: 2026}, {Year: 2026, Silvester: true}, {Year: 2026, Essen: true}, {Year: 2026, Silvester: true, Essen: true}} {
		usedTags := map[string]bool{}
		for range 200 {
			got, err := l.Draw(12, o)
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, pair := range got {
				if pair[0].Type != TypeSentence || pair[1].Type != TypeQuirk {
					t.Fatalf("falsche Typen: %v", pair)
				}
				for _, m := range pair {
					if seen[m.ID] {
						t.Fatalf("%s doppelt", m.ID)
					}
					seen[m.ID] = true
					if strings.ContainsAny(m.Title+m.Hint, "{}") {
						t.Fatalf("Platzhalter übrig: %v", m)
					}
					for _, tag := range m.Tags {
						usedTags[tag] = true
					}
				}
			}
		}
		if usedTags[TagSilvester] != o.Silvester || usedTags[TagEssen] != o.Essen {
			t.Errorf("Schalter %+v, gezogene Tags %v", o, usedTags)
		}
	}
}

func TestAllTagsMustMatch(t *testing.T) {
	both := []string{TagSilvester, TagEssen}
	if (Options{Silvester: true}).allows(both) || (Options{Essen: true}).allows(both) || !(Options{Silvester: true, Essen: true}).allows(both) {
		t.Error("bei mehreren Tags müssen alle zutreffen")
	}
}

func TestDrawFillsYears(t *testing.T) {
	all := valid()
	for i := range all {
		all[i].Title = "{jahr}"
		all[i].Hint = "{naechstes_jahr}"
	}
	l, err := parse(t, all)
	if err != nil {
		t.Fatal(err)
	}
	got, err := l.Draw(12, Options{Year: 2026})
	if err != nil {
		t.Fatal(err)
	}
	if got[0][0].Title != "2026" || got[0][1].Hint != "2027" {
		t.Errorf("%+v", got[0])
	}
	// Die Vorlage selbst darf nicht verändert werden.
	if slices.ContainsFunc(l.sentences, func(m Mission) bool { return m.Title != "{jahr}" }) {
		t.Error("Liste wurde beim Ziehen verändert")
	}
	if _, err := l.Draw(13, Options{}); err == nil {
		t.Error("13 Personen aus 12 Missionen")
	}
}
