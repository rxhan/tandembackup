// wurzel holt die aktuellen Schlüssel von Sigstore über dessen signiertes
// TUF-Verzeichnis. Aufruf im Projektordner: go run ./internal/herkunft/wurzel
package main

import (
	"log"
	"os"

	"github.com/sigstore/sigstore-go/pkg/tuf"
)

func main() {
	o := tuf.DefaultOptions().WithDisableLocalCache()
	c, err := tuf.New(o)
	if err != nil {
		log.Fatal(err)
	}
	b, err := c.GetTarget("trusted_root.json")
	if err != nil {
		log.Fatal(err)
	}
	if err := os.WriteFile("internal/herkunft/trusted_root.json", b, 0o644); err != nil { //nolint:gosec // öffentlich
		log.Fatal(err)
	}
}
