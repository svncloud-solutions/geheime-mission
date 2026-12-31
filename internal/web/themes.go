package web

import (
	"slices"
	"time"

	"github.com/svncloud-solutions/geheime-mission/internal/missions"
)

type theme struct{ Key, Label, Color string }

// Reihenfolge wie im Formular. Farben und Motiv stehen in app.css und scenes.html.
var themes = []theme{
	{"party", "Party", "#0f5c5f"},
	{"silvester", "Silvester", "#8a1f22"},
	{"weihnachten", "Weihnachten", "#1d5233"},
	{"ostern", "Ostern", "#6a4a86"},
	{"fruehling", "Frühling", "#486824"},
	{"sommer", "Sommer", "#126079"},
	{"festival", "Festival", "#6b3320"},
}

func themeColor(key string) string {
	for _, t := range themes {
		if t.Key == key {
			return t.Color
		}
	}
	return themes[0].Color
}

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
