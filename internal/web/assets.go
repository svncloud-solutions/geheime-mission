package web

import (
	"bytes"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"io/fs"
	"net/http"
	"path"
	"strings"
	"time"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

var contentTypes = map[string]string{
	".css":   "text/css; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".woff2": "font/woff2",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".txt":   "text/plain; charset=utf-8",
}

type assets struct {
	files   map[string][]byte
	version string
}

func loadAssets() (*assets, error) {
	a := &assets{files: map[string][]byte{}}
	h := sha256.New()
	err := fs.WalkDir(staticFS, "static", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := staticFS.ReadFile(p)
		if err != nil {
			return err
		}
		h.Write([]byte(p))
		h.Write(data)
		a.files[strings.TrimPrefix(p, "static/")] = data
		return nil
	})
	a.version = hex.EncodeToString(h.Sum(nil))[:12]
	return a, err
}

// url hängt die Version an, damit Browser die Datei dauerhaft behalten dürfen.
func (a *assets) url(name string) string { return "/static/" + name + "?v=" + a.version }

func (a *assets) serve(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("path")
	data, ok := a.files[name]
	if !ok {
		http.NotFound(w, r)
		return
	}
	cache := "public, max-age=3600"
	// Schriften ändern sich nie unter demselben Namen.
	if r.URL.Query().Get("v") == a.version || path.Ext(name) == ".woff2" {
		cache = "public, max-age=31536000, immutable"
	}
	w.Header().Set("Cache-Control", cache)
	w.Header().Set("Content-Type", contentTypes[path.Ext(name)])
	w.Header().Set("ETag", `"`+a.version+`"`)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(data))
}
