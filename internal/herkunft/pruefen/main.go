// pruefen kontrolliert im Release-Ablauf den Ordner, den der Node ausliefert,
// mit derselben Prüfung wie der Agent. Aufruf: pruefen <ordner> <version>
package main

import (
	"crypto/sha256"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strings"

	"tandembackup/internal/herkunft"
	"tandembackup/internal/protokoll"
)

func main() {
	if len(os.Args) != 3 {
		log.Fatal("Aufruf: pruefen <ordner> <version>")
	}
	o, soll := os.Args[1], os.Args[2]
	nachweis, err := os.ReadFile(filepath.Join(o, protokoll.NachweisDatei)) //nolint:gosec // Werkzeug für den Release-Ablauf
	if err != nil {
		log.Fatal(err)
	}
	for _, datei := range []string{"tandembackup-agent-setup.exe", "tandembackup-agent_amd64.deb", "tandembackup-agent_arm64.deb"} {
		b, err := os.ReadFile(filepath.Join(o, datei)) //nolint:gosec // siehe oben
		if err != nil {
			log.Fatal(err)
		}
		s := sha256.Sum256(b)
		v, err := herkunft.Pruefen(nachweis, s[:], func(name, version string) bool {
			return name == strings.Replace(datei, "agent_", "agent_"+version+"_", 1)
		})
		if err != nil || v != soll {
			log.Fatalf("%s: %q %v", datei, v, err) //nolint:gosec // Ausgabe im eigenen Ablauf
		}
		fmt.Println("OK", datei, v)
	}
}
