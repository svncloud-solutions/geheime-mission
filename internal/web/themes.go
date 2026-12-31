package web

import (
	"slices"
	"time"

	"github.com/svncloud-solutions/geheime-mission/internal/missions"
)

type theme struct{ Key, Label, Color string }

// Reihenfolge wie im Formular. Farben und Motiv stehen in app.css und art/.
var themes = []theme{
	{"party", "Party", "#3b1e6d"},
	{"silvester", "Silvester", "#101a4e"},
	{"weihnachten", "Weihnachten", "#12506b"},
	{"ostern", "Ostern", "#bfaaff"},
	{"fruehling", "Frühling", "#a4d65e"},
	{"sommer", "Sommer", "#4fd3f2"},
	{"festival", "Festival", "#5b2464"},
}

func findTheme(key string) theme {
	for _, t := range themes {
		if t.Key == key {
			return t
		}
	}
	return themes[0]
}

func themeColor(key string) string { return findTheme(key).Color }
func themeLabel(key string) string { return findTheme(key).Label }

// themeFor schlägt ein Thema passend zum Datum vor.
func themeFor(now time.Time) string {
	switch m, d := now.Month(), now.Day(); {
	case m == time.December && d >= 27:
		return "silvester"
	case m == time.December:
		return "weihnachten"
	}
	return missions.Themes[0]
}

func validTheme(key string) bool { return slices.Contains(missions.Themes, key) }
