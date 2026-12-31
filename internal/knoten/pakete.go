package knoten

import (
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"tandembackup/internal/protokoll"
)

// PaketOrdner enthält die Agent-Pakete, die zu dieser Version des Nodes gehören.
var PaketOrdner = "/usr/share/tandembackup/pakete"

var pakete = []string{"tandembackup-agent-setup.exe", "tandembackup-agent_amd64.deb", "tandembackup-agent_arm64.deb", "SHA256SUMS", protokoll.NachweisDatei}

// agentVersion nennt die Version der Pakete, wenn ein Herkunftsnachweis dabei ist.
// Ohne ihn, also in selbst gebauten Images, bietet der Node keine Updates an.
func agentVersion() string {
	if _, err := os.Stat(filepath.Join(PaketOrdner, protokoll.NachweisDatei)); err != nil {
		return ""
	}
	b, err := os.ReadFile(filepath.Join(PaketOrdner, "VERSION"))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(b))
}

// paket liefert ein Agent-Paket. Ohne Anmeldung, damit sich ein Gerät ohne
// Browser mit einem Befehl versorgen kann. Die Pakete enthalten nichts Geheimes.
func paket(w http.ResponseWriter, r *http.Request) {
	n := r.PathValue("name")
	if !slices.Contains(pakete, n) {
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", "application/octet-stream")
	h.Set("Content-Disposition", `attachment; filename="`+n+`"`)
	h.Set("Cache-Control", "no-cache") // nach einem Update des Nodes gilt derselbe Name
	http.ServeFile(w, r, filepath.Join(PaketOrdner, n))
}
