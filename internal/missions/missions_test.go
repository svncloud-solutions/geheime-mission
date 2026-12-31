package missions

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type file map[string][]map[string]any

func entry(text string, only ...string) map[string]any {
	return map[string]any{"text": text, "hinweis": "{naechstes_jahr}", "nur": only}
}

// valid reicht ohne Schalter für 12 Personen, dazu je ein Eintrag mit Bedingung.
func valid() file {
	f := file{}
	for i := range 12 {
		f["saetze"] = append(f["saetze"], entry(fmt.Sprintf("s%d {jahr}", i)))
	}
	for i := range 6 {
		f["reaktionen"] = append(f["reaktionen"], entry(fmt.Sprintf("r%d", i)))
		f["aufgaben"] = append(f["aufgaben"], entry(fmt.Sprintf("a%d", i)))
	}
	f["saetze"] = append(f["saetze"], entry("s silvester", "silvester"), entry("s beides", "silvester", OnlyEssen), entry("s feste", "ostern", "weihnachten"))
	f["aufgaben"] = append(f["aufgaben"], entry("a essen", OnlyEssen))
	return f
}

func parse(t *testing.T, f file) (*List, error) {
	t.Helper()
	b, err := json.Marshal(f)
	if err != nil {
		t.Fatal(err)
	}
	return Parse(b)
}

func TestExampleList(t *testing.T) {
	l, err := Load("")
	if err != nil {
		t.Fatal(err)
	}
	if !l.IsExample() || l.Capacity(Options{}) < 4 {
		t.Errorf("Beispielliste reicht nur für %d Personen", l.Capacity(Options{}))
	}
}

func TestParseRejects(t *testing.T) {
	cases := map[string]struct {
		change func(file)
		want   string
	}{
		"doppelter text":       {func(f file) { f["aufgaben"][0]["text"] = "r0" }, "aufgaben, Eintrag 1: text \"r0\" kommt doppelt vor"},
		"leerer text":          {func(f file) { f["saetze"][1]["text"] = " " }, "saetze, Eintrag 2: text ist leer"},
		"leerer hinweis":       {func(f file) { f["reaktionen"][0]["hinweis"] = "" }, "hinweis ist leer"},
		"unbekannte bedingung": {func(f file) { f["saetze"][0]["nur"] = []string{"garten"} }, "nur kennt \"garten\" nicht"},
		"tippfehler im feld":   {func(f file) { f["saetze"][0]["hinwies"] = "x" }, "hinwies"},
		"unbekannte kategorie": {func(f file) { f["lieder"] = nil }, "lieder"},
		"zu wenige sätze":      {func(f file) { f["saetze"] = f["saetze"][:1] }, "saetze: nur 1 Einträge"},
		"zu wenige übrige":     {func(f file) { delete(f, "aufgaben"); f["reaktionen"] = f["reaktionen"][:1] }, "zusammen nur 1 Einträge"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			f := valid()
			c.change(f)
			if _, err := parse(t, f); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("Fehler %v, erwartet %q", err, c.want)
			}
		})
	}
	if _, err := Parse([]byte("saetze: []")); err == nil {
		t.Error("YAML statt JSON angenommen")
	}
}

func TestLoadFile(t *testing.T) {
	p := filepath.Join(t.TempDir(), "m.json")
	b, _ := json.Marshal(valid())
	if err := os.WriteFile(p, b, 0o600); err != nil {
		t.Fatal(err)
	}
	if l, err := Load(p); err != nil || l.Len() != 28 || l.IsExample() {
		t.Fatalf("%v %v", l, err)
	}
	if _, err := Load(p + "x"); err == nil {
		t.Error("fehlende Datei angenommen")
	}
}

func TestDraw(t *testing.T) {
	l, err := parse(t, valid())
	if err != nil {
		t.Fatal(err)
	}
	for _, o := range []Options{{Year: 2026, Theme: "party"}, {Year: 2026, Theme: "silvester"}, {Year: 2026, Essen: true}, {Year: 2026, Theme: "silvester", Essen: true}, {Year: 2026, Theme: "ostern"}, {Year: 2026, Theme: "weihnachten", Essen: true}} {
		used := map[string]bool{}
		kinds := map[Kind]bool{}
		for range 300 {
			got, err := l.Draw(12, o)
			if err != nil {
				t.Fatal(err)
			}
			seen := map[string]bool{}
			for _, pair := range got {
				if pair[0].Kind != Sentence || pair[1].Kind == Sentence {
					t.Fatalf("falsche Kategorien: %v", pair)
				}
				for _, m := range pair {
					if seen[m.Text] {
						t.Fatalf("%s doppelt", m.Text)
					}
					seen[m.Text], used[m.Text], kinds[m.Kind] = true, true, true
					if strings.Contains(m.Text, "{") || m.Hint != "2027" {
						t.Fatalf("Platzhalter übrig: %+v", m)
					}
				}
			}
		}
		if !used["s0 2026"] || len(kinds) != 3 {
			t.Errorf("Texte oder Kategorien fehlen: %v", kinds)
		}
		silvester := o.Theme == "silvester"
		if used["s silvester"] != silvester || used["a essen"] != o.Essen || used["s beides"] != (silvester && o.Essen) ||
			used["s feste"] != (o.Theme == "ostern" || o.Theme == "weihnachten") {
			t.Errorf("Runde %+v passen nicht zu den gezogenen Missionen", o)
		}
	}
}

func TestCapacity(t *testing.T) {
	l, err := parse(t, valid())
	if err != nil {
		t.Fatal(err)
	}
	if a, b := l.Capacity(Options{}), l.Capacity(Options{Theme: "silvester", Essen: true}); a != 12 || b != 13 {
		t.Errorf("Kapazität %d und %d", a, b)
	}
	if _, err := l.Draw(13, Options{}); !errors.Is(err, ErrTooFew) {
		t.Errorf("13 Personen: %v", err)
	}
}
