package agent

import (
	"fmt"
	"os"
	"strings"
	"testing"
)

func TestProtokollBleibt(t *testing.T) {
	o := t.TempDir()
	a, err := Neu(o, "1")
	if err != nil {
		t.Fatal(err)
	}
	a.notiz(true, "erste")
	a.notiz(false, "zweite")
	f, err := os.OpenFile(a.datei(protokollDatei), os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = f.WriteString(`{"zeit":17,"te`) // Stromausfall mitten in der Zeile
	_ = f.Close()
	if a, err = Neu(o, "1"); err != nil {
		t.Fatal(err)
	}
	a.notiz(true, "dritte")
	if a, err = Neu(o, "1"); err != nil {
		t.Fatal(err)
	}
	if len(a.log) != 3 || a.log[0].Text != "erste" || a.log[1].OK || a.log[2].Text != "dritte" {
		t.Fatalf("%+v", a.log)
	}
	for i := range 2*maxProtokoll + 50 {
		a.notiz(true, fmt.Sprint("Zeile ", i))
	}
	b, err := os.ReadFile(a.datei(protokollDatei))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(b), "\n"); n > 2*maxProtokoll || n != a.logZeilen {
		t.Errorf("%d Zeilen, gezählt %d", n, a.logZeilen)
	}
	letzte := fmt.Sprint("Zeile ", 2*maxProtokoll+49)
	if a, err = Neu(o, "1"); err != nil {
		t.Fatal(err)
	}
	if len(a.log) != maxProtokoll || a.log[maxProtokoll-1].Text != letzte || len(a.protokoll(maxSicht)) != maxSicht {
		t.Errorf("%d Zeilen, letzte %q", len(a.log), a.log[len(a.log)-1].Text)
	}
}

func TestNotizPlaene(t *testing.T) {
	a := &Agent{}
	p := Plan{Name: "A", Zeit: "20:00", Aktiv: true}
	aus, spaeter := p, p
	aus.Aktiv, spaeter.Zeit = false, "21:00"
	a.notizPlaene(nil, []Plan{p})
	a.notizPlaene([]Plan{p}, []Plan{p})
	a.notizPlaene([]Plan{p}, []Plan{aus})
	a.notizPlaene([]Plan{aus}, []Plan{p})
	a.notizPlaene([]Plan{p}, []Plan{spaeter})
	a.notizPlaene([]Plan{p}, nil)
	var l []string
	for _, z := range a.log {
		l = append(l, strings.TrimPrefix(z.Text, "Plan „A“ "))
	}
	if s := strings.Join(l, "|"); s != "angelegt, täglich um 20:00|ausgeschaltet|eingeschaltet|geändert|gelöscht" {
		t.Error(s)
	}
}

func TestWartetAufNodeEinmal(t *testing.T) {
	a := &Agent{}
	p := Plan{Name: "A"}
	a.wartetAufNode(p, 1)
	a.wartetAufNode(p, 1)
	a.wartetAufNode(p, 2)
	if len(a.log) != 2 {
		t.Errorf("%+v", a.log)
	}
}
