package knoten

import (
	"net/http"
	"path/filepath"
	"slices"
)

// PaketOrdner enthält die Agent-Pakete, die zu dieser Version des Nodes gehören.
var PaketOrdner = "/usr/share/tandembackup/pakete"

var pakete = []string{"tandembackup-agent-setup.exe", "tandembackup-agent_amd64.deb", "tandembackup-agent_arm64.deb", "SHA256SUMS"}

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
