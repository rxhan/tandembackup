// Package agentweb enthält die gebaute lokale Oberfläche des Agents.
package agentweb

import (
	"embed"
	"net/http"

	"tandembackup/web/statisch"
)

//go:embed all:dist
var dateien embed.FS

// Handler liefert die Oberfläche.
func Handler() http.Handler { return statisch.Handler(dateien, "dist") }
