// Package web enthält Handler, Middleware, Templates und statische Dateien.
package web

import (
	"bytes"
	"html/template"
	"log/slog"
	"net/http"
	"net/url"
	"sync/atomic"
	"time"

	"github.com/svncloud-solutions/geheime-mission/internal/missions"
	"github.com/svncloud-solutions/geheime-mission/internal/store"
)

const (
	gamesPerHour = 10
	gamesPerDay  = 30 // Spiele leben bis zu einer Woche, ein Anschluss soll den Platz nicht füllen
	maxBody      = 16 << 10
)

// Config verdrahtet den Server mit seiner Umgebung.
type Config struct {
	PublicURL  *url.URL // ohne Schrägstrich am Ende
	TrustProxy bool
	ListGames  bool // offene Spiele auf der Startseite zeigen
	Missions   *missions.List
	Store      store.Store
	Location   *time.Location
	Now        func() time.Time
	Log        *slog.Logger
}

// Server beantwortet alle Anfragen.
type Server struct {
	Config
	tmpl    *template.Template
	static  *assets
	limiter *limiter
	ready   atomic.Bool
}

// New bereitet Templates und statische Dateien vor.
func New(c Config) (*Server, error) {
	a, err := loadAssets()
	if err != nil {
		return nil, err
	}
	scenes, err := loadScenes()
	if err != nil {
		return nil, err
	}
	t, err := template.New("").Funcs(template.FuncMap{
		"asset":  a.url,
		"color":  themeColor,
		"scene":  func(theme string) template.HTML { return scenes[theme] },
		"public": func(p string) string { return c.PublicURL.String() + p },
	}).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	s := &Server{Config: c, tmpl: t, static: a, limiter: newLimiter(gamesPerHour, gamesPerDay)}
	s.ready.Store(true)
	return s, nil
}

// SetReady steuert /readyz, damit beim Beenden keine neuen Anfragen eintreffen.
func (s *Server) SetReady(ok bool) { s.ready.Store(ok) }

// Cleanup verwirft abgelaufene Einträge des Ratenlimits.
func (s *Server) Cleanup() { s.limiter.cleanup(s.Now()) }

// Handler liefert alle Routen samt Middleware.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", s.newPage)
	mux.HandleFunc("POST /games", s.createGame)
	mux.HandleFunc("GET /g/{id}", s.gamePage)
	mux.HandleFunc("GET /g/{id}/karte", s.cardPage)
	mux.HandleFunc("GET /api/g/{id}", s.apiState)
	mux.HandleFunc("GET /api/g/{id}/me", s.apiMe)
	mux.HandleFunc("POST /api/g/{id}/claim", s.apiClaim)
	mux.HandleFunc("POST /api/g/{id}/join", s.apiJoin)
	mux.HandleFunc("POST /api/g/{id}/login", s.apiLogin)
	mux.HandleFunc("POST /api/g/{id}/release", s.apiRelease)
	mux.HandleFunc("POST /api/g/{id}/start", s.apiStart)
	mux.HandleFunc("POST /api/g/{id}/reveal", s.apiReveal)
	mux.HandleFunc("POST /api/g/{id}/busted", s.apiBusted)
	mux.HandleFunc("POST /api/g/{id}/award", s.apiAward)
	mux.HandleFunc("GET /static/{path...}", s.static.serve)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok\n")) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, _ *http.Request) {
		if !s.ready.Load() {
			http.Error(w, "wird beendet", http.StatusServiceUnavailable)
			return
		}
		_, _ = w.Write([]byte("ok\n"))
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) { s.notFound(w) })

	csrf := http.NewCrossOriginProtection()
	csrf.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.problem(w, http.StatusForbidden, "cross_origin", "Diese Anfrage kam von einer fremden Seite.")
	}))
	return s.logging(s.headers(csrf.Handler(limitBody(mux))))
}

func (s *Server) render(w http.ResponseWriter, status int, name string, data any) {
	var b bytes.Buffer
	if err := s.tmpl.ExecuteTemplate(&b, name, data); err != nil {
		s.Log.Error("Template", "template", name, "error", err)
		http.Error(w, "Interner Fehler", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_, _ = b.WriteTo(w)
}

// notFound ist für unbekannte und abgelaufene Spiele dieselbe Seite.
func (s *Server) notFound(w http.ResponseWriter) {
	s.render(w, http.StatusNotFound, "error.html", nil)
}
