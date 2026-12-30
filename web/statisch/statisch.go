// Package statisch liefert eingebettete Oberflächen aus.
package statisch

import (
	"io/fs"
	"net/http"
	"strings"
)

// Handler liefert eingebettete Dateien. Unbekannte Pfade führen zur Startseite.
func Handler(quelle fs.FS, ordner string) http.Handler {
	d, err := fs.Sub(quelle, ordner)
	if err != nil {
		panic(err) // Ordner ist einkompiliert
	}
	f := http.FileServerFS(d)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/")
		if _, err := fs.Stat(d, p); err != nil || p == "" {
			r.URL.Path = "/"
			w.Header().Set("Cache-Control", "no-cache")
		} else {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		f.ServeHTTP(w, r)
	})
}
