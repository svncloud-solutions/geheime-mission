package game

import (
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/svncloud-solutions/geheime-mission/internal/missions"
)

var t0 = time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)

func newGame(t *testing.T, names ...string) *Game {
	t.Helper()
	if len(names) == 0 {
		names = []string{"Anna", "Ben", "Cem", "Dana"}
	}
	g, err := New(names, t0.Add(3*time.Hour), t0, missions.Options{Year: 2026})
	if err != nil {
		t.Fatal(err)
	}
	return g
}

func list(t *testing.T) *missions.List {
	t.Helper()
	l, err := missions.Load("")
	if err != nil {
		t.Fatal(err)
	}
	return l
}

func claim(t *testing.T, g *Game, i int) string {
	t.Helper()
	tok, err := g.Claim(i, "", "")
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func TestNewValidation(t *testing.T) {
	ok := []string{"Anna", "Ben", "Cem"}
	many := func(n int) (s []string) {
		for i := range n {
			s = append(s, fmt.Sprintf("P%d", i))
		}
		return
	}
	cases := []struct {
		name  string
		names []string
		in    time.Duration
		want  error
	}{
		{"gültig", ok, time.Hour, nil},
		{"zwölf", many(12), MaxRevealIn, nil},
		{"ohne Namen", nil, time.Hour, nil},
		{"zu zweit", ok[:2], time.Hour, nil},
		{"ein Name", ok[:1], time.Hour, nil},
		{"zu viele", many(13), time.Hour, ErrPlayerCount},
		{"leer", []string{"A", "B", " "}, time.Hour, ErrNameLength},
		{"24 Zeichen", []string{"A", "B", strings.Repeat("ü", 24)}, time.Hour, nil},
		{"25 Zeichen", []string{"A", "B", strings.Repeat("ü", 25)}, time.Hour, ErrNameLength},
		{"doppelt", []string{"Anna", "Ben", "aNNA"}, time.Hour, ErrNameTwice},
		{"doppelt mit Umlaut", []string{"Özil", "Ben", "özil"}, time.Hour, ErrNameTwice},
		{"doppelt mit Leerraum", []string{"Anna  M", "Ben", " Anna M "}, time.Hour, ErrNameTwice},
		{"HTML", []string{"<b>A</b>", "Ben", "Cem"}, time.Hour, nil},
		{"Emoji", []string{"👩‍🚀", "❤️", "Cem"}, time.Hour, nil},
		{"Richtungszeichen", []string{"A\u202eB", "Ben", "Cem"}, time.Hour, ErrNameInvalid},
		{"nur unsichtbar", []string{"\u200d", "Ben", "Cem"}, time.Hour, ErrNameInvalid},
		{"Steuerzeichen", []string{"A\x00", "Ben", "Cem"}, time.Hour, ErrNameInvalid},
		{"Vergangenheit", ok, 0, ErrRevealTime},
		{"zu weit weg", ok, MaxRevealIn + time.Second, ErrRevealTime},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if _, err := New(c.names, t0.Add(c.in), t0, missions.Options{}); !errors.Is(err, c.want) {
				t.Errorf("Fehler %v, erwartet %v", err, c.want)
			}
		})
	}
}

func TestIDs(t *testing.T) {
	seen := map[string]bool{}
	for range 1000 {
		id := NewID()
		if !ValidID(id) || seen[id] {
			t.Fatalf("ungültig oder doppelt: %s", id)
		}
		seen[id] = true
	}
	for _, id := range []string{"", "abc", strings.Repeat("A", 24), strings.Repeat("a", 23) + "/", "../../../../etc/passwd22"} {
		if ValidID(id) {
			t.Errorf("%q angenommen", id)
		}
	}
}

func TestClaim(t *testing.T) {
	g := newGame(t)
	tok, err := g.Claim(0, "", "schluessel")
	if err != nil || len(tok) != 43 {
		t.Fatalf("%q %v", tok, err)
	}
	number := g.Players[0].Number
	if len(number) != 2 || g.PlayerByToken(tok) != 0 {
		t.Fatalf("Zahl %q, Person %d", number, g.PlayerByToken(tok))
	}
	if _, err := g.Claim(0, "", ""); !errors.Is(err, ErrTaken) {
		t.Errorf("ohne Schlüssel: %v", err)
	}
	if _, err := g.Claim(0, "", "falsch"); !errors.Is(err, ErrTaken) {
		t.Errorf("falscher Schlüssel: %v", err)
	}
	if _, err := g.Claim(1, tok, ""); !errors.Is(err, ErrOtherPlayer) {
		t.Errorf("zweiter Name: %v", err)
	}
	if again, err := g.Claim(0, "", "schluessel"); err != nil || g.PlayerByToken(again) != 0 || g.Players[0].Number != number {
		t.Errorf("Wiederholung: %v", err)
	}
	if _, err := g.Claim(4, "", ""); !errors.Is(err, ErrNoPlayer) {
		t.Errorf("unbekannte Person: %v", err)
	}
}

func TestTokensOnlyHashed(t *testing.T) {
	g := newGame(t)
	tok := claim(t, g, 0)
	if g.Players[0].Tokens[0] == tok || len(g.Players[0].Tokens[0]) != 64 {
		t.Error("Token liegt nicht als SHA-256 vor")
	}
}

func TestDeviceLimit(t *testing.T) {
	g := newGame(t)
	first := claim(t, g, 0)
	for range maxDevices {
		if r, err := g.Login(0, "", g.Players[0].Number, t0); err != nil || r.Token == "" {
			t.Fatal(r, err)
		}
	}
	if len(g.Players[0].Tokens) != maxDevices || g.PlayerByToken(first) != -1 {
		t.Error("ältestes Gerät sollte herausfallen")
	}
}

func wrong(p Player) string {
	if p.Number == "00" {
		return "01"
	}
	return "00"
}

func TestLoginLock(t *testing.T) {
	g := newGame(t)
	tok := claim(t, g, 0)
	good, bad := g.Players[0].Number, wrong(g.Players[0])
	now := t0

	for i := range 2 {
		if r, _ := g.Login(0, "", bad, now); !r.LockedUntil.IsZero() || r.Token != "" {
			t.Fatalf("Versuch %d: %+v", i+1, r)
		}
	}
	for i, want := range []time.Duration{5, 10, 20, 40, 60, 60, 60} {
		r, err := g.Login(0, "", bad, now)
		if err != nil || r.LockedUntil.Sub(now) != want*time.Minute {
			t.Fatalf("Sperre %d: %v, erwartet %v Minuten", i+1, r.LockedUntil.Sub(now), want)
		}
		// Während der Sperre hilft auch die richtige Zahl nicht, und nichts zählt weiter.
		before := g.Players[0].Fails
		if r, _ := g.Login(0, "", good, now.Add(want*time.Minute-time.Second)); r.Token != "" || g.Players[0].Fails != before {
			t.Fatal("Sperre umgangen")
		}
		if g.PlayerByToken(tok) != 0 {
			t.Fatal("angemeldetes Gerät wurde abgemeldet")
		}
		now = now.Add(want * time.Minute)
	}
	if r, _ := g.Login(0, "", good, now); r.Token == "" {
		t.Fatal("richtige Zahl nach der Sperre abgelehnt")
	}
	if p := g.Players[0]; p.Fails != 0 || !p.LockedTo.IsZero() || p.Alerts != 9 {
		t.Errorf("nach Erfolg: Fails %d, Sperre %v, Hinweise %d", p.Fails, p.LockedTo, p.Alerts)
	}
	if r, _ := g.Login(0, "", bad, now); !r.LockedUntil.IsZero() {
		t.Error("Zähler wurde nicht zurückgesetzt")
	}
	if _, err := g.Login(1, "", "00", now); !errors.Is(err, ErrNotTaken) {
		t.Errorf("freier Name: %v", err)
	}
	if _, err := g.Login(9, "", "00", now); !errors.Is(err, ErrNoPlayer) {
		t.Errorf("unbekannte Person: %v", err)
	}
	other := claim(t, g, 1)
	if _, err := g.Login(0, other, good, now); !errors.Is(err, ErrOtherPlayer) {
		t.Errorf("fremdes Gerät: %v", err)
	}
}

func TestLockStaysCapped(t *testing.T) {
	g := newGame(t)
	claim(t, g, 0)
	g.Players[0].Fails = 500
	if r, _ := g.Login(0, "", wrong(g.Players[0]), t0); r.LockedUntil.Sub(t0) != time.Hour {
		t.Errorf("Sperre %v", r.LockedUntil.Sub(t0))
	}
}

func TestRelease(t *testing.T) {
	g := newGame(t)
	tok := claim(t, g, 0)
	if err := g.Release(0); err != nil {
		t.Fatal(err)
	}
	if g.Players[0].Claimed() || g.PlayerByToken(tok) != -1 || g.Players[0].Name != "Anna" {
		t.Error("Name ist nicht frei")
	}
	claim(t, g, 0)
	claim(t, g, 1)
	if err := g.Start(list(t), time.Time{}, t0); err != nil {
		t.Fatal(err)
	}
	if err := g.Release(0); !errors.Is(err, ErrStarted) {
		t.Errorf("nach dem Start: %v", err)
	}
}

func TestStart(t *testing.T) {
	g, l := newGame(t), list(t)
	claim(t, g, 0)
	if err := g.Start(l, time.Time{}, t0); !errors.Is(err, ErrTooFew) {
		t.Errorf("eine Person: %v", err)
	}
	claim(t, g, 1)
	if err := g.Start(l, time.Time{}, g.RevealAt); !errors.Is(err, ErrTooLate) {
		t.Errorf("nach der Auflösungszeit: %v", err)
	}
	if err := g.Start(l, time.Time{}, t0); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, p := range g.Players {
		if len(p.Missions) != 2 {
			t.Fatalf("%s hat %d Missionen", p.Name, len(p.Missions))
		}
		for _, m := range p.Missions {
			if seen[m.Text] {
				t.Errorf("%s doppelt", m.Text)
			}
			seen[m.Text] = true
		}
	}
	before := g.Clone()
	if err := g.Start(l, time.Time{}, t0.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if g.Rev != before.Rev || g.Players[0].Missions[0].Text != before.Players[0].Missions[0].Text {
		t.Error("zweiter Start hat neu gelost")
	}
	// Nachzügler
	claim(t, g, 2)
	if len(g.Players[2].Missions) != 2 {
		t.Error("Nachzügler ohne Missionen")
	}
}

func TestStartWithShortList(t *testing.T) {
	g := newGame(t, "A", "B", "C", "D", "E", "F", "G")
	claim(t, g, 0)
	claim(t, g, 1)
	if err := g.Start(list(t), time.Time{}, t0); !errors.Is(err, ErrMissions) || !g.StartedAt.IsZero() {
		t.Errorf("7 Personen mit der Beispielliste: %v", err)
	}
}

func TestRevealFlow(t *testing.T) {
	g := newGame(t, "Anna", "Ben", "Cem")
	claim(t, g, 0)
	claim(t, g, 1)
	if err := g.Start(list(t), time.Time{}, t0); err != nil {
		t.Fatal(err)
	}
	early, late := g.RevealAt.Add(-time.Second), g.RevealAt
	if g.Phase(early) != Running || g.Phase(late) != Reveal {
		t.Fatal("falsche Phase")
	}
	for _, err := range []error{g.Reveal(0, early), g.SetBusted(0, 0, true, early), g.SetAward(0, 0, early)} {
		if !errors.Is(err, ErrTooEarly) {
			t.Errorf("zu früh: %v", err)
		}
	}
	if err := g.SetBusted(0, 0, true, late); !errors.Is(err, ErrNotRevealed) {
		t.Errorf("nicht aufgedeckt: %v", err)
	}
	if err := g.Reveal(0, late); err != nil {
		t.Fatal(err)
	}
	if err := g.SetBusted(0, 1, true, late); err != nil || g.Players[0].Busted != [2]bool{false, true} {
		t.Fatal(err, g.Players[0].Busted)
	}
	if err := g.SetBusted(0, 2, true, late); !errors.Is(err, ErrNoMission) {
		t.Errorf("dritte Mission: %v", err)
	}
	if err := g.SetAward(0, 1, late); !errors.Is(err, ErrAwardTooSoon) {
		t.Errorf("Preis zu früh: %v", err)
	}
	for i := range g.Players {
		if err := g.Reveal(i, late); err != nil {
			t.Fatal(err)
		}
	}
	if err := g.SetAward(2, 1, late); err != nil || g.Winners != [3]int{-1, -1, 1} {
		t.Fatal(err, g.Winners)
	}
	if err := g.SetAward(2, -1, late); err != nil || g.Winners[2] != -1 {
		t.Fatal(err, g.Winners)
	}
	if err := g.SetAward(3, 0, late); !errors.Is(err, ErrNoAward) {
		t.Errorf("vierter Preis: %v", err)
	}
	if err := g.SetAward(0, 3, late); !errors.Is(err, ErrNoPlayer) {
		t.Errorf("unbekannte Person: %v", err)
	}
}

func TestExpiry(t *testing.T) {
	g := newGame(t)
	if at := t0.Add(Validity); g.Expired(at.Add(-time.Second)) || !g.Expired(at) {
		t.Error("Link gilt eine Woche")
	}
	claim(t, g, 0)
	claim(t, g, 1)
	late := t0.Add(Validity - time.Hour)
	if err := g.Start(list(t), late.Add(MaxRevealIn), late); err != nil {
		t.Fatal(err)
	}
	if at := g.RevealAt.Add(Retention); g.Expired(at.Add(-time.Second)) || !g.Expired(at) || at.Sub(t0) > MaxLife {
		t.Error("gestartet: 24 Stunden nach der Auflösung")
	}
	if err := g.Check(); err != nil {
		t.Error(err)
	}
}

func TestStartWithNewTime(t *testing.T) {
	g := newGame(t)
	claim(t, g, 0)
	claim(t, g, 1)
	now := g.RevealAt.Add(time.Hour) // geplante Uhrzeit verpasst
	for _, bad := range []time.Time{now, now.Add(-time.Minute), now.Add(MaxRevealIn + time.Second)} {
		if err := g.Start(list(t), bad, now); !errors.Is(err, ErrRevealTime) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	at := now.Add(2 * time.Hour)
	if err := g.Start(list(t), at, now); err != nil || !g.RevealAt.Equal(at) {
		t.Errorf("neue Uhrzeit: %v %v", err, g.RevealAt)
	}
	if err := g.Start(list(t), at.Add(time.Hour), now); err != nil || !g.RevealAt.Equal(at) {
		t.Error("zweiter Start verschiebt die Auflösung")
	}
}

func TestJoin(t *testing.T) {
	g, err := New(nil, t0.Add(time.Hour), t0, missions.Options{})
	if err != nil {
		t.Fatal(err)
	}
	join := func(name, session, key string, limit int, want error) (int, string) {
		t.Helper()
		id, tok, err := g.Join(name, session, key, limit)
		if !errors.Is(err, want) {
			t.Errorf("%s: %v, erwartet %v", name, err, want)
		}
		return id, tok
	}
	anna, tok := join("Anna", "", "k1", 3, nil)
	if g.PlayerByToken(tok) != anna || len(g.Player(anna).Number) != 2 {
		t.Error("Anna ist nicht angemeldet")
	}
	if id, _ := join("Anna", "", "k1", 3, nil); id != anna || len(g.Players) != 1 {
		t.Error("Wiederholung legt eine zweite Person an")
	}
	join("anna", "", "", 3, ErrNameTwice)
	join(" ", "", "", 3, ErrNameLength)
	join("Ben", tok, "", 3, ErrOtherPlayer)
	ben, _ := join("Ben", "", "", 3, nil)
	cem, _ := join("Cem", "", "", 3, nil)
	join("Dana", "", "", 3, ErrFull)

	// Eine Person fällt weg, die anderen behalten ihre ID.
	if err := g.Release(anna); err != nil {
		t.Fatal(err)
	}
	if len(g.Players) != 2 || g.Player(ben).Name != "Ben" || g.Player(cem).Name != "Cem" || g.Player(anna) != nil {
		t.Errorf("nach dem Freigeben: %+v", g.Players)
	}
	if id, _ := join("Emil", "", "", 12, nil); id == anna {
		t.Error("ID wurde wiederverwendet")
	}
	if err := g.Start(list(t), time.Time{}, t0); err != nil {
		t.Fatal(err)
	}
	join("Finn", "", "", 12, ErrStarted)
}

func TestCloneIsDeep(t *testing.T) {
	g := newGame(t)
	claim(t, g, 0)
	c := g.Clone()
	c.Players[0].Tokens[0] = "x"
	c.Players[1].Name = "x"
	if g.Players[0].Tokens[0] == "x" || g.Players[1].Name == "x" {
		t.Error("Kopie teilt Speicher mit dem Original")
	}
}

func TestTitle(t *testing.T) {
	g, err := New(nil, t0.Add(time.Hour), t0, missions.Options{})
	if err != nil {
		t.Fatal(err)
	}
	for in, want := range map[string]string{"": "", "  ": "", " Silvester \n 2027 ": "Silvester 2027", strings.Repeat("ö", MaxTitleLen): strings.Repeat("ö", MaxTitleLen), "🎉 Party": "🎉 Party"} {
		if err := g.SetTitle(in); err != nil || g.Title != want {
			t.Errorf("%q: %q %v", in, g.Title, err)
		}
	}
	for _, in := range []string{strings.Repeat("x", MaxTitleLen+1), "a\u202eb", "\u200d", "a\x00b"} {
		if err := g.SetTitle(in); !errors.Is(err, ErrTitle) {
			t.Errorf("%q angenommen: %v", in, err)
		}
	}
}
