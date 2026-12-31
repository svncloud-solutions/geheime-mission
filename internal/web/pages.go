package web

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"

	go_qr "github.com/piglig/go-qr"

	"github.com/svncloud-solutions/geheime-mission/internal/game"
	"github.com/svncloud-solutions/geheime-mission/internal/missions"
	"github.com/svncloud-solutions/geheime-mission/internal/store"
)

const (
	inputTime = "2006-01-02T15:04"
	maxListed = 20 // so viele offene Spiele zeigt die Startseite
)

type newView struct {
	Names              []string
	MaxPlayers         int
	MaxNameLen         int
	MaxTitleLen        int
	Title              string
	RevealAt, Min, Max string
	Theme              string
	Themes             []theme
	Essen              bool
	Error              string
	Games              []listedGame
	MoreGames          bool
	MaxListed          int
}

type listedGame struct {
	ID, Title, Names, Status string
	created                  time.Time
}

// openGames liefert die neuesten Spiele für die Startseite. Aufgelöste Runden fallen nach einem Tag heraus.
func (s *Server) openGames() (list []listedGame, more bool) {
	if !s.ListGames {
		return nil, false
	}
	now := s.Now()
	s.Store.Each(func(g *game.Game) {
		at := g.RevealAt.In(s.Location)
		l := listedGame{ID: g.ID, Title: g.Title, created: g.CreatedAt}
		if l.Title == "" {
			c := g.CreatedAt.In(s.Location)
			l.Title = fmt.Sprintf("Spiel vom %d. %s", c.Day(), months[c.Month()-1])
		}
		switch g.Phase(now) {
		case game.Lobby:
			l.Status = "Noch nicht gestartet"
		case game.Running:
			l.Status = "Läuft. Auflösung: " + dayLabel(at) + ", " + clockLabel(at)
		default:
			if now.After(g.RevealAt.Add(game.Retention)) {
				return
			}
			l.Status = "Zeit für die Auflösung"
		}
		names := make([]string, len(g.Players))
		for i := range g.Players {
			names[i] = g.Players[i].Name
		}
		l.Names = strings.Join(names, ", ")
		list = append(list, l)
	})
	slices.SortFunc(list, func(a, b listedGame) int {
		return cmp.Or(b.created.Compare(a.created), strings.Compare(a.ID, b.ID))
	})
	if len(list) > maxListed {
		return list[:maxListed], true
	}
	return list, false
}

func (s *Server) newView() newView {
	now := s.Now().In(s.Location)
	games, more := s.openGames()
	return newView{
		Games: games, MoreGames: more, MaxListed: maxListed,
		MaxPlayers: game.MaxPlayers,
		MaxNameLen: game.MaxNameLen, MaxTitleLen: game.MaxTitleLen,
		RevealAt: nextMidnight(now).Format(inputTime),
		Min:      now.Format(inputTime),
		Max:      now.Add(game.MaxRevealIn).Format(inputTime),
		Theme:    themeFor(now),
		Themes:   themes,
	}
}

func nextMidnight(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day()+1, 0, 0, 0, 0, t.Location())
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
	for _, n := range r.PostForm["name"] {
		if strings.TrimSpace(n) != "" {
			v.Names = append(v.Names, n)
		}
	}
	names := v.Names
	v.Names = names[:min(len(names), game.MaxPlayers)]
	v.Title = r.PostForm.Get("titel")
	v.RevealAt, v.Essen = r.PostForm.Get("reveal"), r.PostForm.Get("essen") != ""
	if t := r.PostForm.Get("thema"); validTheme(t) {
		v.Theme = t
	}

	now := s.Now()
	revealAt, err := time.ParseInLocation(inputTime, v.RevealAt, s.Location)
	if err != nil {
		fail(http.StatusUnprocessableEntity, "Gib Tag und Uhrzeit der Auflösung an.")
		return
	}
	opts := missions.Options{Theme: v.Theme, Essen: v.Essen, Year: now.In(s.Location).Year()}
	g, err := game.New(names, revealAt, now, opts)
	if err == nil {
		err = g.SetTitle(v.Title)
	}
	if err != nil {
		var re *game.RuleError
		if !errors.As(err, &re) {
			re = &game.RuleError{Text: "Das hat nicht geklappt. Versuch es nochmal."}
		}
		fail(http.StatusUnprocessableEntity, re.Text)
		return
	}
	if n := s.Missions.Capacity(opts); len(names) > n {
		fail(http.StatusUnprocessableEntity, fmt.Sprintf("Die Missionsliste reicht für diese Auswahl nur für %d Personen.", n))
		return
	}
	if !s.limiter.allow(clientKey(r, s.TrustProxy), now) {
		w.Header().Set("Retry-After", "3600")
		fail(http.StatusTooManyRequests, "Von hier kamen gerade sehr viele neue Spiele. Versuch es später nochmal.")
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
	// Das Fragment zeigt nur dieser Person zuerst Link und Spielkarte.
	http.Redirect(w, r, "/g/"+g.ID+"#neu", http.StatusSeeOther)
}

type gameView struct {
	ID, Invite string
	Title      string // leer, wenn keiner vergeben ist
	State      string // JSON für das Script
	ETag       string
	Phase      game.Phase
	Me         string // ID der Person oder leer
	Theme      string
	When, Day  string // geplante Auflösung
	Until      string // so lange gilt der Link
	MaxNameLen int
	Awards     []string
	QRPath     string
	QRSize     int
}

func (s *Server) gamePage(w http.ResponseWriter, r *http.Request) { s.showGame(w, r, "game.html") }

// cardPage ist die druckbare Spielkarte. Sie nennt keine Namen, denn sie hängt offen aus.
func (s *Server) cardPage(w http.ResponseWriter, r *http.Request) { s.showGame(w, r, "card.html") }

func (s *Server) showGame(w http.ResponseWriter, r *http.Request, page string) {
	id := r.PathValue("id")
	var v gameView
	err := s.Store.View(id, func(g *game.Game) {
		now := s.Now()
		me := g.PlayerByToken(session(r, id))
		body := s.stateJSON(g, me, now)
		at := g.RevealAt.In(s.Location)
		v = gameView{
			ID: id, Title: g.Title, Invite: s.PublicURL.String() + "/g/" + id,
			State: string(body), ETag: etag(body), Phase: g.Phase(now), Theme: g.Options.Theme,
			When: clockLabel(at), Day: dayLabel(at), Until: dayLabel(g.ExpiresAt().In(s.Location)),
			MaxNameLen: game.MaxNameLen, Awards: game.Awards[:],
		}
		if me >= 0 {
			v.Me = fmt.Sprint(me)
		}
	})
	if err != nil {
		s.notFound(w)
		return
	}
	if v.QRPath, v.QRSize, err = qrPath(v.Invite); err != nil {
		s.Log.Error("QR-Code", "error", err)
	}
	s.render(w, http.StatusOK, page, v)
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
