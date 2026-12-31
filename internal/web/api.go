package web

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"time"

	"github.com/svncloud-solutions/geheime-mission/internal/game"
	"github.com/svncloud-solutions/geheime-mission/internal/missions"
	"github.com/svncloud-solutions/geheime-mission/internal/store"
)

// stateView ist der Stand für einen Betrachter. Sicherheitszahlen kommen hier
// nie vor, Missionen nur von aufgedeckten Personen.
type stateView struct {
	Phase    game.Phase `json:"phase"`
	RevealAt time.Time  `json:"revealAt"`
	When     string     `json:"when"`    // Uhrzeit der Auflösung in Worten
	Day      string     `json:"day"`     // und der Tag dazu
	StartAt  string     `json:"startAt"` // Vorschlag für das Eingabefeld beim Start
	TooLate  bool       `json:"tooLate"` // Lobby, deren Auflösungszeit vorbei ist
	CanJoin  bool       `json:"canJoin"` // weitere Personen können sich eintragen
	Me       *int       `json:"me"`
	Alerts   int        `json:"alerts"` // Fehlversuche mit dem eigenen Namen
	Players  []stateFor `json:"players"`
	Winners  [3]int     `json:"winners"`
	Open     bool       `json:"open"` // alle aufgedeckt, Preise möglich
}

type stateFor struct {
	ID       int           `json:"id"`
	Name     string        `json:"name"`
	Claimed  bool          `json:"claimed"`
	Revealed bool          `json:"revealed"`
	Missions []missionView `json:"missions,omitempty"`
}

type missionView struct {
	Kind   missions.Kind `json:"kind"`
	Title  string        `json:"title"`
	Hint   string        `json:"hint"`
	Busted bool          `json:"busted"`
}

func missionViews(p *game.Player) []missionView {
	var out []missionView
	for i, m := range p.Missions {
		out = append(out, missionView{m.Kind, m.Text, m.Hint, p.Busted[i]})
	}
	return out
}

func (s *Server) state(g *game.Game, me int, now time.Time) stateView {
	phase, at := g.Phase(now), g.RevealAt.In(s.Location)
	v := stateView{
		Phase: phase, RevealAt: g.RevealAt.UTC(), Winners: g.Winners,
		When: clockLabel(at), Day: dayLabel(at), StartAt: at.Format(inputTime),
		TooLate: phase == game.Lobby && !now.Before(g.RevealAt),
		CanJoin: phase == game.Lobby && len(g.Players) < s.limit(g),
		Players: []stateFor{},
	}
	if v.TooLate {
		v.StartAt = nextMidnight(now.In(s.Location)).Format(inputTime)
	}
	in := me >= 0
	if in {
		v.Me, v.Alerts = &me, g.Player(me).Alerts
	}
	for i := range g.Players {
		p := &g.Players[i]
		x := stateFor{ID: p.ID, Name: p.Name, Claimed: p.Claimed()}
		if in && phase == game.Reveal && p.Revealed {
			x.Revealed, x.Missions = true, missionViews(p)
		}
		v.Players = append(v.Players, x)
	}
	v.Open = in && phase == game.Reveal && g.AllRevealed()
	if !in {
		v.Winners = [3]int{-1, -1, -1}
	}
	return v
}

// limit ist die größte Runde, für die Regeln und Missionsliste reichen.
func (s *Server) limit(g *game.Game) int {
	return min(game.MaxPlayers, s.Missions.Capacity(g.Options))
}

func (s *Server) stateJSON(g *game.Game, me int, now time.Time) []byte {
	b, err := json.Marshal(s.state(g, me, now))
	if err != nil {
		panic(err) // nur einfache Felder, kann nicht scheitern
	}
	return b
}

func etag(b []byte) string {
	h := sha256.Sum256(b)
	return `"` + hex.EncodeToString(h[:12]) + `"`
}

func writeState(w http.ResponseWriter, r *http.Request, body []byte) {
	tag := etag(body)
	h := w.Header()
	h.Set("ETag", tag)
	h.Set("Cache-Control", "no-store")
	h.Set("Vary", "Cookie")
	if r.Method == http.MethodGet && r.Header.Get("If-None-Match") == tag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	h.Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(body)
}

func cookieName(id string) string { return "gm_" + id }

func session(r *http.Request, id string) string {
	c, err := r.Cookie(cookieName(id))
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Server) setSession(w http.ResponseWriter, id, token string, until time.Time) {
	c := &http.Cookie{
		Name: cookieName(id), Value: token, Path: "/",
		HttpOnly: true, Secure: s.PublicURL.Scheme == "https", SameSite: http.SameSiteLaxMode,
		Expires: until, MaxAge: int(until.Sub(s.Now()).Seconds()),
	}
	if token == "" {
		c.Expires, c.MaxAge = time.Unix(1, 0), -1
	}
	http.SetCookie(w, c)
}

// fail übersetzt Fehler in eine Antwort.
func (s *Server) fail(w http.ResponseWriter, err error) {
	var re *game.RuleError
	switch {
	case errors.Is(err, store.ErrNotFound):
		s.problem(w, http.StatusNotFound, "not_found", "Dieses Spiel gibt es nicht mehr.")
	case errors.As(err, &re):
		status := http.StatusConflict
		switch {
		case errors.Is(err, game.ErrNotLoggedIn):
			status = http.StatusUnauthorized
		case errors.Is(err, game.ErrTooEarly):
			status = http.StatusForbidden
		case errors.Is(err, game.ErrNoPlayer), errors.Is(err, game.ErrNoMission), errors.Is(err, game.ErrNoAward):
			status = http.StatusBadRequest
		}
		s.problem(w, status, re.Code, re.Text)
	default:
		s.Log.Error("Änderung gescheitert", "error", err)
		s.problem(w, http.StatusInternalServerError, "internal", "Das hat nicht geklappt. Versuch es nochmal.")
	}
}

func (s *Server) decode(w http.ResponseWriter, r *http.Request, v any) bool {
	err := json.NewDecoder(r.Body).Decode(v)
	if err == nil {
		return true
	}
	var tooBig *http.MaxBytesError
	if errors.As(err, &tooBig) {
		s.problem(w, http.StatusRequestEntityTooLarge, "too_large", "Die Anfrage ist zu groß.")
	} else {
		s.problem(w, http.StatusBadRequest, "bad_request", "Die Anfrage ist ungültig.")
	}
	return false
}

func (s *Server) apiState(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var body []byte
	if err := s.Store.View(id, func(g *game.Game) {
		body = s.stateJSON(g, g.PlayerByToken(session(r, id)), s.Now())
	}); err != nil {
		s.fail(w, err)
		return
	}
	writeState(w, r, body)
}

func (s *Server) apiMe(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var out struct {
		Name     string        `json:"name"`
		Number   string        `json:"number"`
		Missions []missionView `json:"missions"`
	}
	in := false
	if err := s.Store.View(id, func(g *game.Game) {
		if i := g.PlayerByToken(session(r, id)); i >= 0 {
			p := g.Player(i)
			in, out.Name, out.Number, out.Missions = true, p.Name, p.Number, missionViews(p)
		}
	}); err != nil {
		s.fail(w, err)
		return
	}
	if !in {
		s.fail(w, game.ErrNotLoggedIn)
		return
	}
	s.json(w, http.StatusOK, out)
}

// playerRequest benennt eine Person über ihre ID. Ein fehlendes Feld darf nicht
// als Person 0 gelten.
type playerRequest struct {
	Player *int `json:"player"`
}

func (p playerRequest) id() int {
	if p.Player == nil {
		return -1
	}
	return *p.Player
}

func (s *Server) apiClaim(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		playerRequest
		Key string `json:"key"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	var token, number string
	var until time.Time
	err := s.Store.Update(id, func(g *game.Game) (err error) {
		if token, err = g.Claim(in.id(), session(r, id), in.Key); err != nil {
			return err
		}
		number, until = g.Player(in.id()).Number, g.CreatedAt.Add(game.MaxLife)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.setSession(w, id, token, until)
	s.json(w, http.StatusOK, map[string]string{"number": number})
}

func (s *Server) apiJoin(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		Name string `json:"name"`
		Key  string `json:"key"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	var token, number string
	var until time.Time
	err := s.Store.Update(id, func(g *game.Game) error {
		me, t, err := g.Join(in.Name, session(r, id), in.Key, s.limit(g))
		if err != nil {
			return err
		}
		token, number, until = t, g.Player(me).Number, g.CreatedAt.Add(game.MaxLife)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	s.setSession(w, id, token, until)
	s.json(w, http.StatusOK, map[string]string{"number": number})
}

func (s *Server) apiLogin(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	var in struct {
		playerRequest
		Number string `json:"number"`
	}
	if !s.decode(w, r, &in) {
		return
	}
	now := s.Now()
	var res game.LoginResult
	var until time.Time
	var body []byte
	err := s.Store.Update(id, func(g *game.Game) (err error) {
		res, err = g.Login(in.id(), session(r, id), in.Number, now)
		if err == nil && res.Token != "" {
			until, body = g.CreatedAt.Add(game.MaxLife), s.stateJSON(g, in.id(), now)
		}
		return err
	})
	switch {
	case err != nil:
		s.fail(w, err)
	case res.Token != "":
		s.setSession(w, id, res.Token, until)
		writeState(w, r, body)
	case !res.LockedUntil.IsZero():
		wait := res.LockedUntil.Sub(now)
		w.Header().Set("Retry-After", fmt.Sprint(int(math.Ceil(wait.Seconds()))))
		n, unit := int(math.Ceil(wait.Minutes())), "Minuten"
		if n == 1 {
			unit = "Minute"
		}
		s.problem(w, http.StatusTooManyRequests, "locked",
			fmt.Sprintf("Zu viele Fehlversuche. Versuch es in %d %s nochmal.", n, unit))
	default:
		s.problem(w, http.StatusForbidden, "wrong_number", "Die Zahl stimmt nicht.")
	}
}

func (s *Server) apiRelease(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	s.change(w, r, func(g *game.Game, me int, _ time.Time) error { return g.Release(me) }, func() {
		s.setSession(w, id, "", time.Time{})
	})
}

func (s *Server) apiStart(w http.ResponseWriter, r *http.Request) {
	var in struct {
		RevealAt string `json:"revealAt"` // leer behält die geplante Uhrzeit
	}
	if !s.decode(w, r, &in) {
		return
	}
	var at time.Time
	if in.RevealAt != "" {
		var err error
		if at, err = time.ParseInLocation(inputTime, in.RevealAt, s.Location); err != nil {
			s.fail(w, game.ErrRevealTime)
			return
		}
	}
	s.change(w, r, func(g *game.Game, _ int, now time.Time) error { return g.Start(s.Missions, at, now) }, nil)
}

func (s *Server) apiReveal(w http.ResponseWriter, r *http.Request) {
	var in playerRequest
	if s.decode(w, r, &in) {
		s.change(w, r, func(g *game.Game, _ int, now time.Time) error { return g.Reveal(in.id(), now) }, nil)
	}
}

func (s *Server) apiBusted(w http.ResponseWriter, r *http.Request) {
	in := struct {
		playerRequest
		Mission int  `json:"mission"`
		Busted  bool `json:"busted"`
	}{Mission: -1}
	if s.decode(w, r, &in) {
		s.change(w, r, func(g *game.Game, _ int, now time.Time) error {
			return g.SetBusted(in.id(), in.Mission, in.Busted, now)
		}, nil)
	}
}

func (s *Server) apiAward(w http.ResponseWriter, r *http.Request) {
	in := struct {
		playerRequest     // null löscht das Ergebnis
		Award         int `json:"award"`
	}{Award: -1}
	if s.decode(w, r, &in) {
		s.change(w, r, func(g *game.Game, _ int, now time.Time) error {
			return g.SetAward(in.Award, in.id(), now)
		}, nil)
	}
}

// change führt eine Änderung für eine angemeldete Person aus und antwortet mit
// dem neuen Stand. before läuft nach Erfolg, aber vor dem Schreiben der Antwort.
func (s *Server) change(w http.ResponseWriter, r *http.Request, fn func(g *game.Game, me int, now time.Time) error, before func()) {
	id, now := r.PathValue("id"), s.Now()
	var body []byte
	err := s.Store.Update(id, func(g *game.Game) error {
		token := session(r, id)
		me := g.PlayerByToken(token)
		if me < 0 {
			return game.ErrNotLoggedIn
		}
		if err := fn(g, me, now); err != nil {
			return err
		}
		body = s.stateJSON(g, g.PlayerByToken(token), now)
		return nil
	})
	if err != nil {
		s.fail(w, err)
		return
	}
	if before != nil {
		before()
	}
	writeState(w, r, body)
}
