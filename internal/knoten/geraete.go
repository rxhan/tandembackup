package knoten

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"regexp"
	"strings"
	"time"

	"tandembackup/internal/config"
	"tandembackup/internal/db"
	"tandembackup/internal/lager"
	"tandembackup/internal/protokoll"
)

const codeGueltig = 15 * time.Minute

// neuerCode erzeugt einen kurzen, einmal gültigen Kopplungscode.
func (k *Knoten) neuerCode(eigenes bool) (string, error) {
	const zeichen = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789" // ohne 0/O/1/I
	roh := zufall()
	b := make([]byte, 0, 11)
	for i := range 10 {
		n := 0
		for _, c := range roh[i*4 : i*4+4] {
			n = n*16 + strings.IndexRune("0123456789abcdef", c)
		}
		if i == 5 {
			b = append(b, '-')
		}
		b = append(b, zeichen[n%len(zeichen)])
	}
	_, _ = k.DB.Exec("DELETE FROM codes WHERE ablauf<?", time.Now().Unix())
	_, err := k.DB.Exec("INSERT INTO codes VALUES(?,?,?)", hash(string(b)), eigenes, time.Now().Add(codeGueltig).Unix())
	return string(b), err
}

func liesJSON(w http.ResponseWriter, r *http.Request, v any) bool {
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(v); err != nil {
		fehler(w, http.StatusBadRequest, "Ungültige Anfrage")
		return false
	}
	return true
}

func sendeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// koppeln meldet ein Gerät mit einem Einmalcode an.
func (k *Knoten) koppeln(w http.ResponseWriter, r *http.Request) {
	if !k.versuche.erlaubt(absender(r)) {
		fehler(w, http.StatusTooManyRequests, "Zu viele Versuche. Bitte eine Minute warten.")
		return
	}
	var in protokoll.Kopplung
	if !liesJSON(w, r, &in) {
		return
	}
	if err := config.Anzeigename(in.Name); err != nil {
		fehler(w, http.StatusBadRequest, err.Error())
		return
	}
	switch in.System {
	case "linux", "windows", "proxmox":
	default:
		fehler(w, http.StatusBadRequest, "Unbekanntes System")
		return
	}
	a, err := k.geraetAnlegen(r.Context(), strings.ToUpper(strings.TrimSpace(in.Code)), in.Name, in.System)
	if err != nil {
		fehler(w, http.StatusForbidden, err.Error())
		return
	}
	k.versuche.ok(absender(r))
	sendeJSON(w, a)
}

func (k *Knoten) geraetAnlegen(ctx context.Context, code, name, system string) (protokoll.Zugang, error) {
	var a protokoll.Zugang
	tx, err := k.DB.BeginTx(ctx, nil)
	if err != nil {
		return a, err
	}
	defer func() { _ = tx.Rollback() }()
	var eigenes bool
	if code != "" {
		if tx.QueryRow("DELETE FROM codes WHERE hash=? AND ablauf>=? RETURNING eigenes_repo", hash(code), time.Now().Unix()).Scan(&eigenes) != nil {
			return a, errors.New("Der Kopplungscode ist falsch, abgelaufen oder schon benutzt. Bitte in der Weboberfläche einen neuen erzeugen.")
		}
	} else {
		eigenes = true // Android wird direkt in der Oberfläche angelegt
	}
	if !eigenes {
		_ = tx.QueryRow("SELECT id FROM repos WHERE art='eigene' AND name='gemeinsam'").Scan(&a.Repo)
	}
	if a.Repo == "" {
		a.Repo = zufall()[:16]
		n := "gemeinsam"
		if eigenes {
			n = name
		}
		if _, err := tx.Exec("INSERT INTO repos(id,art,name) VALUES(?,?,?)", a.Repo, db.Eigene, n); err != nil {
			return a, err
		}
	}
	a.ID, a.Token, a.Gemeinsam = zufall()[:16], zufall(), !eigenes
	// Bei eigenem Repository kann nur das Gerät selbst aufräumen.
	verwaltung := eigenes && system != "android"
	if _, err := tx.Exec("INSERT INTO geraete(id,name,system,token_hash,repo,verwaltung,erstellt) VALUES(?,?,?,?,?,?,?)",
		a.ID, name, system, hash(a.Token), a.Repo, verwaltung, time.Now().Unix()); err != nil {
		return a, err
	}
	if err := tx.Commit(); err != nil {
		return a, err
	}
	k.vermerk("info", "geraet", "Gerät „"+name+"“ angemeldet")
	return a, nil
}

// melden ist der regelmäßige Kontakt eines Agents. Die Antwort enthält nur
// Aufträge aus einer festen Liste.
func (k *Knoten) melden(w http.ResponseWriter, r *http.Request) {
	g, err := k.geraetVon(r)
	if err != nil {
		verweigern(w, err)
		return
	}
	var in protokoll.Meldung
	if !liesJSON(w, r, &in) {
		return
	}
	if len(in.Plaene) > 50 || len(in.Version) > 40 {
		fehler(w, http.StatusBadRequest, "ungültig")
		return
	}
	for _, p := range in.Plaene {
		if config.Anzeigename(p.Name) != nil {
			fehler(w, http.StatusBadRequest, "ungültiger Planname")
			return
		}
	}
	if in.Plaene == nil {
		in.Plaene = []protokoll.Plan{}
	}
	pl, _ := json.Marshal(in.Plaene)
	_, _ = k.DB.Exec("UPDATE geraete SET gesehen=?, version=?, plaene=?, eingerichtet=? WHERE id=?", time.Now().Unix(), in.Version, string(pl), in.Eingerichtet, g.ID)
	if g.Version != "" && in.Version != g.Version {
		k.vermerk("info", "geraet", "Agent auf „"+g.Name+"“ aktualisiert: "+g.Version+" → "+in.Version)
	}
	if g.Verwaltung && len(in.Schluessel) == 44 {
		_, _ = k.DB.Exec("UPDATE repos SET schluessel=? WHERE id=? AND art='eigene'", in.Schluessel, g.Repo)
	}
	e := k.E()
	a := protokoll.Antwort{Verwaltung: g.Verwaltung, Aufbewahrung: e.Aufbewahrung, Hostname: e.Hostname, Adressen: k.lanAdressen(), Auftraege: []protokoll.Auftrag{}, AgentVersion: agentVersion()}
	z, err := k.DB.Query("UPDATE auftraege SET geholt=? WHERE geraet=? AND geholt=0 RETURNING id,art", time.Now().Unix(), g.ID)
	if err == nil {
		for z.Next() {
			var x protokoll.Auftrag
			if z.Scan(&x.ID, &x.Art) == nil {
				a.Auftraege = append(a.Auftraege, x)
			}
		}
		_ = z.Close()
	}
	sendeJSON(w, a)
}

var codeRE = regexp.MustCompile(`^[a-z0-9_]{0,40}$`)

func (k *Knoten) bericht(w http.ResponseWriter, r *http.Request) {
	g, err := k.geraetVon(r)
	if err != nil {
		verweigern(w, err)
		return
	}
	var b protokoll.Bericht
	if !liesJSON(w, r, &b) {
		return
	}
	// Nur feste Codes: So gelangen keine Pfade oder Dateinamen auf den Node.
	if !codeRE.MatchString(b.Code) || !protokoll.GueltigerBericht(b.Art) || b.Plan != "" && config.Anzeigename(b.Plan) != nil {
		fehler(w, http.StatusBadRequest, "ungültig")
		return
	}
	_, err = k.DB.Exec("INSERT INTO berichte(geraet,art,plan,ok,code,start,ende,gelesen,neu,gepackt) VALUES(?,?,?,?,?,?,?,?,?,?)",
		g.ID, b.Art, b.Plan, b.OK, b.Code, b.Start, b.Ende, b.Gelesen, b.Neu, b.Gepackt)
	if err != nil {
		fehler(w, http.StatusInternalServerError, "Fehler")
		return
	}
	name := map[string]string{protokoll.Sicherung: "Sicherung", protokoll.Pruefung: "Prüfung des Repositorys", protokoll.Wartung: "Aufräumen", protokoll.TestRestore: "Test-Wiederherstellung", protokoll.Wiederherstellung: "Wiederherstellung vom eigenen Node"}[b.Art]
	if b.Partner && b.Art == protokoll.Wiederherstellung {
		name = "Wiederherstellung aus der Kopie beim Partner"
	}
	if b.Plan != "" {
		name += " „" + b.Plan + "“"
	}
	if b.OK {
		_ = k.DB.SetzeWert("ok_"+b.Art+"_"+g.Repo, jetztText())
		k.vermerk("info", b.Art, name+" auf „"+g.Name+"“ erfolgreich: "+b.Kennzahlen())
		return
	}
	text := name + " auf „" + g.Name + "“ fehlgeschlagen: " + protokoll.Klartext(b.Code)
	// Eine Wiederherstellung startet jemand am Gerät und sieht den Fehler dort selbst.
	if b.Art == protokoll.Wiederherstellung || !k.ereignis("fehler", b.Art, text) { // keine zweite Benachrichtigung, aber jeder Fehlschlag im Verlauf
		k.vermerk("fehler", b.Art, text)
	}
}

func (k *Knoten) agentWartung(w http.ResponseWriter, r *http.Request) {
	g, err := k.geraetVon(r)
	if err != nil {
		verweigern(w, err)
		return
	}
	if !g.Verwaltung {
		fehler(w, http.StatusForbidden, "Nur das Verwaltungsgerät darf aufräumen")
		return
	}
	switch r.PathValue("schritt") {
	case "beginnen":
		token, err := k.fensterOeffnen(r.Context(), g)
		if err != nil {
			fehler(w, http.StatusConflict, err.Error())
			return
		}
		sendeJSON(w, protokoll.Fenster{Token: token})
	case "beenden":
		var in protokoll.WartungEnde
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 256<<20)).Decode(&in); err != nil {
			fehler(w, http.StatusBadRequest, "ungültig")
			return
		}
		if in.Liste != nil {
			repo, err := k.DB.Repo(r.Context(), db.Eigene, g.Repo)
			if err == nil {
				_, err = in.Liste.Pruefen(repo.Schluessel, g.Repo, 0)
			}
			if err != nil {
				fehler(w, http.StatusBadRequest, "Löschliste ungültig")
				return
			}
		}
		if err := k.fensterSchliessen(g, in.Liste); err != nil {
			fehler(w, http.StatusConflict, err.Error())
		}
	default:
		fehler(w, http.StatusNotFound, "unbekannt")
	}
}

// snapshotZeiten liefert dem Verwaltungsgerät, wann der Node jeden Snapshot
// empfangen hat. Damit erkennt es Snapshots mit falschem Datum.
func (k *Knoten) snapshotZeiten(w http.ResponseWriter, r *http.Request) {
	g, err := k.geraetVon(r)
	if err != nil {
		verweigern(w, err)
		return
	}
	z, err := k.DB.Query("SELECT id,zeit FROM snapshots WHERE repo=?", g.Repo)
	if err != nil {
		fehler(w, http.StatusInternalServerError, "Fehler")
		return
	}
	defer z.Close()
	m := map[string]int64{}
	for z.Next() {
		var id string
		var t int64
		if z.Scan(&id, &t) == nil {
			m[id] = t
		}
	}
	sendeJSON(w, m)
}

// lanAdressen nennt die IPv4-Adressen im Heimnetz.
func (k *Knoten) lanAdressen() (l []string) {
	i, err := net.InterfaceByName(k.LanIf)
	if err != nil {
		return nil
	}
	a, _ := i.Addrs()
	for _, x := range a {
		if n, ok := x.(*net.IPNet); ok && n.IP.To4() != nil {
			l = append(l, n.IP.String())
		}
	}
	return l
}

// agentBereit sagt vor einer Sicherung, ob der Datenträger da ist und Platz hat.
func (k *Knoten) agentBereit(w http.ResponseWriter, r *http.Request) {
	if _, err := k.geraetVon(r); err != nil {
		verweigern(w, err)
		return
	}
	b := protokoll.Bereit{}
	if err := k.L.Bereit(); err != nil {
		b.Code = "platte_fehlt"
		k.ereignis("fehler", "speicher", err.Error()+".")
	} else if k.L.Frei() <= 0 {
		b.Code = "platte_voll"
		k.ereignis("fehler", "speicher", lager.ErrVoll.Error()+".")
	}
	sendeJSON(w, b)
}
