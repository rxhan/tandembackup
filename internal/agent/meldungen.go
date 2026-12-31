package agent

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"os"
	"reflect"
	"time"
)

// Das Protokoll liegt als JSON-Zeilen neben dem Zustand, darf Pfade enthalten
// und verlässt das Gerät nie.
const (
	protokollDatei = "protokoll.jsonl"
	maxProtokoll   = 1000 // Die Datei wird bei der doppelten Länge gekürzt.
	maxSicht       = 300  // so viele Zeilen zeigt die Übersicht
)

func (a *Agent) notiz(ok bool, text string) {
	slog.Info(text, "ok", ok)
	a.mu.Lock()
	defer a.mu.Unlock()
	z := Protokollzeile{time.Now().Unix(), ok, text}
	if a.log = append(a.log, z); len(a.log) > maxProtokoll {
		a.log = a.log[len(a.log)-maxProtokoll:]
	}
	if a.Ordner == "" {
		return
	}
	if err := a.schreibeProtokoll(z); err != nil {
		slog.Warn("Protokoll nicht gespeichert", "fehler", err)
	}
}

// schreibeProtokoll erwartet, dass a.mu gehalten wird.
func (a *Agent) schreibeProtokoll(z Protokollzeile) error {
	if a.logZeilen >= 2*maxProtokoll {
		return a.kuerzeProtokoll()
	}
	b, err := json.Marshal(z)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(a.datei(protokollDatei), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	a.logZeilen++
	_, err = f.Write(append(b, '\n'))
	return errors.Join(err, f.Close())
}

func (a *Agent) kuerzeProtokoll() error {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	for _, z := range a.log {
		if err := e.Encode(z); err != nil {
			return err
		}
	}
	a.logZeilen = len(a.log)
	return schreibeSicher(a.datei(protokollDatei), b.Bytes())
}

// ladeProtokoll überspringt unlesbare Zeilen, z. B. nach einem Stromausfall.
func (a *Agent) ladeProtokoll() {
	b, err := os.ReadFile(a.datei(protokollDatei))
	if err != nil {
		return
	}
	kaputt := len(b) > 0 && b[len(b)-1] != '\n'
	for _, z := range bytes.Split(b, []byte{'\n'}) {
		var x Protokollzeile
		if json.Unmarshal(z, &x) == nil && x.Zeit > 0 {
			a.log = append(a.log, x)
		} else if len(z) > 0 {
			kaputt = true
		}
	}
	a.logZeilen = len(a.log)
	a.log = a.log[max(0, len(a.log)-maxProtokoll):]
	if kaputt { // sonst hinge die nächste Zeile an der halben
		_ = a.kuerzeProtokoll()
	}
}

// protokoll liefert höchstens n Zeilen, die neuesten zuletzt. a.mu muss gehalten werden.
func (a *Agent) protokoll(n int) []Protokollzeile {
	return append([]Protokollzeile{}, a.log[max(0, len(a.log)-n):]...)
}

// notizPlaene hält fest, was sich an den Plänen geändert hat.
func (a *Agent) notizPlaene(vorher, nachher []Plan) {
	alt := map[string]Plan{}
	for _, p := range vorher {
		alt[p.Name] = p
	}
	for _, p := range nachher {
		v, da := alt[p.Name]
		delete(alt, p.Name)
		switch {
		case !da:
			a.notiz(true, "Plan „"+p.Name+"“ angelegt, täglich um "+p.Zeit)
		case v.Aktiv != p.Aktiv && p.Aktiv:
			a.notiz(true, "Plan „"+p.Name+"“ eingeschaltet")
		case v.Aktiv != p.Aktiv:
			a.notiz(true, "Plan „"+p.Name+"“ ausgeschaltet")
		case !reflect.DeepEqual(v, p):
			a.notiz(true, "Plan „"+p.Name+"“ geändert")
		}
	}
	for _, p := range vorher {
		if _, weg := alt[p.Name]; weg {
			a.notiz(true, "Plan „"+p.Name+"“ gelöscht")
		}
	}
}
