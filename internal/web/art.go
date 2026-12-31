package web

import (
	_ "embed"
	"fmt"
	"html/template"
	"maps"
	"slices"
	"strconv"
	"strings"
)

//go:embed art/sprites.txt
var spriteText string

//go:embed art/scenes.txt
var sceneText string

const sceneWidth, sceneHeight = 160, 64

// Farben der Figuren. A, a, H und h kommen als CSS-Klasse aus dem Thema.
var inks = map[byte]string{
	'K': "#17121f", 'W': "#fff8e7", 'N': "#4a4060", 'n': "#8f86a8",
	'R': "#e8403a", 'r': "#a82030", 'O': "#ffe9a0", 'Y': "#ffc83d", 'y': "#c77a0a",
	'G': "#4cc04a", 'g': "#1f7f3a", 'C': "#7be0f5", 'c': "#2a9cc4", 'b': "#2a3f8f",
	'P': "#ff9ab8", 'p': "#c9527f", 'V': "#8a5cf0",
	'T': "#b87a3d", 't': "#7a4a22", 'S': "#f3c69a",
	'A': "", 'a': "", 'H': "", 'h': "",
}

type sprite struct {
	rows    []string
	outline bool
}

type canvas struct {
	w, h int
	px   []byte
}

func newCanvas(w, h int) *canvas { return &canvas{w, h, make([]byte, w*h)} }

func (c *canvas) set(x, y int, ink byte) {
	if x >= 0 && x < c.w && y >= 0 && y < c.h {
		c.px[y*c.w+x] = ink
	}
}

func (s sprite) at(x, y int) bool {
	return y >= 0 && y < len(s.rows) && x >= 0 && x < len(s.rows[y]) && s.rows[y][x] != '.'
}

func (c *canvas) draw(s sprite, x0, y0 int) {
	for y := -1; y <= len(s.rows); y++ {
		for x := -1; x <= len(s.rows[0]); x++ {
			switch {
			case s.at(x, y):
				c.set(x0+x, y0+y, s.rows[y][x])
			case s.outline && (s.at(x-1, y) || s.at(x+1, y) || s.at(x, y-1) || s.at(x, y+1)):
				c.set(x0+x, y0+y, 'K')
			}
		}
	}
}

// svg fasst gleichfarbige Pixel einer Zeile zusammen und schreibt einen Pfad je Farbe.
func (c *canvas) svg(b *strings.Builder) {
	paths := map[byte]*strings.Builder{}
	for y := range c.h {
		for x := 0; x < c.w; {
			ink, start := c.px[y*c.w+x], x
			for x < c.w && c.px[y*c.w+x] == ink {
				x++
			}
			if ink == 0 {
				continue
			}
			if paths[ink] == nil {
				paths[ink] = &strings.Builder{}
			}
			fmt.Fprintf(paths[ink], "M%d %dh%dv1h-%dz", start, y, x-start, x-start)
		}
	}
	for _, ink := range slices.Sorted(maps.Keys(paths)) {
		attr := `fill="` + inks[ink] + `"`
		if inks[ink] == "" {
			attr = `class="ink-` + string(ink) + `"`
		}
		fmt.Fprintf(b, `<path %s d="%s"/>`, attr, paths[ink])
	}
}

func blocks(text string) [][]string {
	var out [][]string
	open := false
	for _, line := range strings.Split(text, "\n") {
		switch {
		case strings.HasPrefix(line, "#"):
		case line == "":
			open = false
		case !open:
			out, open = append(out, []string{line}), true
		default:
			out[len(out)-1] = append(out[len(out)-1], line)
		}
	}
	return out
}

func loadSprites() (map[string]sprite, error) {
	sprites := map[string]sprite{}
	for _, b := range blocks(spriteText) {
		name, outline := strings.CutSuffix(b[0], " +")
		if len(b) < 2 {
			return nil, fmt.Errorf("web: Figur %s ist leer", name)
		}
		for i, row := range b[1:] {
			if len(row) != len(b[1]) {
				return nil, fmt.Errorf("web: Figur %s, Zeile %d ist %d statt %d breit", name, i+1, len(row), len(b[1]))
			}
			for _, ink := range []byte(row) {
				if _, ok := inks[ink]; !ok && ink != '.' {
					return nil, fmt.Errorf("web: Figur %s: unbekannte Farbe %q", name, ink)
				}
			}
		}
		sprites[name] = sprite{b[1:], outline}
	}
	return sprites, nil
}

// loadScenes zeichnet zu jedem Thema das Bild über der Spielfläche.
// Bewegte Figuren bekommen eine eigene Gruppe, alles andere wird ein flaches Bild.
func loadScenes() (map[string]template.HTML, error) {
	sprites, err := loadSprites()
	if err != nil {
		return nil, err
	}
	scenes := map[string]template.HTML{}
	for _, b := range blocks(sceneText) {
		still, moving := newCanvas(sceneWidth, sceneHeight), map[string]*canvas{}
		var order []string
		for _, line := range b[1:] {
			f := strings.Fields(line)
			s, ok := sprites[f[0]]
			if !ok || len(f) < 3 {
				return nil, fmt.Errorf("web: Szene %s: %q", b[0], line)
			}
			x, errX := strconv.Atoi(f[1])
			y, errY := strconv.Atoi(f[2])
			if errX != nil || errY != nil {
				return nil, fmt.Errorf("web: Szene %s: %q", b[0], line)
			}
			target, repeat := still, 1
			if f[0] == "boden" {
				repeat = sceneWidth / len(s.rows[0])
			}
			if len(f) > 3 {
				if moving[f[3]] == nil {
					moving[f[3]] = newCanvas(sceneWidth, sceneHeight)
					order = append(order, f[3])
				}
				target = moving[f[3]]
			}
			for i := range repeat {
				target.draw(s, x+i*len(s.rows[0]), y)
			}
		}
		var out strings.Builder
		fmt.Fprintf(&out, `<svg class="scene" data-scene="%s" viewBox="0 0 %d %d" aria-hidden="true" shape-rendering="crispEdges">`, b[0], sceneWidth, sceneHeight)
		still.svg(&out)
		for _, name := range order {
			fmt.Fprintf(&out, `<g class="%s">`, name)
			moving[name].svg(&out)
			out.WriteString("</g>")
		}
		out.WriteString("</svg>")
		scenes[b[0]] = template.HTML(out.String()) //nolint:gosec // nur eigene, eingebettete Daten
	}
	return scenes, nil
}
