// Package db speichert Konfiguration, Geräte, Berichte und Messwerte in SQLite.
package db

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite" // Treiber

	"tandembackup/internal/config"
)

// schritte sind die Migrationen. Nur anhängen, nie ändern.
var schritte = []string{`
CREATE TABLE werte (name TEXT PRIMARY KEY, wert TEXT NOT NULL);
CREATE TABLE repos (id TEXT PRIMARY KEY, art TEXT NOT NULL, name TEXT NOT NULL, bytes INTEGER NOT NULL DEFAULT 0,
  schluessel TEXT NOT NULL DEFAULT '', bestaetigt INTEGER NOT NULL DEFAULT 0, liste_nr INTEGER NOT NULL DEFAULT 0,
  gespiegelt INTEGER NOT NULL DEFAULT 0, rueckstand INTEGER NOT NULL DEFAULT 0, config_hash TEXT NOT NULL DEFAULT '');
CREATE TABLE geraete (id TEXT PRIMARY KEY, name TEXT NOT NULL, system TEXT NOT NULL, token_hash TEXT NOT NULL, repo TEXT NOT NULL,
  verwaltung INTEGER NOT NULL DEFAULT 0, gesperrt INTEGER NOT NULL DEFAULT 0, eingerichtet INTEGER NOT NULL DEFAULT 0, erstellt INTEGER NOT NULL,
  gesehen INTEGER NOT NULL DEFAULT 0, gesichert INTEGER NOT NULL DEFAULT 0, beim_partner INTEGER NOT NULL DEFAULT 0,
  rein INTEGER NOT NULL DEFAULT 0, raus INTEGER NOT NULL DEFAULT 0, version TEXT NOT NULL DEFAULT '', plaene TEXT NOT NULL DEFAULT '[]');
CREATE TABLE codes (hash TEXT PRIMARY KEY, eigenes_repo INTEGER NOT NULL, ablauf INTEGER NOT NULL);
CREATE TABLE auftraege (id INTEGER PRIMARY KEY, geraet TEXT NOT NULL, art TEXT NOT NULL, erstellt INTEGER NOT NULL, geholt INTEGER NOT NULL DEFAULT 0);
CREATE TABLE berichte (id INTEGER PRIMARY KEY, geraet TEXT NOT NULL, art TEXT NOT NULL, plan TEXT NOT NULL, ok INTEGER NOT NULL, code TEXT NOT NULL,
  start INTEGER NOT NULL, ende INTEGER NOT NULL, gelesen INTEGER NOT NULL, neu INTEGER NOT NULL, gepackt INTEGER NOT NULL);
CREATE INDEX berichte_zeit ON berichte (start);
CREATE TABLE snapshots (id TEXT PRIMARY KEY, repo TEXT NOT NULL, geraet TEXT NOT NULL, zeit INTEGER NOT NULL, partner INTEGER NOT NULL DEFAULT 0);
CREATE TABLE ereignisse (id INTEGER PRIMARY KEY, zeit INTEGER NOT NULL, stufe TEXT NOT NULL, art TEXT NOT NULL, text TEXT NOT NULL);
CREATE TABLE messwerte (stufe INTEGER NOT NULL, zeit INTEGER NOT NULL, reihe TEXT NOT NULL, wert REAL NOT NULL, PRIMARY KEY (stufe, reihe, zeit)) WITHOUT ROWID;
CREATE TABLE listen (id INTEGER PRIMARY KEY, repo TEXT NOT NULL, daten BLOB NOT NULL);
CREATE TABLE sitzungen (hash TEXT PRIMARY KEY, csrf TEXT NOT NULL, ablauf INTEGER NOT NULL);
`}

// Repo-Arten.
const (
	Eigene = "eigene"
	Gast   = "gast"
)

// DB ist die geöffnete Datenbank.
type DB struct{ *sql.DB }

// Oeffnen öffnet die Datenbank und führt Migrationen aus. Vor einer Migration
// entsteht eine Kopie der bisherigen Datei.
func Oeffnen(datei string) (*DB, error) {
	d, err := sql.Open("sqlite", "file:"+datei+"?_pragma=journal_mode(WAL)&_pragma=busy_timeout(10000)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)")
	if err != nil {
		return nil, err
	}
	d.SetMaxOpenConns(1) // ein Schreiber, dafür nie „database is locked“
	var v int
	if err := d.QueryRow("PRAGMA user_version").Scan(&v); err != nil {
		return nil, fmt.Errorf("Datenbank nicht lesbar: %w", err)
	}
	if v > len(schritte) {
		return nil, fmt.Errorf("Die Datenbank stammt von einer neueren Version (Stand %d). Bitte das neuere Image verwenden oder die Sicherung in %s zurückspielen", v, filepath.Dir(datei))
	}
	if v > 0 && v < len(schritte) {
		ziel := fmt.Sprintf("%s.vor-%d-%s", datei, len(schritte), time.Now().Format("20060102-150405"))
		if _, err := d.Exec("VACUUM INTO ?", ziel); err != nil {
			return nil, fmt.Errorf("Sicherung vor der Migration: %w", err)
		}
	}
	for ; v < len(schritte); v++ {
		tx, err := d.Begin()
		if err != nil {
			return nil, err
		}
		if _, err = tx.Exec(schritte[v]); err == nil {
			_, err = tx.Exec(fmt.Sprintf("PRAGMA user_version=%d", v+1))
		}
		if err != nil {
			_ = tx.Rollback()
			return nil, fmt.Errorf("Migration %d: %w", v+1, err)
		}
		if err := tx.Commit(); err != nil {
			return nil, err
		}
	}
	return &DB{d}, os.Chmod(datei, 0o600)
}

// Wert liest einen Einzelwert, fehlend = "".
func (d *DB) Wert(name string) string {
	var s string
	_ = d.QueryRow("SELECT wert FROM werte WHERE name=?", name).Scan(&s)
	return s
}

// SetzeWert schreibt einen Einzelwert.
func (d *DB) SetzeWert(name, wert string) error {
	_, err := d.Exec("INSERT INTO werte VALUES(?,?) ON CONFLICT(name) DO UPDATE SET wert=excluded.wert", name, wert)
	return err
}

// Einstellungen liest die gespeicherten Einstellungen ohne Umgebung.
func (d *DB) Einstellungen() (config.Einstellungen, error) {
	e := config.Standard()
	if s := d.Wert("einstellungen"); s != "" {
		if err := json.Unmarshal([]byte(s), &e); err != nil {
			return e, err
		}
	}
	return e, nil
}

// Speichern schreibt die Einstellungen.
func (d *DB) Speichern(e config.Einstellungen) error {
	b, err := json.Marshal(e)
	if err != nil {
		return err
	}
	return d.SetzeWert("einstellungen", string(b))
}

// Geraet ist ein angemeldetes Gerät. Pfade und Dateinamen kennt der Node nicht.
type Geraet struct {
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	System       string          `json:"system"`
	Repo         string          `json:"repo"`
	Verwaltung   bool            `json:"verwaltung"`
	Gesperrt     bool            `json:"gesperrt"`
	Eingerichtet bool            `json:"eingerichtet"`
	Gesehen      int64           `json:"gesehen"`
	Gesichert    int64           `json:"gesichert"`
	BeimPartner  int64           `json:"beim_partner"`
	Rein         int64           `json:"rein"`
	Raus         int64           `json:"raus"`
	Version      string          `json:"version"`
	Plaene       json.RawMessage `json:"plaene"`
	TokenHash    string          `json:"-"`
}

const geraetSpalten = "id,name,system,repo,verwaltung,gesperrt,eingerichtet,gesehen,gesichert,beim_partner,rein,raus,version,plaene,token_hash"

type zeile interface{ Scan(...any) error }

func scanGeraet(z zeile) (g Geraet, err error) {
	var p string
	err = z.Scan(&g.ID, &g.Name, &g.System, &g.Repo, &g.Verwaltung, &g.Gesperrt, &g.Eingerichtet, &g.Gesehen, &g.Gesichert, &g.BeimPartner, &g.Rein, &g.Raus, &g.Version, &p, &g.TokenHash)
	g.Plaene = json.RawMessage(p)
	return g, err
}

// Geraet liest ein Gerät.
func (d *DB) Geraet(ctx context.Context, id string) (Geraet, error) {
	return scanGeraet(d.QueryRowContext(ctx, "SELECT "+geraetSpalten+" FROM geraete WHERE id=?", id))
}

// Geraete liest alle Geräte.
func (d *DB) Geraete(ctx context.Context) ([]Geraet, error) {
	r, err := d.QueryContext(ctx, "SELECT "+geraetSpalten+" FROM geraete ORDER BY name")
	if err != nil {
		return nil, err
	}
	defer r.Close()
	l := []Geraet{}
	for r.Next() {
		g, err := scanGeraet(r)
		if err != nil {
			return nil, err
		}
		l = append(l, g)
	}
	return l, r.Err()
}

// Repo ist ein Repository auf dem eigenen Datenträger.
type Repo struct {
	ID         string `json:"id"`
	Art        string `json:"art"`
	Name       string `json:"name"`
	Bytes      int64  `json:"bytes"`
	Schluessel string `json:"schluessel"`
	Bestaetigt bool   `json:"bestaetigt"`
	ListeNr    int64  `json:"liste_nr"`
	Gespiegelt int64  `json:"gespiegelt"`
	Rueckstand int64  `json:"rueckstand"`
	ConfigHash string `json:"-"`
}

const repoSpalten = "id,art,name,bytes,schluessel,bestaetigt,liste_nr,gespiegelt,rueckstand,config_hash"

func scanRepo(z zeile) (r Repo, err error) {
	err = z.Scan(&r.ID, &r.Art, &r.Name, &r.Bytes, &r.Schluessel, &r.Bestaetigt, &r.ListeNr, &r.Gespiegelt, &r.Rueckstand, &r.ConfigHash)
	return r, err
}

// Repo liest ein Repository.
func (d *DB) Repo(ctx context.Context, art, id string) (Repo, error) {
	return scanRepo(d.QueryRowContext(ctx, "SELECT "+repoSpalten+" FROM repos WHERE id=? AND art=?", id, art))
}

// Repos liest alle Repositories einer Art.
func (d *DB) Repos(ctx context.Context, art string) ([]Repo, error) {
	z, err := d.QueryContext(ctx, "SELECT "+repoSpalten+" FROM repos WHERE art=? ORDER BY id", art)
	if err != nil {
		return nil, err
	}
	defer z.Close()
	l := []Repo{}
	for z.Next() {
		r, err := scanRepo(z)
		if err != nil {
			return nil, err
		}
		l = append(l, r)
	}
	return l, z.Err()
}

// Ereignis schreibt ins Protokoll. Dieselbe Meldung erscheint höchstens einmal je Stunde.
func (d *DB) Ereignis(stufe, art, text string) (neu bool) {
	jetzt := time.Now().Unix()
	var n int
	err := d.QueryRow("SELECT 1 FROM ereignisse WHERE art=? AND text=? AND zeit>? LIMIT 1", art, text, jetzt-3600).Scan(&n)
	if !errors.Is(err, sql.ErrNoRows) {
		return false
	}
	return d.Vermerke(stufe, art, text) == nil
}

// Vermerke hält eine Meldung immer im Verlauf fest, auch wenn sie sich wiederholt.
func (d *DB) Vermerke(stufe, art, text string) error {
	_, err := d.Exec("INSERT INTO ereignisse(zeit,stufe,art,text) VALUES(?,?,?,?)", time.Now().Unix(), stufe, art, text)
	return err
}
