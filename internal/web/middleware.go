package web

import (
	"net/http"
	"net/netip"
	"runtime/debug"
	"strings"
	"sync"
	"time"
)

const csp = "default-src 'none'; script-src 'self'; style-src 'self'; font-src 'self'; img-src 'self'; " +
	"connect-src 'self'; form-action 'self'; base-uri 'none'; frame-ancestors 'none'"

func (s *Server) headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Robots-Tag", "noindex")
		next.ServeHTTP(w, r)
	})
}

// limitBody ersetzt den Body in derselben Anfrage. http.MaxBytesHandler würde
// sie kopieren, dann ginge das Routenmuster für das Log verloren.
func limitBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, maxBody)
		next.ServeHTTP(w, r)
	})
}

type recorder struct {
	http.ResponseWriter
	status int
}

func (r *recorder) WriteHeader(code int) {
	if r.status == 0 {
		r.status = code
	}
	r.ResponseWriter.WriteHeader(code)
}

func (r *recorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	return r.ResponseWriter.Write(b)
}

func (r *recorder) Unwrap() http.ResponseWriter { return r.ResponseWriter }

// logging schreibt nur das Routenmuster, nie den Pfad: Er enthält die Spiel-ID.
func (s *Server) logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &recorder{ResponseWriter: w}
		defer func() {
			if v := recover(); v != nil {
				s.Log.Error("Absturz im Handler", "route", r.Pattern, "panic", v, "stack", string(debug.Stack()))
				if rec.status == 0 {
					http.Error(rec, "Interner Fehler", http.StatusInternalServerError)
				}
			}
			log := s.Log.Info
			if rec.status < 400 && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
				log = s.Log.Debug // Polling und Probes
			}
			log("Anfrage", "method", r.Method, "route", r.Pattern, "status", rec.status, "ms", time.Since(start).Milliseconds())
		}()
		next.ServeHTTP(rec, r)
	})
}

// clientKey fasst Anfragen eines Anschlusses für das Ratenlimit zusammen.
func clientKey(r *http.Request, trustProxy bool) string {
	addr := func(s string) (netip.Addr, bool) {
		s = strings.TrimSpace(s)
		if ap, err := netip.ParseAddrPort(s); err == nil {
			return ap.Addr().Unmap().WithZone(""), true
		}
		a, err := netip.ParseAddr(s)
		return a.Unmap().WithZone(""), err == nil
	}
	ip, ok := addr(r.RemoteAddr)
	if trustProxy {
		// Nur der letzte Eintrag stammt vom eigenen Proxy.
		all := strings.Split(strings.Join(r.Header.Values("X-Forwarded-For"), ","), ",")
		if fwd, valid := addr(all[len(all)-1]); valid {
			ip, ok = fwd, true
		}
	}
	if !ok {
		return "unbekannt"
	}
	if ip.Is6() {
		p, _ := ip.Prefix(64)
		return p.String()
	}
	return ip.String()
}

// limiter erlaubt je Schlüssel eine Höchstzahl an Ereignissen je Stunde und je Tag.
type limiter struct {
	perHour, perDay int
	mu              sync.Mutex
	seen            map[string][]time.Time
}

func newLimiter(perHour, perDay int) *limiter {
	return &limiter{perHour: perHour, perDay: perDay, seen: map[string][]time.Time{}}
}

func (l *limiter) allow(key string, now time.Time) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	day := since(l.seen[key], now.Add(-24*time.Hour))
	if len(day) >= l.perDay || len(since(day, now.Add(-time.Hour))) >= l.perHour {
		return false
	}
	l.seen[key] = append(day, now)
	return true
}

// since schneidet alles bis einschließlich t ab. Die Zeiten sind aufsteigend sortiert.
func since(all []time.Time, t time.Time) []time.Time {
	for len(all) > 0 && !all[0].After(t) {
		all = all[1:]
	}
	return all
}

func (l *limiter) cleanup(now time.Time) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for key, all := range l.seen {
		if len(since(all, now.Add(-24*time.Hour))) == 0 {
			delete(l.seen, key)
		}
	}
}
