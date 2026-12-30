package diagnose

import (
	"errors"
	"testing"
	"time"

	"tandembackup/internal/netzapi"
)

func TestTunnel(t *testing.T) {
	jetzt := time.Now()
	for _, f := range []struct {
		n    netzapi.Status
		err  error
		soll Stufe
	}{
		{netzapi.Status{}, nil, Offen},
		{netzapi.Status{MitGegenst: true}, nil, Offen}, // nie als Erfolg oder Fehler zeigen
		{netzapi.Status{MitGegenst: true, Handshake: jetzt.Add(-time.Hour)}, nil, Fehler},
		{netzapi.Status{MitGegenst: true, Handshake: jetzt.Add(-time.Minute)}, errors.New("x"), Fehler},
		{netzapi.Status{MitGegenst: true, Handshake: jetzt.Add(-time.Minute)}, nil, OK},
	} {
		if b := Tunnel(jetzt, f.n, f.err); b.Stufe != f.soll || b.Text == "" {
			t.Errorf("%+v: %+v", f, b)
		}
	}
}

func TestUeberfaellig(t *testing.T) {
	von := time.Date(2027, 3, 1, 0, 0, 0, 0, time.UTC)
	for _, tage := range []int{6, 45, 90} {
		bis := von.AddDate(0, 0, tage)
		if Ueberfaellig(von, bis, von.Add(time.Hour)) || !Ueberfaellig(von, bis, bis.Add(-time.Hour)) {
			t.Error(tage)
		}
	}
}
