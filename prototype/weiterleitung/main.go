// Prototyp Phase 0: überträgt ein verschlüsseltes restic-Repository zwischen
// zwei rest-servern, ohne das Repository-Passwort zu kennen.
package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
)

type blob struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
}

var (
	src       = flag.String("src", "", "Quelle, z. B. http://127.0.0.1:8000/repo")
	dst       = flag.String("dst", "", "Ziel")
	prune     = flag.Bool("prune", false, "im Ziel löschen, was in der Quelle fehlt (nur im Wartungsfenster)")
	failAfter = flag.Int("fail-after", -1, "Test: nach N Änderungen am Ziel abbrechen")
	failMid   = flag.Bool("fail-mid", false, "Test: beim Abbruch zuvor eine halbe Datei senden")
	naive     = flag.Bool("naive-order", false, "Test: Dateien in falscher Reihenfolge auflisten")
	hook      = flag.String("between-lists", "", "Test: Befehl zwischen erster und zweiter Auflistung")
	ops       int
	errAbort  = errors.New("ABBRUCH (simuliert)")
	corrupt   []string
)

func call(method, url string, body io.Reader, size int64) (*http.Response, error) {
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.ContentLength = size
	}
	req.Header.Set("Accept", "application/vnd.x.restic.rest.v2")
	return http.DefaultClient.Do(req)
}

func get(url string) ([]byte, int, error) {
	r, err := call("GET", url, nil, 0)
	if err != nil {
		return nil, 0, err
	}
	defer r.Body.Close()
	b, err := io.ReadAll(r.Body)
	return b, r.StatusCode, err
}

func list(base, typ string) (map[string]int64, error) {
	b, code, err := get(base + "/" + typ + "/")
	if err != nil {
		return nil, err
	}
	if code != 200 {
		return nil, fmt.Errorf("auflisten %s: HTTP %d", typ, code)
	}
	var l []blob
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	m := map[string]int64{}
	for _, x := range l {
		if len(x.Name) == 64 { // Reste wie *.rest-server-temp* überspringen
			m[x.Name] = x.Size
		}
	}
	return m, nil
}

// step zählt jede Änderung am Ziel und simuliert den Abbruch davor.
func step(url string, data []byte) error {
	if *failAfter >= 0 && ops >= *failAfter {
		if *failMid && len(data) > 1 {
			half := io.MultiReader(bytes.NewReader(data[:len(data)/2]), errReader{})
			if r, err := call("POST", url, half, int64(len(data))); err == nil {
				r.Body.Close()
			}
		}
		return errAbort
	}
	ops++
	return nil
}

type errReader struct{}

func (errReader) Read([]byte) (int, error) { return 0, errAbort }

func post(url string, data []byte) error {
	if err := step(url, data); err != nil {
		return err
	}
	r, err := call("POST", url, bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return err
	}
	r.Body.Close()
	if r.StatusCode != 200 {
		return fmt.Errorf("POST: HTTP %d", r.StatusCode)
	}
	return nil
}

func copyMissing(typ string, want map[string]int64) error {
	have, err := list(*dst, typ)
	if err != nil {
		return err
	}
	var names []string
	for n := range want {
		if _, ok := have[n]; !ok {
			names = append(names, n)
		}
	}
	sort.Strings(names)
	bad := 0
	for _, n := range names {
		data, code, err := get(*src + "/" + typ + "/" + n)
		if err != nil || code != 200 {
			return fmt.Errorf("lesen %s/%s: HTTP %d %v", typ, n, code, err)
		}
		sum := sha256.Sum256(data)
		if hex.EncodeToString(sum[:]) != n {
			fmt.Printf("BESCHÄDIGT %s/%s – wird nicht übertragen\n", typ, n)
			corrupt = append(corrupt, n)
			bad++
			continue
		}
		if err := post(*dst+"/"+typ+"/"+n, data); err != nil {
			return err
		}
		fmt.Printf("gesendet %s/%s (%d Bytes)\n", typ, n[:8], len(data))
	}
	if bad > 0 {
		// Nichts senden, was auf die fehlende Datei verweisen könnte.
		return fmt.Errorf("%d beschädigte Datei(en) in %s, Folgestufen ausgelassen", bad, typ)
	}
	return nil
}

func syncConfig() error {
	s, code, err := get(*src + "/config")
	if err != nil || code != 200 || len(s) == 0 {
		return fmt.Errorf("config der Quelle nicht lesbar: HTTP %d %v", code, err)
	}
	d, code, err := get(*dst + "/config")
	if err != nil {
		return err
	}
	if code == 404 {
		r, err := call("POST", *dst+"/?create=true", nil, 0)
		if err != nil {
			return err
		}
		r.Body.Close()
		return post(*dst+"/config", s)
	}
	if !bytes.Equal(s, d) {
		return errors.New("config weicht ab: anderes Repository oder beschädigt")
	}
	return nil
}

func run() error {
	// Auflisten in umgekehrter Schreibreihenfolge von restic
	// (data → index → snapshots). Alles, worauf ein gelisteter Snapshot
	// verweist, steht so garantiert in den späteren Listen.
	order := []string{"snapshots", "index", "data", "keys"}
	if *naive {
		order = []string{"keys", "data", "index", "snapshots"}
	}
	lists := map[string]map[string]int64{}
	for i, t := range order {
		if (i == 1 && !*naive || i == 2 && *naive) && *hook != "" {
			if out, err := exec.Command("sh", "-c", *hook).CombinedOutput(); err != nil {
				return fmt.Errorf("hook: %v %s", err, out)
			}
		}
		l, err := list(*src, t)
		if err != nil {
			return err
		}
		lists[t] = l
	}
	if err := syncConfig(); err != nil {
		return err
	}
	for _, t := range []string{"keys", "data", "index", "snapshots"} {
		if err := copyMissing(t, lists[t]); err != nil {
			return err
		}
	}
	if !*prune {
		return nil
	}
	// Löschen in Gegenrichtung: erst die Verweise, dann das Verwiesene.
	for _, t := range []string{"snapshots", "index", "data"} {
		have, err := list(*dst, t)
		if err != nil {
			return err
		}
		var names []string
		for n := range have {
			if _, ok := lists[t][n]; !ok {
				names = append(names, n)
			}
		}
		sort.Strings(names)
		for _, n := range names {
			if err := step("", nil); err != nil {
				return err
			}
			r, err := call("DELETE", *dst+"/"+t+"/"+n, nil, 0)
			if err != nil {
				return err
			}
			r.Body.Close()
			if r.StatusCode != 200 {
				return fmt.Errorf("DELETE %s: HTTP %d", t, r.StatusCode)
			}
			fmt.Printf("gelöscht %s/%s\n", t, n[:8])
		}
	}
	return nil
}

func main() {
	flag.Parse()
	*src, *dst = strings.TrimRight(*src, "/"), strings.TrimRight(*dst, "/")
	err := run()
	fmt.Printf("änderungen=%d beschädigt=%d\n", ops, len(corrupt))
	if errors.Is(err, errAbort) {
		fmt.Println(err)
		os.Exit(3)
	}
	if err != nil {
		fmt.Println("FEHLER:", err)
		os.Exit(1)
	}
}
