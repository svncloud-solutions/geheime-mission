package web

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	go_qr "github.com/piglig/go-qr"

	"github.com/svncloud-solutions/geheime-mission/internal/game"
	"github.com/svncloud-solutions/geheime-mission/internal/missions"
	"github.com/svncloud-solutions/geheime-mission/internal/store"
)

const inputTime = "2006-01-02T15:04"

type newView struct {
	Names              []string
	MaxPlayers         int
	MaxNameLen         int
	RevealAt, Min, Max string
	Silvester, Essen   bool
	Error              string
	When               string // für die Spielregeln
}

func (s *Server) newView() newView {
	now := s.Now().In(s.Location)
	return newView{
		Names:      make([]string, 4),
		MaxPlayers: game.MaxPlayers,
		MaxNameLen: game.MaxNameLen,
		RevealAt:   time.Date(now.Year(), now.Month(), now.Day()+1, 0, 0, 0, 0, s.Location).Format(inputTime),
		Min:        now.Format(inputTime),
		Max:        now.Add(game.MaxRevealIn).Format(inputTime),
		Silvester:  now.Month() == time.December && now.Day() == 31,
		When:       "zur vereinbarten Uhrzeit",
	}
}

func (s *Server) newPage(w http.ResponseWriter, _ *http.Request) {
	s.render(w, http.StatusOK, "new.html", s.newView())
}

func (s *Server) createGame(w http.ResponseWriter, r *http.Request) {
	v := s.newView()
	fail := func(status int, msg string) {
		v.Error = msg
		s.render(w, status, "new.html", v)
	}
	if err := r.ParseForm(); err != nil {
		fail(http.StatusBadRequest, "Das Formular kam nicht vollständig an. Versuch es nochmal.")
		return
	}

	var names []string
	for _, n := range r.PostForm["name"] {
		if strings.TrimSpace(n) != "" {
			names = append(names, n)
		}
	}
	v.RevealAt, v.Silvester, v.Essen = r.PostForm.Get("reveal"), r.PostForm.Get("silvester") != "", r.PostForm.Get("essen") != ""
	if len(names) <= game.MaxPlayers {
		v.Names = append([]string{}, names...)
		for len(v.Names) < game.MinPlayers {
			v.Names = append(v.Names, "")
		}
	}

	now := s.Now()
	revealAt, err := time.ParseInLocation(inputTime, v.RevealAt, s.Location)
	if err != nil {
		fail(http.StatusUnprocessableEntity, "Gib Tag und Uhrzeit der Auflösung an.")
		return
	}
	opts := missions.Options{Silvester: v.Silvester, Essen: v.Essen, Year: now.In(s.Location).Year()}
	g, err := game.New(names, revealAt, now, opts)
	if err != nil {
		var re *game.RuleError
		if !errors.As(err, &re) {
			re = &game.RuleError{Text: "Das hat nicht geklappt. Versuch es nochmal."}
		}
		fail(http.StatusUnprocessableEntity, re.Text)
		return
	}
	if n := s.Missions.Capacity(opts); len(names) > n {
		fail(http.StatusUnprocessableEntity, fmt.Sprintf("Mit diesen Schaltern reicht die Missionsliste nur für %d Personen.", n))
		return
	}
	if !s.limiter.allow(clientKey(r, s.TrustProxy), now) {
		w.Header().Set("Retry-After", "3600")
		fail(http.StatusTooManyRequests, "Von hier kamen gerade sehr viele neue Spiele. Versuch es in einer Stunde nochmal.")
		return
	}
	if err := s.Store.Create(g); errors.Is(err, store.ErrFull) {
		fail(http.StatusServiceUnavailable, "Gerade laufen zu viele Spiele. Versuch es später nochmal.")
		return
	} else if err != nil {
		s.Log.Error("Spiel anlegen", "error", err)
		fail(http.StatusInternalServerError, "Das hat nicht geklappt. Versuch es nochmal.")
		return
	}
	http.Redirect(w, r, "/g/"+g.ID, http.StatusSeeOther)
}

type playerView struct {
	Index int
	Name  string
	Size  string // Schriftgröße auf dem Pfännchen
}

type gameView struct {
	ID, Invite string
	State      string // JSON für das Script
	ETag       string
	Phase      game.Phase
	Me         string // Index oder leer
	When, Day  string
	Silvester  bool
	Players    []playerView
	Awards     []string
	QRPath     string
	QRSize     int
}

func (s *Server) gamePage(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	now := s.Now()
	var v gameView
	var body []byte
	err := s.Store.View(id, func(g *game.Game) {
		me := g.PlayerByToken(session(r, id))
		body = s.stateJSON(g, me, now)
		at := g.RevealAt.In(s.Location)
		v = gameView{
			ID: id, Invite: s.PublicURL.String() + "/g/" + id,
			State: string(body), ETag: etag(body),
			Phase: g.Phase(now), When: clockLabel(at), Day: dayLabel(at),
			Silvester: g.Options.Silvester, Awards: game.Awards[:],
		}
		if me >= 0 {
			v.Me = fmt.Sprint(me)
		}
		for i, p := range g.Players {
			v.Players = append(v.Players, playerView{i, p.Name, nameSize(p.Name)})
		}
	})
	if err != nil {
		s.notFound(w)
		return
	}
	if v.QRPath, v.QRSize, err = qrPath(v.Invite); err != nil {
		s.Log.Error("QR-Code", "error", err)
	}
	s.render(w, http.StatusOK, "game.html", v)
}

func nameSize(n string) string {
	switch c := utf8.RuneCountInString(n); {
	case c <= 7:
		return "s"
	case c <= 12:
		return "m"
	default:
		return "l"
	}
}

func clockLabel(t time.Time) string {
	if t.Minute() == 0 {
		return fmt.Sprintf("%d Uhr", t.Hour())
	}
	return t.Format("15:04") + " Uhr"
}

var (
	weekdays = [...]string{"Sonntag", "Montag", "Dienstag", "Mittwoch", "Donnerstag", "Freitag", "Samstag"}
	months   = [...]string{"Januar", "Februar", "März", "April", "Mai", "Juni", "Juli", "August", "September", "Oktober", "November", "Dezember"}
)

func dayLabel(t time.Time) string {
	return fmt.Sprintf("%s, %d. %s", weekdays[t.Weekday()], t.Day(), months[t.Month()-1])
}

// qrPath zeichnet den QR-Code als SVG-Pfad samt Ruhezone von vier Modulen.
func qrPath(text string) (string, int, error) {
	const quiet = 4
	qr, err := go_qr.EncodeText(text, go_qr.Medium)
	if err != nil {
		return "", 0, err
	}
	var b strings.Builder
	n := qr.Size()
	for y := range n {
		for x := 0; x < n; x++ {
			start := x
			for x < n && qr.Module(x, y) {
				x++
			}
			if x > start {
				fmt.Fprintf(&b, "M%d %dh%dv1H%dz", start+quiet, y+quiet, x-start, start+quiet)
			}
		}
	}
	return b.String(), n + 2*quiet, nil
}

// problem antwortet mit einem Fehler, den der Client anzeigen kann.
func (s *Server) problem(w http.ResponseWriter, status int, code, text string) {
	s.json(w, status, map[string]string{"error": code, "message": text})
}

func (s *Server) json(w http.ResponseWriter, status int, v any) {
	b, err := json.Marshal(v)
	if err != nil {
		s.Log.Error("JSON", "error", err)
		http.Error(w, "Interner Fehler", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = w.Write(b)
}
