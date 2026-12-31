// Geheime Mission: ein Partyspiel für einen ganzen Abend.
package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"
	_ "time/tzdata" // das Laufzeit-Image hat keine Zeitzonen

	"github.com/svncloud-solutions/geheime-mission/internal/game"
	"github.com/svncloud-solutions/geheime-mission/internal/missions"
	"github.com/svncloud-solutions/geheime-mission/internal/store"
	"github.com/svncloud-solutions/geheime-mission/internal/web"
)

const (
	maxGames      = 1000
	sweepInterval = 10 * time.Minute
	shutdownGrace = 10 * time.Second
)

type config struct {
	publicURL    *url.URL
	listenAddr   string
	dataDir      string
	trustProxy   bool
	listGames    bool
	missionsFile string
	logLevel     slog.Level
}

func readConfig(env func(string) string) (config, error) {
	or := func(key, def string) string {
		if v := env(key); v != "" {
			return v
		}
		return def
	}
	c := config{listenAddr: or("LISTEN_ADDR", ":8080"), dataDir: or("DATA_DIR", "/data"), missionsFile: env("MISSIONS_FILE")}
	var errs []error

	raw := env("PUBLIC_URL")
	u, err := url.Parse(strings.TrimSuffix(raw, "/"))
	switch {
	case raw == "":
		errs = append(errs, errors.New("PUBLIC_URL fehlt, zum Beispiel https://mission.example.org"))
	case err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil:
		errs = append(errs, errors.New("PUBLIC_URL muss die Form https://host oder http://host:port haben, ohne Pfad"))
	default:
		c.publicURL = u
	}
	if c.trustProxy, err = strconv.ParseBool(or("TRUST_PROXY", "false")); err != nil {
		errs = append(errs, errors.New("TRUST_PROXY muss true oder false sein"))
	}
	if c.listGames, err = strconv.ParseBool(or("LIST_GAMES", "false")); err != nil {
		errs = append(errs, errors.New("LIST_GAMES muss true oder false sein"))
	}
	if err := c.logLevel.UnmarshalText([]byte(or("LOG_LEVEL", "info"))); err != nil {
		errs = append(errs, errors.New("LOG_LEVEL muss debug, info, warn oder error sein"))
	}
	return c, errors.Join(errs...)
}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGINT)
	defer stop()
	if err := run(ctx, os.Getenv); err != nil {
		slog.New(slog.NewJSONHandler(os.Stdout, nil)).Error("Abbruch", "error", err)
		stop()
		os.Exit(1)
	}
}

func run(ctx context.Context, env func(string) string) error {
	c, err := readConfig(env)
	if err != nil {
		return err
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: c.logLevel}))

	list, err := missions.Load(c.missionsFile)
	if err != nil {
		return err
	}
	if list.IsExample() {
		log.Warn("Es ist nur die kurze Beispielliste geladen, eigene Missionen kommen über MISSIONS_FILE")
	}
	if n := list.Capacity(missions.Options{}); n < game.MaxPlayers {
		log.Warn("Die Missionsliste reicht ohne Schalter nicht für jede Rundengröße", "players", n, "max", game.MaxPlayers)
	}
	berlin, err := time.LoadLocation("Europe/Berlin")
	if err != nil {
		return err
	}
	games, err := store.Open(c.dataDir, maxGames, time.Now, log)
	if err != nil {
		return err
	}
	srv, err := web.New(web.Config{
		PublicURL: c.publicURL, TrustProxy: c.trustProxy, ListGames: c.listGames, Missions: list, Store: games,
		Location: berlin, Now: time.Now, Log: log,
	})
	if err != nil {
		return err
	}

	h := &http.Server{
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      20 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    32 << 10,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelDebug),
	}
	ln, err := net.Listen("tcp", c.listenAddr)
	if err != nil {
		return fmt.Errorf("LISTEN_ADDR: %w", err)
	}
	log.Info("Server läuft", "addr", ln.Addr().String(), "missions", list.Len(), "games", games.Len())

	served := make(chan error, 1)
	go func() { served <- h.Serve(ln) }()

	sweep := time.NewTicker(sweepInterval)
	defer sweep.Stop()
	for {
		select {
		case <-sweep.C:
			srv.Cleanup()
			n, err := games.Sweep()
			if err != nil {
				log.Error("Aufräumen", "error", err)
			}
			if n > 0 {
				log.Info("Abgelaufene Spiele gelöscht", "deleted", n, "games", games.Len())
			}
		case err := <-served:
			return err
		case <-ctx.Done():
			// Jede Änderung ist bereits gesichert, es bleiben nur offene Anfragen.
			log.Info("Server wird beendet")
			srv.SetReady(false)
			grace, cancel := context.WithTimeout(context.Background(), shutdownGrace)
			defer cancel()
			return h.Shutdown(grace)
		}
	}
}
