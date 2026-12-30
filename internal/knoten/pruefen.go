package knoten

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"tandembackup/internal/db"
	"tandembackup/internal/lager"
)

// faecher verteilt die Prüfung aller Dateien auf eine Woche, ein Fach je Stunde.
const faecher = 7 * 24

func (k *Knoten) schleifePruefen(ctx context.Context) {
	letztes, _ := strconv.ParseInt(k.DB.Wert("pruef_fach"), 10, 64)
	for {
		select {
		case <-ctx.Done():
			return
		case fertig := <-k.pruefJetzt:
			fertig <- k.pruefe(ctx, -1)
		case <-time.After(time.Minute):
			jetzt := time.Now().Unix() / 3600
			if letztes == 0 || jetzt-letztes > faecher {
				letztes = jetzt - 1
			}
			if letztes < jetzt && k.L.Bereit() == nil { // verpasste Fächer nachholen
				letztes++
				if err := k.pruefe(ctx, letztes%faecher); err != nil {
					k.ereignis("fehler", "integritaet", err.Error())
				}
				_ = k.DB.SetzeWert("pruef_fach", strconv.FormatInt(letztes, 10))
			}
		}
	}
}

// AllesPruefen prüft sofort alle Dateien.
func (k *Knoten) AllesPruefen(ctx context.Context) error {
	c := make(chan error, 1)
	select {
	case k.pruefJetzt <- c:
		return <-c
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (k *Knoten) pruefe(ctx context.Context, fach int64) error {
	if err := k.L.Bereit(); err != nil {
		return err
	}
	var alle error
	for _, art := range []string{db.Eigene, db.Gast} {
		repos, err := k.DB.Repos(ctx, art)
		if err != nil {
			return err
		}
		for _, r := range repos {
			ordner := k.L.Repo(art, r.ID)
			for _, typ := range lager.Typen {
				l, err := lager.Liste(ordner, typ)
				if err != nil {
					return err
				}
				for n := range l {
					if ctx.Err() != nil {
						return ctx.Err()
					}
					h := fnv.New32a()
					_, _ = h.Write([]byte(n))
					if fach >= 0 && int64(h.Sum32()%faecher) != fach {
						continue
					}
					p := lager.Pfad(ordner, typ, n)
					ok, err := lager.Pruefsumme(p)
					if errors.Is(err, os.ErrNotExist) || ok {
						continue // gerade aufgeräumt oder in Ordnung
					}
					alle = errors.Join(alle, k.repariere(ctx, art, r.ID, typ, n, p))
				}
			}
		}
	}
	if fach < 0 && alle == nil {
		k.ereignis("info", "integritaet", "Alle Dateien geprüft, keine offenen Schäden")
	}
	_ = k.DB.SetzeWert("letzte_pruefung", strconv.FormatInt(time.Now().Unix(), 10))
	return alle
}

func (k *Knoten) repariere(ctx context.Context, art, id, typ, n, pfad string) error {
	if art == db.Gast {
		// Beiseitelegen: Der Node des Partners überträgt fehlende Dateien von selbst neu.
		ziel := filepath.Join(k.L.Wurzel, "defekt")
		if err := os.MkdirAll(ziel, 0o700); err != nil {
			return err
		}
		if err := os.Rename(pfad, filepath.Join(ziel, id+"-"+typ+"-"+n)); err != nil {
			return err
		}
		k.ereignis("warnung", "integritaet", "Eine Datei in der Kopie des Partners war beschädigt. Sie wird automatisch neu übertragen. Bitte den Datenträger im Auge behalten.")
		return nil
	}
	r, err := k.rufPartner(ctx, http.MethodGet, "/v1/gast/"+id+"/"+typ+"/"+n, nil, 0)
	if err == nil {
		defer r.Body.Close()
		if r.StatusCode != http.StatusOK {
			err = fmt.Errorf("HTTP %d", r.StatusCode)
		} else {
			err = lager.Ersetzen(pfad, r.Body)
		}
	}
	if err != nil {
		return fmt.Errorf("Beschädigte Datei %s/%s auf dem eigenen Node, Reparatur aus der Kopie beim Partner nicht möglich: %w", typ, n[:8], err)
	}
	k.ereignis("warnung", "integritaet", "Eine beschädigte Datei wurde aus der Kopie beim Partner repariert. Bitte den Datenträger im Auge behalten.")
	return nil
}
