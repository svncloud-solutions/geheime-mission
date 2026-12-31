package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"image"
	"image/draw"
	"io"
	"log/slog"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	go_qr "github.com/piglig/go-qr"

	"github.com/svncloud-solutions/geheime-mission/internal/missions"
	"github.com/svncloud-solutions/geheime-mission/internal/store"
)

var berlin = func() *time.Location {
	l, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		panic(err)
	}
	return l
}()

// env ist ein Server mit eigener Uhr, der sich mitten im Test neu starten lässt.
type env struct {
	t     *testing.T
	dir   string
	proxy bool
	list  bool
	ns    atomic.Int64
	log   bytes.Buffer
	logMu sync.Mutex
	srv   *Server
	http  *httptest.Server
}

func (e *env) Write(b []byte) (int, error) {
	e.logMu.Lock()
	defer e.logMu.Unlock()
	return e.log.Write(b)
}
func (e *env) now() time.Time          { return time.Unix(0, e.ns.Load()) }
func (e *env) advance(d time.Duration) { e.ns.Add(int64(d)) }

func newEnv(t *testing.T) *env {
	e := &env{t: t, dir: t.TempDir()}
	e.ns.Store(time.Date(2026, 12, 31, 20, 0, 0, 0, berlin).UnixNano())
	e.start()
	t.Cleanup(func() { e.http.Close() })
	return e
}

func (e *env) start() {
	e.t.Helper()
	l, err := missions.Load("../missions/testdata/zwoelf.json")
	if err != nil {
		e.t.Fatal(err)
	}
	log := slog.New(slog.NewJSONHandler(e, &slog.HandlerOptions{Level: slog.LevelDebug}))
	st, err := store.Open(e.dir, 1000, e.now, log)
	if err != nil {
		e.t.Fatal(err)
	}
	u, _ := url.Parse("https://mission.example.org")
	if e.srv, err = New(Config{PublicURL: u, TrustProxy: e.proxy, ListGames: e.list, Missions: l, Store: st, Location: berlin, Now: e.now, Log: log}); err != nil {
		e.t.Fatal(err)
	}
	h := e.srv.Handler()
	if e.http == nil {
		e.http = httptest.NewTLSServer(h)
	} else {
		e.http.Config.Handler = h
	}
}

// device ist ein Handy mit eigenem Cookie-Speicher.
type device struct {
	e      *env
	c      *http.Client
	id     string
	number string
}

func (e *env) device(id string) *device {
	jar, _ := cookiejar.New(nil)
	c := &http.Client{Transport: e.http.Client().Transport, Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &device{e: e, c: c, id: id}
}

func (e *env) create(names ...string) string {
	e.t.Helper()
	res := e.post(url.Values{"name": names, "reveal": {"2027-01-01T00:00"}, "thema": {"silvester"}}, nil)
	if res.StatusCode != http.StatusSeeOther {
		e.t.Fatalf("Erstellen: %d", res.StatusCode)
	}
	return strings.TrimSuffix(strings.TrimPrefix(res.Header.Get("Location"), "/g/"), "#neu")
}

func (e *env) post(form url.Values, h http.Header) *http.Response {
	e.t.Helper()
	r, _ := http.NewRequest("POST", e.http.URL+"/games", strings.NewReader(form.Encode()))
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for k, v := range h {
		r.Header[k] = v
	}
	res, err := e.device("").c.Do(r)
	if err != nil {
		e.t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	_ = res.Body.Close()
	res.Body = io.NopCloser(bytes.NewReader(b))
	return res
}

func (d *device) do(method, path string, body any) (int, string, http.Header) {
	d.e.t.Helper()
	var rd io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		rd = bytes.NewReader(b)
	}
	r, _ := http.NewRequest(method, d.e.http.URL+path, rd)
	res, err := d.c.Do(r)
	if err != nil {
		d.e.t.Error(err)
		return 0, "", nil
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res.StatusCode, string(b), res.Header
}

type m = map[string]any

func (d *device) api(path string, body any) (int, m) {
	d.e.t.Helper()
	method := "GET"
	if body != nil {
		method = "POST"
	}
	code, raw, _ := d.do(method, "/api/g/"+d.id+path, body)
	out := m{}
	if err := json.Unmarshal([]byte(raw), &out); err != nil {
		d.e.t.Errorf("%s: kein JSON: %q", path, raw)
	}
	return code, out
}

func (d *device) must(path string, body any) m {
	d.e.t.Helper()
	code, out := d.api(path, body)
	if code != http.StatusOK {
		d.e.t.Fatalf("%s %v: %d %v", path, body, code, out)
	}
	return out
}

func (d *device) want(code int, rule, path string, body any) m {
	d.e.t.Helper()
	got, out := d.api(path, body)
	if got != code || out["error"] != rule {
		d.e.t.Errorf("%s %v: %d %v, erwartet %d %s", path, body, got, out, code, rule)
	}
	return out
}

func (d *device) claim(i int) *device {
	d.e.t.Helper()
	d.number = d.must("/claim", m{"player": i})["number"].(string)
	return d
}

var four = []string{"Anna", "Ben", "Cem", "Dana"}

func (e *env) started() (string, []*device) {
	e.t.Helper()
	id := e.create(four...)
	var ds []*device
	for i := range four {
		ds = append(ds, e.device(id).claim(i))
	}
	ds[0].must("/start", m{})
	return id, ds
}

// Abnahme 1, 4 und 5: eine ganze Runde über die Schnittstelle.
func TestFullRound(t *testing.T) {
	e := newEnv(t)
	id, ds := e.started()
	stranger := e.device(id)

	secret := map[int][]string{}
	for i, d := range ds {
		me := d.must("/me", nil)
		if me["number"] != d.number || me["name"] != four[i] {
			t.Fatalf("eigene Karte: %v", me)
		}
		for _, x := range me["missions"].([]any) {
			secret[i] = append(secret[i], x.(m)["title"].(string))
		}
		if len(secret[i]) != 2 {
			t.Fatalf("%d Missionen", len(secret[i]))
		}
	}

	leak := func(when string, allowed ...int) {
		t.Helper()
		for v, d := range append(ds, stranger) {
			for _, path := range []string{"/api/g/" + id, "/g/" + id, "/api/g/" + id + "/me"} {
				if v < len(ds) && strings.HasSuffix(path, "/me") {
					continue // die eigene Karte ist oben geprüft
				}
				_, raw, _ := d.do("GET", path, nil)
				for i, titles := range secret {
					ok := v < len(ds) && len(allowed) > 0 && allowed[0] >= i
					for _, title := range titles {
						if strings.Contains(raw, title) && !ok {
							t.Errorf("%s: %s verrät Betrachter %d die Mission von %s", when, path, v, four[i])
						}
					}
				}
				if x := html.UnescapeString(raw); strings.Contains(x, `"number":`) || strings.Contains(x, `"tokens"`) {
					t.Errorf("%s: %s enthält Sicherheitszahlen oder Sitzungen", when, path)
				}
			}
		}
	}
	leak("im Spiel")
	stranger.want(401, "not_logged_in", "/me", nil)

	e.advance(4*time.Hour - time.Second)
	ds[0].want(403, "too_early", "/reveal", m{"player": 0})
	ds[0].want(403, "too_early", "/busted", m{"player": 0, "mission": 0, "busted": true})
	ds[0].want(403, "too_early", "/award", m{"player": 0, "award": 0})
	leak("eine Sekunde vorher")

	e.advance(time.Second)
	leak("Auflösung offen, nichts aufgedeckt")
	stranger.want(401, "not_logged_in", "/reveal", m{"player": 0})
	ds[1].want(400, "no_player", "/reveal", m{})
	ds[1].must("/reveal", m{"player": 0})
	leak("Anna aufgedeckt", 0)
	ds[2].must("/busted", m{"player": 0, "mission": 1, "busted": true})
	ds[2].want(409, "award_too_soon", "/award", m{"player": 0, "award": 0})
	for i := 1; i < 4; i++ {
		ds[i].must("/reveal", m{"player": i})
	}
	ds[3].must("/award", m{"player": 2, "award": 0})
	ds[3].must("/award", m{"player": 1, "award": 1})
	ds[3].must("/award", m{"player": nil, "award": 1})

	var states []string
	for _, d := range ds {
		s := d.must("", nil)
		delete(s, "me")
		b, _ := json.Marshal(s)
		states = append(states, string(b))
		if fmt.Sprint(s["winners"]) != "[2 -1 -1]" || s["open"] != true {
			t.Errorf("Preise: %v", s["winners"])
		}
		p := s["players"].([]any)[0].(m)["missions"].([]any)
		if p[0].(m)["busted"] != false || p[1].(m)["busted"] != true {
			t.Errorf("aufgeflogen: %v", p)
		}
	}
	for _, s := range states[1:] {
		if s != states[0] {
			t.Error("Handys zeigen verschiedene Stände")
		}
	}
}

// Abnahme 2
func TestParallelClaim(t *testing.T) {
	e := newEnv(t)
	id := e.create(four...)
	var won, lost atomic.Int32
	var wg sync.WaitGroup
	for range 20 {
		wg.Go(func() {
			switch code, out := e.device(id).api("/claim", m{"player": 1}); {
			case code == 200:
				won.Add(1)
			case code == 409 && out["message"] == "Der Name ist schon vergeben.":
				lost.Add(1)
			}
		})
	}
	wg.Wait()
	if won.Load() != 1 || lost.Load() != 19 {
		t.Errorf("%d Gewinner, %d Verlierer", won.Load(), lost.Load())
	}
}

// Abnahme 3
func TestParallelStart(t *testing.T) {
	e := newEnv(t)
	id := e.create(four...)
	a, b := e.device(id).claim(0), e.device(id).claim(1)
	var draws sync.Map
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Go(func() {
			d := []*device{a, b}[i%2]
			if code, out := d.api("/start", m{}); code != 200 {
				t.Errorf("Start: %d %v", code, out)
			}
			_, me := a.api("/me", nil)
			draws.Store(fmt.Sprint(me["missions"]), true)
		})
	}
	wg.Wait()
	n := 0
	draws.Range(func(any, any) bool { n++; return true })
	if n != 1 {
		t.Errorf("%d Auslosungen", n)
	}
	// Nachzügler wählen nach dem Start und haben sofort Missionen.
	c := e.device(id).claim(2)
	if len(c.must("/me", nil)["missions"].([]any)) != 2 {
		t.Error("Nachzügler ohne Missionen")
	}
}

// Abnahme 6
func TestLoginLock(t *testing.T) {
	e := newEnv(t)
	id, ds := e.started()
	anna, other := ds[0], e.device(id)
	bad := m{"player": 0, "number": "xx"}
	other.want(403, "wrong_number", "/login", bad)
	other.want(403, "wrong_number", "/login", bad)
	for _, min := range []int{5, 10, 20, 40, 60, 60} {
		if out := other.want(429, "locked", "/login", bad); !strings.Contains(out["message"].(string), fmt.Sprintf("in %d Minuten", min)) {
			t.Errorf("erwartet %d Minuten: %v", min, out["message"])
		}
		other.want(429, "locked", "/login", m{"player": 0, "number": anna.number})
		anna.must("/me", nil)
		e.advance(time.Duration(min) * time.Minute / 20) // kurze Runde: Rest der Sperre bleibt
		_, _, h := other.do("POST", "/api/g/"+id+"/login", bad)
		if h.Get("Retry-After") == "" {
			t.Error("Retry-After fehlt")
		}
		e.advance(time.Duration(min) * time.Minute * 19 / 20)
	}
	if n := anna.must("", nil)["alerts"]; n != float64(8) {
		t.Errorf("Hinweis auf %v Fehlversuche", n)
	}
	if n := ds[1].must("", nil)["alerts"]; n != float64(0) {
		t.Errorf("Ben sieht %v Fehlversuche", n)
	}
	other.must("/login", m{"player": 0, "number": anna.number})
	if other.must("/me", nil)["name"] != "Anna" {
		t.Error("zweites Gerät ist nicht Anna")
	}
	anna.must("/me", nil)
	other.want(409, "other_player", "/claim", m{"player": 1})
}

// Abnahme 7
func TestGetChangesNothing(t *testing.T) {
	e := newEnv(t)
	id := e.create(four...)
	read := func() string {
		b, err := os.ReadFile(e.dir + "/" + id + ".json")
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	before := read()
	d := e.device(id)
	for _, p := range []string{"", "/me", "/claim", "/start", "/release"} {
		d.do("GET", "/api/g/"+id+p, nil)
	}
	_, page, h := d.do("GET", "/g/"+id, nil)
	d.do("HEAD", "/g/"+id, nil)
	if read() != before {
		t.Error("GET hat den Zustand verändert")
	}
	if h.Get("Set-Cookie") != "" {
		t.Error("GET setzt ein Cookie")
	}
	head := page[:strings.Index(page, "</head>")]
	if !strings.Contains(head, `content="Du bist zu Geheime Mission eingeladen"`) || !strings.Contains(head, `og:image" content="https://mission.example.org/static/og.png`) {
		t.Error("Angaben für die Linkvorschau fehlen")
	}
	for _, n := range four {
		if strings.Contains(head, n) {
			t.Errorf("%s steht in der Linkvorschau", n)
		}
	}
}

// Abnahme 8
func TestRestart(t *testing.T) {
	e := newEnv(t)
	_, ds := e.started()
	before := fmt.Sprint(ds[2].must("/me", nil), ds[2].must("", nil))
	e.start()
	if after := fmt.Sprint(ds[2].must("/me", nil), ds[2].must("", nil)); after != before {
		t.Errorf("nach dem Neustart anders:\n%s\n%s", before, after)
	}
}

// Abnahme 9
func TestExpiredLooksUnknown(t *testing.T) {
	e := newEnv(t)
	id, ds := e.started()
	e.advance(7 * 24 * time.Hour)
	d := ds[0]
	codeA, pageA, _ := d.do("GET", "/g/"+id, nil)
	codeB, pageB, _ := d.do("GET", "/g/unbekannt", nil)
	if codeA != 404 || codeB != 404 || pageA != pageB {
		t.Error("abgelaufen und unbekannt unterscheiden sich")
	}
	d.want(404, "not_found", "", nil)
	d.want(404, "not_found", "/start", m{})
	if n, err := e.srv.Store.Sweep(); n != 1 || err != nil {
		t.Errorf("Sweep: %d %v", n, err)
	}
	if f, _ := os.ReadDir(e.dir); len(f) != 0 {
		t.Errorf("%d Dateien übrig", len(f))
	}
}

// Abnahme 10
func TestNamesAreEscaped(t *testing.T) {
	e := newEnv(t)
	names := []string{`<img src=x onerror=a>`, `"><script>x</script>`, "👩‍🚀 Zoë"}
	id := e.create(names...)
	_, page, _ := e.device(id).do("GET", "/g/"+id, nil)
	if strings.Contains(page, "<img") || strings.Contains(page, "<script>x") {
		t.Error("Name wird als HTML ausgegeben")
	}
	if !strings.Contains(page, `\u003cimg src=x onerror=a\u003e`) || !strings.Contains(page, "👩‍🚀 Zoë") {
		t.Error("Name fehlt")
	}
	s := e.device(id).must("", nil)
	for i, n := range names {
		if got := s["players"].([]any)[i].(m)["name"]; got != n {
			t.Errorf("%q statt %q", got, n)
		}
	}
}

func TestReleaseAndClaimRetry(t *testing.T) {
	e := newEnv(t)
	id := e.create(four...)
	d := e.device(id)
	in := m{"player": 0, "key": "0123456789abcdef"}
	n := d.must("/claim", in)["number"]
	// Antwort verloren: neues Gerät ohne Cookie, aber mit demselben Schlüssel.
	again := e.device(id)
	if again.must("/claim", in)["number"] != n {
		t.Error("Wiederholung liefert eine andere Zahl")
	}
	again.want(400, "no_player", "/claim", m{"key": "x"})
	d.must("/release", m{})
	d.want(401, "not_logged_in", "/me", nil)
	again.want(401, "not_logged_in", "/me", nil)
	e.device(id).claim(0)
}

func TestStartNeedsTwo(t *testing.T) {
	e := newEnv(t)
	id := e.create(four...)
	e.device(id).want(401, "not_logged_in", "/start", m{})
	a := e.device(id).claim(0)
	a.want(409, "too_few", "/start", m{})
	b := e.device(id).claim(1)
	e.advance(5 * time.Hour)
	if a.must("", nil)["tooLate"] != true {
		t.Error("Lobby meldet die verpasste Uhrzeit nicht")
	}
	a.want(409, "too_late", "/start", m{})
	// Beim Start lässt sich eine neue Uhrzeit wählen, gedruckte Karten bleiben brauchbar.
	if at := a.must("", nil)["startAt"]; at != "2027-01-02T00:00" {
		t.Errorf("Vorschlag %v", at)
	}
	a.want(409, "reveal_time", "/start", m{"revealAt": "2027-01-01T00:59"})
	a.want(409, "reveal_time", "/start", m{"revealAt": "gleich"})
	if s := a.must("/start", m{"revealAt": "2027-01-01T03:30"}); s["phase"] != "running" || s["when"] != "03:30 Uhr" || s["day"] != "Freitag, 1. Januar" {
		t.Errorf("Start: %v", s)
	}
	b.must("/me", nil)
}

func TestJoin(t *testing.T) {
	e := newEnv(t)
	res := e.post(url.Values{"reveal": {"2027-01-01T00:00"}}, nil)
	id := strings.TrimSuffix(strings.TrimPrefix(res.Header.Get("Location"), "/g/"), "#neu")
	join := func(name string) *device {
		d := e.device(id)
		d.number = d.must("/join", m{"name": name})["number"].(string)
		return d
	}
	anna := join("Anna")
	if anna.must("/me", nil)["name"] != "Anna" {
		t.Error("nicht angemeldet")
	}
	e.device(id).want(409, "name_twice", "/join", m{"name": "ANNA"})
	e.device(id).want(409, "name_length", "/join", m{})
	anna.want(409, "other_player", "/join", m{"name": "Ben"})
	// Nur das Cookie kam an, die Antwort nicht: Die Wiederholung liefert dieselbe Zahl.
	half := e.device(id)
	first := half.must("/join", m{"name": "Halb", "key": "0123456789abcdef"})["number"]
	if again := half.must("/join", m{"name": "Halb", "key": "0123456789abcdef"})["number"]; again != first {
		t.Errorf("%v statt %v", again, first)
	}
	half.must("/release", m{})
	ben := join("Ben")
	anna.must("/release", m{})
	if p := ben.must("", nil)["players"].([]any); len(p) != 1 || p[0].(m)["name"] != "Ben" {
		t.Errorf("nach dem Freigeben: %v", p)
	}
	for i := range 11 {
		join(fmt.Sprintf("P%d", i))
	}
	if ben.must("", nil)["canJoin"] != false {
		t.Error("volle Runde nimmt noch jemanden auf")
	}
	e.device(id).want(409, "full", "/join", m{"name": "Zuviel"})
	ben.must("/start", m{})
	e.device(id).want(409, "started", "/join", m{"name": "Zuspät"})
}

func TestOpenGames(t *testing.T) {
	e := newEnv(t)
	first := e.create("Anna", "<b>Ben")
	home := func() string {
		_, page, _ := e.device("").do("GET", "/", nil)
		return page
	}
	if p := home(); strings.Contains(p, first) || strings.Contains(p, "Anna") || strings.Contains(p, "Offene Spiele") {
		t.Error("ohne Schalter steht das Spiel auf der Startseite")
	}
	e.list = true
	e.start()
	e.advance(time.Minute)
	second, ds := e.started()
	p := home()
	for _, want := range []string{`href="/g/` + first + `"`, `href="/g/` + second + `"`, "Spiel vom 31. Dezember", "Anna, &lt;b&gt;Ben", "Noch nicht gestartet", "Läuft. Auflösung: Freitag, 1. Januar, 0 Uhr"} {
		if !strings.Contains(p, want) {
			t.Errorf("%q fehlt auf der Startseite", want)
		}
	}
	if strings.Index(p, second) > strings.Index(p, first) {
		t.Error("das neueste Spiel steht nicht oben")
	}
	for _, x := range ds[0].must("/me", nil)["missions"].([]any) {
		if title := x.(m)["title"].(string); strings.Contains(p, title) {
			t.Errorf("Mission %q steht auf der Startseite", title)
		}
	}
	e.advance(5 * time.Hour)
	if !strings.Contains(home(), "Zeit für die Auflösung") {
		t.Error("Runde in der Auflösung fehlt")
	}
	e.advance(24 * time.Hour)
	if p := home(); strings.Contains(p, second) || !strings.Contains(p, first) {
		t.Error("nach einem Tag bleibt nur die nicht gestartete Runde stehen")
	}
	e.advance(7 * 24 * time.Hour)
	if strings.Contains(home(), "Offene Spiele") {
		t.Error("abgelaufene Runde steht noch da")
	}
}

func TestTitle(t *testing.T) {
	e := newEnv(t)
	e.list = true
	e.start()
	form := url.Values{"reveal": {"2027-01-01T00:00"}, "thema": {"ostern"}, "titel": {" Silvester <2027> "}}
	res := e.post(form, nil)
	if res.StatusCode != http.StatusSeeOther {
		t.Fatalf("Erstellen: %d", res.StatusCode)
	}
	path := strings.TrimSuffix(res.Header.Get("Location"), "#neu")
	e.start() // der Titel übersteht einen Neustart
	for _, p := range []string{"/", path, path + "/karte"} {
		if _, page, _ := e.device("").do("GET", p, nil); !strings.Contains(page, "Silvester &lt;2027&gt;") || strings.Contains(page, "<2027>") {
			t.Errorf("Titel fehlt oder ist nicht maskiert: %s", p)
		}
	}
	form.Set("titel", strings.Repeat("x", 41))
	res = e.post(form, nil)
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != http.StatusUnprocessableEntity || !strings.Contains(string(b), "Der Titel darf höchstens 40 Zeichen") {
		t.Errorf("zu langer Titel: %d", res.StatusCode)
	}
	e.logMu.Lock()
	defer e.logMu.Unlock()
	if strings.Contains(e.log.String(), "2027>") {
		t.Error("Titel steht im Log")
	}
}

func TestOpenGamesLimit(t *testing.T) {
	e := newEnv(t)
	e.list = true
	e.start()
	var ids []string
	for range maxListed + 1 {
		e.advance(time.Hour / 8)
		if len(ids)%10 == 9 {
			e.advance(time.Hour)
		}
		res := e.post(url.Values{"reveal": {e.now().In(berlin).Add(48 * time.Hour).Format(inputTime)}, "thema": {"party"}}, nil)
		if res.StatusCode != http.StatusSeeOther {
			t.Fatalf("Erstellen: %d", res.StatusCode)
		}
		ids = append(ids, strings.TrimSuffix(strings.TrimPrefix(res.Header.Get("Location"), "/g/"), "#neu"))
	}
	_, p, _ := e.device("").do("GET", "/", nil)
	if n := strings.Count(p, `class="game"`); n != maxListed || strings.Contains(p, ids[0]) || !strings.Contains(p, "Das sind die 20 neuesten.") || !strings.Contains(p, "Noch niemand dabei") {
		t.Errorf("%d Spiele auf der Startseite", n)
	}
}

func TestCard(t *testing.T) {
	e := newEnv(t)
	id := e.create(four...)
	code, page, h := e.device(id).do("GET", "/g/"+id+"/karte", nil)
	if code != 200 || h.Get("Cache-Control") != "no-store" {
		t.Fatalf("%d %v", code, h)
	}
	for _, want := range []string{"https://mission.example.org/g/" + id, "Freitag, 1. Januar, 0 Uhr", `data-theme="silvester"`, "Der Link gilt bis Donnerstag, 7. Januar"} {
		if !strings.Contains(page, want) {
			t.Errorf("%q fehlt auf der Spielkarte", want)
		}
	}
	for _, n := range append(four, "data-state") {
		if strings.Contains(page, n) {
			t.Errorf("%q steht auf der Spielkarte", n)
		}
	}
	if code, _, _ := e.device(id).do("GET", "/g/unbekannt/karte", nil); code != 404 {
		t.Errorf("unbekanntes Spiel: %d", code)
	}
}

func TestThemes(t *testing.T) {
	e := newEnv(t)
	if len(themes) != len(missions.Themes) {
		t.Error("Themen in web und missions unterscheiden sich")
	}
	for i, th := range themes {
		if th.Key != missions.Themes[i] {
			t.Errorf("%s statt %s", th.Key, missions.Themes[i])
		}
		e.advance(time.Hour) // Ratenlimit
		res := e.post(url.Values{"thema": {th.Key}, "reveal": {e.now().In(berlin).Add(time.Hour).Format(inputTime)}}, nil)
		loc := res.Header.Get("Location")
		_, page, _ := e.device("").do("GET", strings.TrimSuffix(loc, "#neu"), nil)
		if !strings.Contains(page, `data-theme="`+th.Key+`"`) || !strings.Contains(page, `data-scene="`+th.Key+`"`) || !strings.Contains(page, `content="`+th.Color+`"`) {
			t.Errorf("%s: Gestaltung fehlt", th.Key)
		}
	}
	for day, want := range map[string]string{"12-31": "silvester", "12-24": "weihnachten", "07-01": "party"} {
		if at, _ := time.Parse("01-02", day); themeFor(at) != want {
			t.Errorf("%s: %s", day, themeFor(at))
		}
	}
}

func TestETag(t *testing.T) {
	e := newEnv(t)
	id := e.create(four...)
	d := e.device(id)
	_, _, h := d.do("GET", "/api/g/"+id, nil)
	get := func() int {
		r, _ := http.NewRequest("GET", e.http.URL+"/api/g/"+id, nil)
		r.Header.Set("If-None-Match", h.Get("ETag"))
		res, err := d.c.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		_ = res.Body.Close()
		return res.StatusCode
	}
	if get() != 304 {
		t.Error("unveränderter Stand wird erneut gesendet")
	}
	e.device(id).claim(0)
	if get() != 200 {
		t.Error("neuer Stand wird nicht gesendet")
	}
}

func TestCreateValidation(t *testing.T) {
	e := newEnv(t)
	ok := url.Values{"name": {"A", "", "B"}, "reveal": {"2027-01-01T00:00"}}
	with := func(k string, v ...string) url.Values {
		c := url.Values{}
		for x, y := range ok {
			c[x] = y
		}
		c[k] = v
		return c
	}
	for name, c := range map[string]struct {
		form url.Values
		code int
		text string
	}{
		"zu zweit":     {ok, 303, ""},
		"ohne Namen":   {with("name"), 303, ""},
		"doppelt":      {with("name", "Anna", "anna"), 422, "nur einmal"},
		"ohne Zeit":    {with("reveal", ""), 422, "Tag und Uhrzeit"},
		"zu spät":      {with("reveal", "2027-01-07T20:01"), 422, "höchstens 7 Tage"},
		"13 Personen":  {with("name", strings.Split("ABCDEFGHIJKLM", "")...), 422, "höchstens 12 Personen"},
		"zu groß":      {with("name", strings.Repeat("x", 20000)), 400, "nicht vollständig"},
		"12 Personen":  {with("name", strings.Split("ABCDEFGHIJKL", "")...), 303, ""},
		"7 Tage genau": {with("reveal", "2027-01-07T20:00"), 303, ""},
		"nur Leerraum": {with("name", " ", " "), 303, ""},
	} {
		res := e.post(c.form, nil)
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != c.code || !strings.Contains(string(b), c.text) {
			t.Errorf("%s: %d, Text %q fehlt oder Code falsch", name, res.StatusCode, c.text)
		}
	}
}

func TestShortListLimitsRound(t *testing.T) {
	e := newEnv(t)
	l, err := missions.Load("")
	if err != nil {
		t.Fatal(err)
	}
	e.srv.Missions = l
	res := e.post(url.Values{"name": strings.Split("ABCDEF", ""), "reveal": {"2027-01-01T00:00"}}, nil)
	b, _ := io.ReadAll(res.Body)
	if res.StatusCode != 422 || !strings.Contains(string(b), "nur für 5 Personen") {
		t.Errorf("%d", res.StatusCode)
	}
}

func TestDefaultsOnForm(t *testing.T) {
	e := newEnv(t)
	_, page, _ := e.device("").do("GET", "/", nil)
	if !strings.Contains(page, `value="2027-01-01T00:00"`) || !strings.Contains(page, `value="silvester" data-color="#101a4e" checked`) {
		t.Error("Vorgaben am 31.12. fehlen")
	}
}

func TestRateLimit(t *testing.T) {
	form := url.Values{"name": {"A", "B"}, "reveal": {"2027-01-01T00:00"}}
	for _, proxy := range []bool{false, true} {
		e := newEnv(t)
		e.proxy = proxy
		e.start()
		// Den ersten Eintrag fälscht der Client bei jeder Anfrage anders.
		for i := range 10 {
			if res := e.post(form, http.Header{"X-Forwarded-For": {fmt.Sprintf("10.0.0.%d, 203.0.113.7", i)}}); res.StatusCode != 303 {
				t.Fatalf("Spiel %d: %d", i+1, res.StatusCode)
			}
		}
		if res := e.post(form, http.Header{"X-Forwarded-For": {"10.9.9.9, 203.0.113.7"}}); res.StatusCode != 429 {
			t.Errorf("elftes Spiel (Proxy %v): %d", proxy, res.StatusCode)
		}
		want := 429
		if proxy {
			want = 303
		}
		if res := e.post(form, http.Header{"X-Forwarded-For": {"203.0.113.8"}}); res.StatusCode != want {
			t.Errorf("andere Adresse (Proxy %v): %d", proxy, res.StatusCode)
		}
		// Nach einer Stunde geht es weiter, aber höchstens 30 Spiele am Tag.
		created := 10
		for range 3 {
			e.advance(time.Hour)
			for range 10 {
				if e.post(form, http.Header{"X-Forwarded-For": {"203.0.113.7"}}).StatusCode == 303 {
					created++
				}
			}
		}
		if created != 30 {
			t.Errorf("%d Spiele an einem Tag", created)
		}
		e.advance(24 * time.Hour)
		e.srv.Cleanup()
		if len(e.srv.limiter.seen) != 0 {
			t.Error("Ratenlimit wird nicht aufgeräumt")
		}
	}
}

func TestClientKey(t *testing.T) {
	for in, want := range map[string]string{
		"192.0.2.1:80": "192.0.2.1", "[2001:db8:1:2:3::4]:80": "2001:db8:1:2::/64", "[::ffff:192.0.2.1]:80": "192.0.2.1", "@": "unbekannt",
	} {
		if got := clientKey(&http.Request{RemoteAddr: in}, false); got != want {
			t.Errorf("%s: %s", in, got)
		}
	}
}

func TestCrossOriginIsRejected(t *testing.T) {
	e := newEnv(t)
	form := url.Values{"name": {"A", "B"}, "reveal": {"2027-01-01T00:00"}}
	if res := e.post(form, http.Header{"Sec-Fetch-Site": {"cross-site"}}); res.StatusCode != 403 {
		t.Errorf("fremde Seite: %d", res.StatusCode)
	}
	if res := e.post(form, http.Header{"Sec-Fetch-Site": {"same-origin"}, "Origin": {"null"}}); res.StatusCode != 303 {
		t.Errorf("eigene Seite: %d", res.StatusCode)
	}
}

func TestHeadersAndCookie(t *testing.T) {
	e := newEnv(t)
	id := e.create(four...)
	d := e.device(id)
	for _, p := range []string{"/", "/g/" + id, "/g/" + id + "/karte", "/g/x", "/api/g/" + id, "/static/app.css"} {
		_, body, h := d.do("GET", p, nil)
		if c := h.Get("Content-Security-Policy"); strings.Contains(c, "unsafe") || !strings.Contains(c, "frame-ancestors 'none'") {
			t.Errorf("%s: CSP %q", p, c)
		}
		if h.Get("Referrer-Policy") != "no-referrer" || h.Get("X-Content-Type-Options") != "nosniff" || h.Get("X-Robots-Tag") != "noindex" {
			t.Errorf("%s: Header fehlen: %v", p, h)
		}
		if !strings.HasPrefix(p, "/static/") && h.Get("Cache-Control") != "no-store" {
			t.Errorf("%s: Cache-Control %q", p, h.Get("Cache-Control"))
		}
		if strings.HasPrefix(h.Get("Content-Type"), "text/html") && regexp.MustCompile(`\sstyle=|\son\w+=|<style|<script>`).MatchString(body) {
			t.Errorf("%s: Inline-Stil oder -Script", p)
		}
	}
	_, _, h := d.do("POST", "/api/g/"+id+"/claim", m{"player": 0})
	c := h.Get("Set-Cookie")
	for _, want := range []string{"HttpOnly", "Secure", "SameSite=Lax", "Max-Age=1296000"} {
		if !strings.Contains(c, want) {
			t.Errorf("Cookie ohne %s: %s", want, c)
		}
	}
	if len(regexp.MustCompile(`=([\w-]+)`).FindStringSubmatch(c)[1]) != 43 {
		t.Error("Token hat keine 256 Bit")
	}
}

func TestLogsAreClean(t *testing.T) {
	e := newEnv(t)
	id, ds := e.started()
	e.device(id).api("/login", m{"player": 0, "number": "xx"})
	ds[0].do("GET", "/g/"+id, nil)
	e.start()
	u, _ := url.Parse(e.http.URL)
	forbidden := append([]string{id, `"number"`}, four...)
	for _, c := range ds[0].c.Jar.Cookies(u) {
		forbidden = append(forbidden, c.Value)
	}
	e.logMu.Lock()
	defer e.logMu.Unlock()
	if !strings.Contains(e.log.String(), "POST /api/g/{id}/claim") {
		t.Fatalf("Routenmuster fehlt im Log:\n%s", e.log.String())
	}
	for _, x := range forbidden {
		if strings.Contains(e.log.String(), x) {
			t.Errorf("%q steht im Log", x)
		}
	}
}

func TestHealthAndStatic(t *testing.T) {
	e := newEnv(t)
	d := e.device("")
	check := func(path string, want int) http.Header {
		t.Helper()
		code, _, h := d.do("GET", path, nil)
		if code != want {
			t.Errorf("%s: %d", path, code)
		}
		return h
	}
	check("/healthz", 200)
	check("/readyz", 200)
	check("/static/", 404)
	check("/static/fonts", 404)
	check("/static/fonts/OFL-Figtree.txt", 200)
	check("/gibt/es/nicht", 404)
	if h := check(e.srv.static.url("app.js"), 200); !strings.Contains(h.Get("Cache-Control"), "immutable") || !strings.HasPrefix(h.Get("Content-Type"), "text/javascript") {
		t.Errorf("app.js: %v", h)
	}
	e.srv.SetReady(false)
	check("/healthz", 200)
	check("/readyz", 503)
}

func TestFirstLoadIsSmall(t *testing.T) {
	e := newEnv(t)
	id := e.create(strings.Split("ABCDEFGHIJKL", "")...)
	total := 0
	for _, p := range []string{"/g/" + id, "/static/app.css", "/static/card.css", "/static/app.js", "/static/icon.svg",
		"/static/fonts/lilita-one-latin-400-normal.woff2", "/static/fonts/figtree-latin-wght-normal.woff2",
		"/static/fonts/lilita-one-latin-ext-400-normal.woff2", "/static/fonts/figtree-latin-ext-wght-normal.woff2"} {
		_, body, _ := e.device(id).do("GET", p, nil)
		total += len(body)
	}
	t.Logf("erster Aufruf unkomprimiert: %d KB", total/1000)
	if total > 200_000 {
		t.Errorf("%d Bytes", total)
	}
}

func TestLabels(t *testing.T) {
	at := time.Date(2027, 1, 1, 0, 0, 0, 0, berlin)
	if clockLabel(at) != "0 Uhr" || clockLabel(at.Add(-90*time.Minute)) != "22:30 Uhr" || dayLabel(at) != "Freitag, 1. Januar" {
		t.Error(clockLabel(at), clockLabel(at.Add(-90*time.Minute)), dayLabel(at))
	}
}

// Der gezeichnete Pfad muss sich wieder zum Einladungslink lesen lassen.
func TestQRCodeIsReadable(t *testing.T) {
	const link, px = "https://mission.example.org/g/abcdefghijklmnopqrstuvwx", 6
	path, size, err := qrPath(link)
	if err != nil {
		t.Fatal(err)
	}
	img := image.NewGray(image.Rect(0, 0, size*px, size*px))
	draw.Draw(img, img.Bounds(), image.White, image.Point{}, draw.Src)
	for _, part := range strings.Split(strings.TrimSuffix(path, "z"), "z") {
		var x, y, w, back int
		if _, err := fmt.Sscanf(part, "M%d %dh%dv1H%d", &x, &y, &w, &back); err != nil {
			t.Fatal(part, err)
		}
		draw.Draw(img, image.Rect(x*px, y*px, (x+w)*px, (y+1)*px), image.Black, image.Point{}, draw.Src)
	}
	if got, err := go_qr.Decode(img); err != nil || got != link {
		t.Errorf("%q %v", got, err)
	}
}
