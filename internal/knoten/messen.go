package knoten

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"bruderbackup/internal/db"
	"bruderbackup/internal/lager"
)

const (
	takt    = 2 * time.Second
	rohTakt = 10 // Sekunden
)

// Punkt ist ein Live-Messwert: Verkehr in Byte/s, Platz in Byte.
type Punkt struct {
	Zeit int64      `json:"t"`
	V    [4]float64 `json:"v"` // geraete_rein, geraete_raus, tunnel_rein, tunnel_raus
	P    [4]float64 `json:"p"` // eigene, gast, rueckfall, frei
}

var (
	reihenV = [4]string{"geraete_rein", "geraete_raus", "tunnel_rein", "tunnel_raus"}
	reihenP = [4]string{"eigene", "gast", "rueckfall", "frei"}
)

type messung struct {
	mu     sync.Mutex
	ring   []Punkt
	hoerer map[chan Punkt]struct{}
	platz  [4]float64
}

func (m *messung) neu(p Punkt) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.ring = append(m.ring, p)
	alt := 0 // nach Zeit kürzen: Nach einem Neustart liegen die Punkte weiter auseinander
	for m.ring[alt].Zeit < p.Zeit-3600 {
		alt++
	}
	m.ring = m.ring[alt:]
	for c := range m.hoerer {
		select {
		case c <- p:
		default: // langsamer Browser verpasst einen Punkt
		}
	}
}

// Abonnieren liefert die letzte Stunde und danach neue Punkte.
func (k *Knoten) Abonnieren() (bisher []Punkt, neu chan Punkt, ende func()) {
	m := &k.mess
	m.mu.Lock()
	defer m.mu.Unlock()
	c := make(chan Punkt, 8)
	if m.hoerer == nil {
		m.hoerer = map[chan Punkt]struct{}{}
	}
	m.hoerer[c] = struct{}{}
	return append([]Punkt{}, m.ring...), c, func() {
		m.mu.Lock()
		delete(m.hoerer, c)
		m.mu.Unlock()
	}
}

// platzJetzt nutzt die mitgezählten Größen, damit die Anzeige sofort stimmt.
func (k *Knoten) platzJetzt(ctx context.Context) [4]float64 {
	k.mess.mu.Lock()
	p := k.mess.platz
	k.mess.mu.Unlock()
	if k.L.Bereit() != nil {
		return [4]float64{}
	}
	for i, art := range []string{db.Eigene, db.Gast} {
		_ = k.DB.QueryRowContext(ctx, "SELECT COALESCE(SUM(bytes),0) FROM repos WHERE art=?", art).Scan(&p[i])
	}
	p[3] = float64(max(0, k.L.Frei()+lager.Reserve))
	return p
}

// belegungAbgleichen zählt die Rückfallstände, denn dort ändert sich nur selten etwas.
func (k *Knoten) belegungAbgleichen() {
	if k.L.Bereit() != nil {
		return
	}
	b, err := k.L.Belegung()
	if err != nil {
		slog.Warn("Belegung", "fehler", err)
		return
	}
	k.mess.mu.Lock()
	k.mess.platz[2] = float64(b["rueckfall"])
	k.mess.mu.Unlock()
}

func (k *Knoten) schleifeMessen(ctx context.Context) {
	k.ringLaden(ctx)
	k.belegungAbgleichen()
	z := &k.zaehler
	lies := func() [4]int64 {
		return [4]int64{z.GeraeteRein.Load(), z.GeraeteRaus.Load(), z.TunnelRein.Load(), z.TunnelRaus.Load()}
	}
	alt, zeit := lies(), time.Now()
	geraeteAlt := map[string]int64{}
	var roh []Punkt
	var sammel Punkt
	var anzahl, belegt, verdichtet int64
	t := time.NewTicker(takt)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
		jetzt := time.Now()
		neu, dt := lies(), jetzt.Sub(zeit).Seconds()
		p := Punkt{Zeit: jetzt.Unix()}
		for i := range neu {
			p.V[i] = float64(neu[i]-alt[i]) / dt
		}
		alt, zeit = neu, jetzt
		if jetzt.Unix()-belegt > 300 {
			belegt = jetzt.Unix()
			go k.belegungAbgleichen()
		}
		p.P = k.platzJetzt(ctx)
		k.mess.neu(p)

		if s := p.Zeit / rohTakt * rohTakt; s != sammel.Zeit {
			if anzahl > 0 {
				for i := range sammel.V {
					sammel.V[i] /= float64(anzahl)
				}
				roh = append(roh, sammel)
			}
			sammel, anzahl = Punkt{Zeit: s}, 0
		}
		for i := range p.V {
			sammel.V[i] += p.V[i]
		}
		sammel.P = p.P
		anzahl++
		if len(roh) >= 6 { // einmal je Minute schreiben, schont SD-Karten
			if err := k.messwerteSchreiben(ctx, roh, geraeteAlt); err != nil {
				slog.Warn("Messwerte", "fehler", err)
			}
			roh = roh[:0]
		}
		if jetzt.Unix()-verdichtet > 600 {
			verdichtet = jetzt.Unix()
			if err := verdichten(k.DB, jetzt.Unix()); err != nil {
				slog.Warn("Verdichten", "fehler", err)
			}
		}
	}
}

func (k *Knoten) messwerteSchreiben(ctx context.Context, roh []Punkt, geraete map[string]int64) error {
	l, err := k.DB.Geraete(ctx)
	if err != nil {
		return err
	}
	tx, err := k.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	s, err := tx.Prepare("INSERT OR REPLACE INTO messwerte(stufe,zeit,reihe,wert) VALUES(?,?,?,?)")
	if err != nil {
		return err
	}
	defer s.Close()
	for _, p := range roh {
		for i := range p.V {
			if _, err := s.Exec(rohTakt, p.Zeit, reihenV[i], p.V[i]); err != nil {
				return err
			}
			if _, err := s.Exec(rohTakt, p.Zeit, reihenP[i], p.P[i]); err != nil {
				return err
			}
		}
	}
	minute := roh[len(roh)-1].Zeit / 60 * 60
	for _, g := range l {
		if v, da := geraete[g.ID]; da {
			if _, err := s.Exec(60, minute, "g:"+g.ID, float64(g.Rein-v)/60); err != nil {
				return err
			}
		}
		geraete[g.ID] = g.Rein
	}
	return tx.Commit()
}

// verdichten bildet Minuten- und Stundenmittel und löscht alte Werte. Zeiten
// ohne Messung bleiben leer.
func verdichten(d *db.DB, jetzt int64) error {
	for _, s := range []struct{ von, nach, behalten int64 }{{rohTakt, 60, tag}, {60, 3600, 30 * tag}, {3600, 0, 730 * tag}} {
		if s.nach > 0 {
			if _, err := d.Exec(`INSERT OR REPLACE INTO messwerte(stufe,zeit,reihe,wert)
				SELECT ?, zeit/?*?, reihe, AVG(wert) FROM messwerte WHERE stufe=? AND zeit>=? AND zeit<? GROUP BY reihe, zeit/?`,
				s.nach, s.nach, s.nach, s.von, (jetzt-2*s.nach-7200)/s.nach*s.nach, jetzt/s.nach*s.nach, s.nach); err != nil {
				return err
			}
		}
		if _, err := d.Exec("DELETE FROM messwerte WHERE stufe=? AND zeit<?", s.von, jetzt-s.behalten); err != nil {
			return err
		}
	}
	return nil
}

func (k *Knoten) ringLaden(ctx context.Context) {
	von := time.Now().Unix() - 3600
	r, err := k.DB.QueryContext(ctx, "SELECT zeit,reihe,wert FROM messwerte WHERE stufe=? AND zeit>=? ORDER BY zeit", rohTakt, von)
	if err != nil {
		return
	}
	defer r.Close()
	for r.Next() {
		var z int64
		var n string
		var w float64
		if r.Scan(&z, &n, &w) != nil {
			return
		}
		if l := len(k.mess.ring); l == 0 || k.mess.ring[l-1].Zeit != z {
			k.mess.ring = append(k.mess.ring, Punkt{Zeit: z})
		}
		p := &k.mess.ring[len(k.mess.ring)-1]
		for i := range reihenV {
			if n == reihenV[i] {
				p.V[i] = w
			}
			if n == reihenP[i] {
				p.P[i] = w
			}
		}
	}
}

// Verlauf liefert Messwerte in passender Auflösung.
func (k *Knoten) Verlauf(ctx context.Context, von, bis int64) (stufe int64, werte map[string][][2]float64, err error) {
	switch alter := time.Now().Unix() - von; {
	case bis-von <= 6*3600 && alter <= tag:
		stufe = rohTakt
	case bis-von <= 7*tag && alter <= 30*tag:
		stufe = 60
	default:
		stufe = 3600
	}
	if stufe > rohTakt { // sonst fehlten die Minuten seit der letzten Verdichtung
		if err := verdichten(k.DB, time.Now().Unix()); err != nil {
			return 0, nil, err
		}
	}
	// Werte je Gerät gibt es nur ab Minutenauflösung.
	r, err := k.DB.QueryContext(ctx, `SELECT reihe,zeit,wert FROM messwerte WHERE (stufe=? OR (stufe=60 AND ?=10 AND reihe LIKE 'g:%'))
		AND zeit>=? AND zeit<=? ORDER BY reihe,zeit`, stufe, stufe, von, bis)
	if err != nil {
		return 0, nil, err
	}
	defer r.Close()
	werte = map[string][][2]float64{}
	for r.Next() {
		var n string
		var z, w float64
		if err := r.Scan(&n, &z, &w); err != nil {
			return 0, nil, err
		}
		werte[n] = append(werte[n], [2]float64{z, w})
	}
	return stufe, werte, r.Err()
}
