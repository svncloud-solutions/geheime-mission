// Package game enthält die Regeln einer Runde. Es kennt weder HTTP noch
// Speicherung, und die Uhrzeit ist immer ein Parameter.
package game

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base32"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"math/big"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/svncloud-solutions/geheime-mission/internal/missions"
)

// Grenzen einer Runde.
const (
	MaxPlayers   = 12
	MaxNameLen   = 24
	MaxTitleLen  = 40
	MaxRevealIn  = 7 * 24 * time.Hour // Auflösung, gerechnet ab Erstellen oder Start
	Validity     = 7 * 24 * time.Hour // so lange gelten Link und Spielkarte mindestens
	Retention    = 24 * time.Hour     // nach der Auflösung
	MaxLife      = Validity + MaxRevealIn + Retention
	MinToStart   = 2
	maxDevices   = 10
	freeAttempts = 3
	firstLock    = 5 * time.Minute
	maxLock      = time.Hour
	idBytes      = 15 // 120 Bit
	tokenBytes   = 32 // 256 Bit
)

// Awards sind die Preise in fester Reihenfolge.
var Awards = [...]string{"Bester Fail", "Beste Tarnung", "Dümmste Mission"}

// Phase ist der sichtbare Abschnitt einer Runde.
type Phase string

// Abschnitte einer Runde.
const (
	Lobby   Phase = "lobby"
	Running Phase = "running"
	Reveal  Phase = "reveal"
)

// RuleError meldet einen Regelverstoß. Text ist für die Anzeige gedacht,
// Code für die Auswertung im Client.
type RuleError struct{ Code, Text string }

func (e *RuleError) Error() string { return e.Code + ": " + e.Text }

func rule(code, text string) error { return &RuleError{Code: code, Text: text} }

// Regelverstöße.
var (
	ErrPlayerCount  = rule("player_count", fmt.Sprintf("Es können höchstens %d Personen mitspielen.", MaxPlayers))
	ErrNameLength   = rule("name_length", fmt.Sprintf("Ein Name hat 1 bis %d Zeichen.", MaxNameLen))
	ErrNameInvalid  = rule("name_invalid", "Ein Name enthält unsichtbare Zeichen, die hier nicht gehen.")
	ErrNameTwice    = rule("name_twice", "Jeder Name darf nur einmal vorkommen.")
	ErrTitle        = rule("title_invalid", "Der Titel darf höchstens 40 Zeichen lang sein und keine Sonderzeichen wie Umbrüche enthalten.")
	ErrRevealTime   = rule("reveal_time", "Die Auflösung muss in der Zukunft liegen, höchstens 7 Tage entfernt.")
	ErrFull         = rule("full", "Die Runde ist voll.")
	ErrNoPlayer     = rule("no_player", "Diese Person gibt es hier nicht.")
	ErrTaken        = rule("taken", "Der Name ist schon vergeben.")
	ErrNotTaken     = rule("not_taken", "Der Name ist noch frei. Du kannst ihn einfach wählen.")
	ErrOtherPlayer  = rule("other_player", "Dieses Handy gehört schon zu einer anderen Person.")
	ErrNotLoggedIn  = rule("not_logged_in", "Wähl zuerst deinen Namen.")
	ErrStarted      = rule("started", "Das Spiel läuft schon.")
	ErrTooFew       = rule("too_few", "Es müssen mindestens zwei Namen vergeben sein.")
	ErrMissions     = rule("too_few_missions", "Für so viele Personen reicht die Missionsliste nicht.")
	ErrTooLate      = rule("too_late", "Die Uhrzeit der Auflösung ist schon vorbei. Wählt eine neue.")
	ErrTooEarly     = rule("too_early", "Die Auflösung ist noch gesperrt.")
	ErrNotRevealed  = rule("not_revealed", "Erst aufdecken.")
	ErrNoMission    = rule("no_mission", "Diese Mission gibt es nicht.")
	ErrNoAward      = rule("no_award", "Diesen Preis gibt es nicht.")
	ErrAwardTooSoon = rule("award_too_soon", "Erst müssen alle aufgedeckt sein.")
)

// Player ist eine Person in der Runde.
type Player struct {
	ID       int                `json:"id"`               // bleibt gleich, auch wenn andere Personen wegfallen
	Joined   bool               `json:"joined,omitempty"` // hat sich selbst eingetragen
	Name     string             `json:"name"`
	Number   string             `json:"number,omitempty"`   // Sicherheitszahl, leer solange der Name frei ist
	Tokens   []string           `json:"tokens,omitempty"`   // SHA-256 der Sitzungen, älteste zuerst
	ClaimKey string             `json:"claimKey,omitempty"` // SHA-256 des Wiederholungsschlüssels
	Fails    int                `json:"fails,omitempty"`    // Fehlversuche seit der letzten Anmeldung, steuert die Sperre
	Alerts   int                `json:"alerts,omitempty"`   // Fehlversuche insgesamt, für den Hinweis
	LockedTo time.Time          `json:"lockedTo,omitzero"`
	Missions []missions.Mission `json:"missions,omitempty"`
	Revealed bool               `json:"revealed,omitempty"`
	Busted   [2]bool            `json:"busted"`
}

// Claimed meldet, ob der Name vergeben ist.
func (p *Player) Claimed() bool { return p.Number != "" }

// Game ist der vollständige Zustand einer Runde.
type Game struct {
	ID        string           `json:"id"`
	Rev       uint64           `json:"rev"`
	Title     string           `json:"title,omitempty"` // freiwillig, zum Beispiel „Silvester 2027“
	CreatedAt time.Time        `json:"createdAt"`
	RevealAt  time.Time        `json:"revealAt"`
	StartedAt time.Time        `json:"startedAt,omitzero"`
	Options   missions.Options `json:"options"`
	Players   []Player         `json:"players"`
	NextID    int              `json:"nextId"`
	Winners   [3]int           `json:"winners"` // Person je Preis, -1 ohne Ergebnis
}

// NewID erzeugt eine Spiel-ID. Kleinbuchstaben und Ziffern überstehen jeden Messenger.
func NewID() string {
	b := make([]byte, idBytes)
	_, _ = rand.Read(b) // bricht laut Dokumentation das Programm ab, statt einen Fehler zu liefern
	return strings.ToLower(base32.StdEncoding.EncodeToString(b))
}

// ValidID prüft die Form einer Spiel-ID.
func ValidID(id string) bool {
	return len(id) == idBytes*8/5 && strings.IndexFunc(id, func(r rune) bool {
		return (r < 'a' || r > 'z') && (r < '2' || r > '7')
	}) < 0
}

// New prüft die Eingaben und legt eine Runde in der Lobby an.
// Ohne Namen tragen sich die Personen später selbst ein.
func New(names []string, revealAt, now time.Time, o missions.Options) (*Game, error) {
	g := &Game{ID: NewID(), Rev: 1, CreatedAt: now, RevealAt: revealAt, Options: o, Winners: [3]int{-1, -1, -1}}
	for _, n := range names {
		if err := g.add(Player{Name: n}); err != nil {
			return nil, err
		}
	}
	if len(g.Players) > MaxPlayers {
		return nil, ErrPlayerCount
	}
	if !revealAt.After(now) || revealAt.Sub(now) > MaxRevealIn {
		return nil, ErrRevealTime
	}
	return g, nil
}

// add prüft den Namen und hängt die Person an.
func (g *Game) add(p Player) error {
	p.Name = strings.Join(strings.Fields(p.Name), " ")
	if err := checkName(p.Name); err != nil {
		return err
	}
	if slices.ContainsFunc(g.Players, func(o Player) bool { return strings.EqualFold(o.Name, p.Name) }) {
		return ErrNameTwice
	}
	p.ID = g.NextID
	g.NextID++
	g.Players = append(g.Players, p)
	return nil
}

// SetTitle prüft und setzt den Titel. Leer heißt: ohne Titel.
func (g *Game) SetTitle(t string) error {
	t = strings.Join(strings.Fields(t), " ")
	if t != "" && (utf8.RuneCountInString(t) > MaxTitleLen || !readable(t)) {
		return ErrTitle
	}
	g.Title = t
	return nil
}

func checkName(n string) error {
	if c := utf8.RuneCountInString(n); c < 1 || c > MaxNameLen {
		return ErrNameLength
	}
	if !readable(n) {
		return ErrNameInvalid
	}
	return nil
}

// readable lehnt Steuer- und Richtungszeichen ab und verlangt mindestens ein sichtbares Zeichen.
func readable(n string) bool {
	visible := false
	for _, r := range n {
		switch {
		case r == '\u200d' || r == '\ufe0f' || r >= 0xE0020 && r <= 0xE007F:
			// Verbinder, Darstellungswahl und Flaggen-Tags gehören zu Emojis.
		case r == utf8.RuneError || unicode.IsControl(r) || unicode.Is(unicode.Cf, r) || unicode.Is(unicode.Co, r):
			return false
		case !unicode.IsSpace(r) && !unicode.Is(unicode.M, r):
			visible = true
		}
	}
	return visible
}

// Phase bestimmt den Abschnitt zum Zeitpunkt now.
func (g *Game) Phase(now time.Time) Phase {
	switch {
	case g.StartedAt.IsZero():
		return Lobby
	case now.Before(g.RevealAt):
		return Running
	default:
		return Reveal
	}
}

// ExpiresAt ist der Zeitpunkt der Löschung.
func (g *Game) ExpiresAt() time.Time {
	week, after := g.CreatedAt.Add(Validity), g.RevealAt.Add(Retention)
	if after.After(week) {
		return after
	}
	return week
}

// Expired meldet, ob die Runde gelöscht werden darf.
func (g *Game) Expired(now time.Time) bool { return !now.Before(g.ExpiresAt()) }

// Check prüft einen geladenen Stand auf innere Widersprüche.
func (g *Game) Check() error {
	switch {
	case len(g.Players) > MaxPlayers:
		return errors.New("game: ungültige Personenzahl")
	case g.CreatedAt.IsZero() || g.RevealAt.IsZero() || g.RevealAt.Sub(g.CreatedAt) > Validity+MaxRevealIn:
		return errors.New("game: ungültige Zeiten")
	}
	for _, w := range g.Winners {
		if _, err := g.player(w); w != -1 && err != nil {
			return errors.New("game: ungültiger Preis")
		}
	}
	for i := range g.Players {
		if n := len(g.Players[i].Missions); !g.StartedAt.IsZero() && n != 2 || g.StartedAt.IsZero() && n != 0 {
			return errors.New("game: Missionen passen nicht zum Zustand")
		}
	}
	return nil
}

// Clone kopiert die Runde vollständig.
func (g *Game) Clone() *Game {
	c := *g
	c.Players = slices.Clone(g.Players)
	for i := range c.Players {
		c.Players[i].Tokens = slices.Clone(c.Players[i].Tokens)
		c.Players[i].Missions = slices.Clone(c.Players[i].Missions)
	}
	return &c
}

// PlayerByToken findet die Person zu einer Sitzung, sonst -1.
func (g *Game) PlayerByToken(token string) int {
	if token == "" {
		return -1
	}
	h := hash(token)
	for i := range g.Players {
		if slices.Contains(g.Players[i].Tokens, h) {
			return g.Players[i].ID
		}
	}
	return -1
}

func (g *Game) player(id int) (*Player, error) {
	for i := range g.Players {
		if g.Players[i].ID == id {
			return &g.Players[i], nil
		}
	}
	return nil, ErrNoPlayer
}

// Player liefert die Person mit dieser ID oder nil.
func (g *Game) Player(id int) *Player {
	p, _ := g.player(id)
	return p
}

// Claim vergibt einen freien Namen und liefert ein neues Sitzungstoken.
// key erlaubt demselben Gerät eine Wiederholung, falls die Antwort verloren
// ging. session ist das bisherige Token des Geräts.
func (g *Game) Claim(i int, session, key string) (token string, err error) {
	p, err := g.player(i)
	if err != nil {
		return "", err
	}
	if cur := g.PlayerByToken(session); cur >= 0 && cur != i {
		return "", ErrOtherPlayer
	}
	if p.Claimed() {
		if key == "" || p.ClaimKey == "" || subtle.ConstantTimeCompare([]byte(hash(key)), []byte(p.ClaimKey)) != 1 {
			return "", ErrTaken
		}
		return g.addSession(p), nil
	}
	return g.occupy(p, key)
}

// occupy vergibt Sicherheitszahl und erste Sitzung.
func (g *Game) occupy(p *Player, key string) (string, error) {
	n, err := rand.Int(rand.Reader, big.NewInt(100))
	if err != nil {
		return "", fmt.Errorf("game: Zufallszahl: %w", err)
	}
	p.Number = fmt.Sprintf("%02d", n.Int64())
	if key != "" {
		p.ClaimKey = hash(key)
	}
	return g.addSession(p), nil
}

// Join trägt in der Lobby eine neue Person ein und meldet sie an. limit ist die
// größte Runde, für die die Missionen reichen.
func (g *Game) Join(name, session, key string, limit int) (id int, token string, err error) {
	// Zuerst die Wiederholung: Das Cookie kann schon angekommen sein, die Zahl nicht.
	if key != "" {
		h := hash(key)
		for i := range g.Players {
			if p := &g.Players[i]; p.Joined && subtle.ConstantTimeCompare([]byte(h), []byte(p.ClaimKey)) == 1 {
				return p.ID, g.addSession(p), nil
			}
		}
	}
	if g.PlayerByToken(session) >= 0 {
		return -1, "", ErrOtherPlayer
	}
	if !g.StartedAt.IsZero() {
		return -1, "", ErrStarted
	}
	if len(g.Players) >= min(limit, MaxPlayers) {
		return -1, "", ErrFull
	}
	if err := g.add(Player{Name: name, Joined: true}); err != nil {
		return -1, "", err
	}
	p := &g.Players[len(g.Players)-1]
	token, err = g.occupy(p, key)
	return p.ID, token, err
}

// LoginResult beschreibt den Ausgang einer Anmeldung mit Sicherheitszahl.
type LoginResult struct {
	Token       string    // gesetzt bei Erfolg
	LockedUntil time.Time // gesetzt, wenn der Name gesperrt ist
}

// Login öffnet einen vergebenen Namen mit der Sicherheitszahl. Eine falsche
// Zahl ist kein Fehler im Sinne der Regeln, denn sie verändert den Zustand.
func (g *Game) Login(i int, session, number string, now time.Time) (LoginResult, error) {
	p, err := g.player(i)
	if err != nil {
		return LoginResult{}, err
	}
	if cur := g.PlayerByToken(session); cur >= 0 && cur != i {
		return LoginResult{}, ErrOtherPlayer
	}
	if !p.Claimed() {
		return LoginResult{}, ErrNotTaken
	}
	if now.Before(p.LockedTo) {
		return LoginResult{LockedUntil: p.LockedTo}, nil
	}
	if subtle.ConstantTimeCompare([]byte(number), []byte(p.Number)) == 1 {
		p.Fails, p.LockedTo = 0, time.Time{}
		return LoginResult{Token: g.addSession(p)}, nil
	}
	p.Fails++
	p.Alerts++
	g.Rev++
	if p.Fails < freeAttempts {
		return LoginResult{}, nil
	}
	lock := maxLock
	// Ab dem fünften Schritt ist die Obergrenze erreicht. Die Abfrage schützt vor Überlauf.
	if steps := p.Fails - freeAttempts; steps < 4 {
		lock = min(firstLock<<steps, maxLock)
	}
	p.LockedTo = now.Add(lock)
	return LoginResult{LockedUntil: p.LockedTo}, nil
}

func (g *Game) addSession(p *Player) string {
	b := make([]byte, tokenBytes)
	_, _ = rand.Read(b)
	token := base64.RawURLEncoding.EncodeToString(b)
	p.Tokens = append(p.Tokens, hash(token))
	if len(p.Tokens) > maxDevices {
		p.Tokens = slices.Delete(p.Tokens, 0, len(p.Tokens)-maxDevices)
	}
	g.Rev++
	return token
}

func hash(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// Release gibt den Namen der Person i wieder frei. Alle Sitzungen und die Zahl
// verfallen. Wer sich selbst eingetragen hat, verschwindet ganz von der Liste.
func (g *Game) Release(i int) error {
	p, err := g.player(i)
	if err != nil {
		return err
	}
	if !g.StartedAt.IsZero() {
		return ErrStarted
	}
	if p.Joined {
		g.Players = slices.DeleteFunc(g.Players, func(o Player) bool { return o.ID == i })
	} else {
		*p = Player{ID: p.ID, Name: p.Name}
	}
	g.Rev++
	return nil
}

// Drawer zieht für n Personen je zwei Missionen.
type Drawer interface {
	Draw(n int, o missions.Options) ([][2]missions.Mission, error)
}

// Start lost einmalig für alle Namen aus. Jeder weitere Aufruf ändert nichts.
// revealAt setzt die Uhrzeit der Auflösung neu, leer bleibt die geplante.
func (g *Game) Start(d Drawer, revealAt, now time.Time) error {
	if !g.StartedAt.IsZero() {
		return nil
	}
	if g.ClaimedCount() < MinToStart {
		return ErrTooFew
	}
	if revealAt.IsZero() {
		revealAt = g.RevealAt
		if !now.Before(revealAt) {
			return ErrTooLate
		}
	} else if !revealAt.After(now) || revealAt.Sub(now) > MaxRevealIn {
		return ErrRevealTime
	}
	drawn, err := d.Draw(len(g.Players), g.Options)
	if errors.Is(err, missions.ErrTooFew) {
		return ErrMissions // die Liste wurde seit dem Erstellen gekürzt
	}
	if err != nil {
		return err
	}
	for i := range g.Players {
		g.Players[i].Missions = drawn[i][:]
	}
	g.StartedAt, g.RevealAt = now, revealAt
	g.Rev++
	return nil
}

// ClaimedCount zählt die vergebenen Namen.
func (g *Game) ClaimedCount() int {
	n := 0
	for i := range g.Players {
		if g.Players[i].Claimed() {
			n++
		}
	}
	return n
}

// AllRevealed meldet, ob alle Personen aufgedeckt sind.
func (g *Game) AllRevealed() bool {
	return !slices.ContainsFunc(g.Players, func(p Player) bool { return !p.Revealed })
}

// Reveal deckt die Missionen einer Person auf.
func (g *Game) Reveal(i int, now time.Time) error {
	if g.Phase(now) != Reveal {
		return ErrTooEarly
	}
	p, err := g.player(i)
	if err != nil {
		return err
	}
	if !p.Revealed {
		p.Revealed = true
		g.Rev++
	}
	return nil
}

// SetBusted markiert eine aufgedeckte Mission als aufgeflogen oder unentdeckt.
func (g *Game) SetBusted(i, mission int, busted bool, now time.Time) error {
	if g.Phase(now) != Reveal {
		return ErrTooEarly
	}
	p, err := g.player(i)
	if err != nil {
		return err
	}
	if mission < 0 || mission >= len(p.Busted) {
		return ErrNoMission
	}
	if !p.Revealed {
		return ErrNotRevealed
	}
	if p.Busted[mission] != busted {
		p.Busted[mission] = busted
		g.Rev++
	}
	return nil
}

// SetAward vergibt einen Preis. Mit i = -1 wird das Ergebnis gelöscht.
func (g *Game) SetAward(award, i int, now time.Time) error {
	if g.Phase(now) != Reveal {
		return ErrTooEarly
	}
	if award < 0 || award >= len(g.Winners) {
		return ErrNoAward
	}
	if i != -1 {
		if _, err := g.player(i); err != nil {
			return err
		}
	}
	if !g.AllRevealed() {
		return ErrAwardTooSoon
	}
	if g.Winners[award] != i {
		g.Winners[award] = i
		g.Rev++
	}
	return nil
}
