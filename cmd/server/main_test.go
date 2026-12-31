package main

import (
	"context"
	"log/slog"
	"strings"
	"testing"
	"time"
)

func env(kv ...string) func(string) string {
	m := map[string]string{}
	for i := 0; i < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	return func(k string) string { return m[k] }
}

func TestReadConfig(t *testing.T) {
	c, err := readConfig(env("PUBLIC_URL", "https://mission.example.org/"))
	if err != nil {
		t.Fatal(err)
	}
	if c.publicURL.String() != "https://mission.example.org" || c.listenAddr != ":8080" || c.dataDir != "/data" || c.trustProxy || c.listGames || c.logLevel != slog.LevelInfo {
		t.Errorf("%+v", c)
	}
	for _, bad := range [][]string{
		{}, {"PUBLIC_URL", "mission.example.org"}, {"PUBLIC_URL", "ftp://x"}, {"PUBLIC_URL", "https://x/pfad"}, {"PUBLIC_URL", "https://u:p@x"},
		{"PUBLIC_URL", "https://x", "TRUST_PROXY", "vielleicht"}, {"PUBLIC_URL", "https://x", "LIST_GAMES", "vielleicht"}, {"PUBLIC_URL", "https://x", "LOG_LEVEL", "laut"},
	} {
		if _, err := readConfig(env(bad...)); err == nil {
			t.Errorf("%v angenommen", bad)
		}
	}
}

func TestRunStopsCleanly(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		done <- run(ctx, env("PUBLIC_URL", "http://localhost", "LISTEN_ADDR", "127.0.0.1:0", "DATA_DIR", t.TempDir()))
	}()
	time.Sleep(100 * time.Millisecond)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Error(err)
		}
	case <-time.After(5 * time.Second):
		t.Error("beendet sich nicht")
	}
}

func TestRunRejectsBadMissions(t *testing.T) {
	err := run(t.Context(), env("PUBLIC_URL", "http://localhost", "DATA_DIR", t.TempDir(), "MISSIONS_FILE", "main.go"))
	if err == nil || !strings.Contains(err.Error(), "missions:") {
		t.Errorf("Fehler %v", err)
	}
}
