package knoten

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"tandembackup/internal/protokoll"
)

func TestPaketeOhneAnmeldung(t *testing.T) {
	alt := PaketOrdner
	PaketOrdner = t.TempDir()
	defer func() { PaketOrdner = alt }()
	for _, n := range []string{"tandembackup-agent-setup.exe", "geheim.txt"} {
		if err := os.WriteFile(filepath.Join(PaketOrdner, n), []byte("inhalt"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if v := agentVersion(); v != "" {
		t.Error("Update ohne Herkunftsnachweis angeboten:", v)
	}
	for n, x := range map[string]string{"VERSION": "1.2.3\n", protokoll.NachweisDatei: "{}"} {
		if err := os.WriteFile(filepath.Join(PaketOrdner, n), []byte(x), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if v := agentVersion(); v != "1.2.3" {
		t.Error(v)
	}
	web := neuerKnoten(t).Web(http.NotFoundHandler())
	for pfad, soll := range map[string]int{"/download/tandembackup-agent-setup.exe": 200, "/download/tandembackup-agent_arm64.deb": 404, "/download/geheim.txt": 404, "/download/..%2f..%2fetc%2fpasswd": 404, "/download/": 404} {
		w := httptest.NewRecorder()
		web.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "https://127.0.0.1"+pfad, nil))
		if w.Code != soll {
			t.Error(pfad, w.Code, soll)
		}
		if soll == 200 && (w.Body.String() != "inhalt" || w.Header().Get("Content-Disposition") == "") {
			t.Error(pfad, w.Header())
		}
	}
}
