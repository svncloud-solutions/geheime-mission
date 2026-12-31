// Package store verwahrt die laufenden Spiele.
package store

import (
	"errors"

	"github.com/svncloud-solutions/geheime-mission/internal/game"
)

// Fehler des Speichers.
var (
	ErrNotFound = errors.New("store: Spiel nicht gefunden")
	ErrFull     = errors.New("store: zu viele Spiele gleichzeitig")
)

// Store verwahrt Spiele. Abgelaufene Spiele verhalten sich wie unbekannte.
type Store interface {
	// Create legt ein neues Spiel ab.
	Create(g *game.Game) error
	// View ruft fn mit dem aktuellen Stand auf. fn darf ihn weder verändern noch behalten.
	View(id string, fn func(*game.Game)) error
	// Each ruft fn nacheinander mit jedem Spiel auf, in beliebiger Reihenfolge. Es gilt dasselbe wie bei View.
	Each(fn func(*game.Game))
	// Update ruft fn unter der Sperre dieses Spiels auf. Hat fn den Stand
	// verändert (Rev), ist er nach der Rückkehr gesichert, auch wenn fn einen
	// Fehler liefert. Scheitert die Sicherung, gilt weiter der alte Stand.
	Update(id string, fn func(*game.Game) error) error
	// Sweep entfernt abgelaufene Spiele und liefert deren Anzahl.
	Sweep() (int, error)
	// Len ist die Anzahl der verwahrten Spiele.
	Len() int
}
