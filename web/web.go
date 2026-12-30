// Package web enthält die gebaute Weboberfläche des Nodes.
package web

import (
	"embed"
	"net/http"

	"bruderbackup/web/statisch"
)

//go:embed all:dist
var dateien embed.FS

// Handler liefert die Oberfläche.
func Handler() http.Handler { return statisch.Handler(dateien, "dist") }
