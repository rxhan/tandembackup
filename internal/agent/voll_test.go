//go:build linux

package agent

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Läuft der Node voll, darf der Agent weder die nächste VM anfangen noch es
// alle halbe Stunde neu versuchen: Jeder Abbruch hinterlässt Reste.
func TestVollerDatentraeger(t *testing.T) {
	a, _ := testAgent(t, func(*Agent) {})
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(`{}`)) }))
	defer s.Close()
	a.client = s.Client()
	o := t.TempDir()
	skript := func(name, text string) string {
		p := filepath.Join(o, name)
		if err := os.WriteFile(p, []byte("#!/bin/sh\n"+text+"\n"), 0o700); err != nil { //nolint:gosec // Testprogramm
			t.Fatal(err)
		}
		return p
	}
	h, _ := os.Hostname()
	alt := pveshBefehl
	defer func() { pveshBefehl = alt }()
	pveshBefehl = skript("pvesh", fmt.Sprintf(`echo '[{"vmid":100,"type":"qemu","node":"%s"},{"vmid":101,"type":"qemu","node":"%s"}]'`, h, h))
	a.Restic = skript("restic", "echo x >>"+o+"/laeufe; echo 'unexpected HTTP response (507): 507 Insufficient Storage' >&2; exit 1")
	p := Plan{Name: "VMs", Art: "proxmox", Zeit: time.Now().Add(-time.Minute).Format("15:04"), Aktiv: true}
	_ = a.aendere(func(z *Zustand) { z.Host, z.Plaene = strings.TrimPrefix(s.URL, "https://"), []Plan{p} })

	lauf := func() int {
		a.planen(context.Background())
		a.arbeit.Lock()
		defer a.arbeit.Unlock()
		b, _ := os.ReadFile(filepath.Join(o, "laeufe")) //nolint:gosec // eigener Ordner
		return strings.Count(string(b), "x")
	}
	if n := lauf(); n != 1 {
		t.Fatal("nach der ersten VM muss Schluss sein:", n)
	}
	if v := time.Until(time.Unix(a.lies().Versuch["VMs"], 0).Add(versuchAbstand)); v < 5*time.Hour || v > vollAbstand {
		t.Error("nächster Versuch in", v)
	}
	if z := a.lies(); len(z.Offen) > 0 && z.Offen[0].Code != "platte_voll" {
		t.Error("Meldung nennt nicht die Ursache:", z.Offen[0].Code)
	}
	if n := lauf(); n != 1 {
		t.Fatal("zu früh wiederholt:", n)
	}
}
