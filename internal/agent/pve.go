package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"

	"tandembackup/internal/protokoll"
	"tandembackup/internal/vma"
)

// Gast ist eine VM oder ein Container auf dem Proxmox-Host.
type Gast struct {
	ID     string `json:"id"`
	Typ    string `json:"typ"` // qemu oder lxc
	Name   string `json:"name"`
	Status string `json:"status"`
}

// Befehle als Variablen, damit Tests ohne Proxmox laufen.
var pveshBefehl, vzdumpBefehl, qmrestoreBefehl, pctBefehl = "pvesh", "vzdump", "qmrestore", "pct"

var pveDateien = []string{"/etc/pve", "/etc/network/interfaces", "/etc/network/interfaces.d", "/etc/hosts", "/etc/hostname", "/etc/fstab", "/etc/apt", "/etc/modprobe.d", "/etc/modules", "/etc/default/grub", "/etc/kernel/cmdline", "/etc/vzdump.conf", "/etc/cron.d", "/etc/ssh", "/root"}

// IstPVE erkennt einen Proxmox-Host.
func IstPVE() bool { _, err := exec.LookPath(pveshBefehl); return err == nil }

// Gaeste listet die VMs und Container dieses Hosts.
func Gaeste(ctx context.Context) ([]Gast, error) {
	node, err := os.Hostname()
	if err != nil {
		return nil, err
	}
	b, err := exec.CommandContext(ctx, pveshBefehl, "get", "/cluster/resources", "--type", "vm", "--output-format", "json").Output() //nolint:gosec
	if err != nil {
		return nil, fmt.Errorf("VMs nicht lesbar: %w", err)
	}
	var l []struct {
		VMID               int64
		Type, Name, Status string
		Node               string
		Template           int
	}
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, err
	}
	var out []Gast
	for _, x := range l {
		if x.Node == node && (x.Type == "qemu" || x.Type == "lxc") {
			out = append(out, Gast{fmt.Sprint(x.VMID), x.Type, x.Name, x.Status})
		}
	}
	return out, nil
}

func pveDatei(typ, id string) string {
	if typ == "qemu" {
		return "vzdump-qemu-" + id + ".vma"
	}
	return "vzdump-lxc-" + id + ".tar"
}

// sicherePVE streamt jede VM unkomprimiert in restic und sichert danach die
// Host-Konfiguration. Ein Fehler bei einer VM hält die anderen nicht auf.
func (a *Agent) sicherePVE(ctx context.Context, p Plan, b *protokoll.Bericht) error {
	l, err := Gaeste(ctx)
	if err != nil {
		return resticFehler{"vm", err.Error()}
	}
	var fehl []string
	for _, g := range l {
		if len(p.Gaeste) > 0 && !slices.Contains(p.Gaeste, g.ID) {
			continue
		}
		a.anteil(0, g.Typ+" "+g.ID+" "+g.Name)
		arg := []string{"--tag", "gast:" + g.ID, "--stdin-filename", pveDatei(g.Typ, g.ID), "--stdin-from-command", "--"}
		if g.Typ == "qemu" { // Der Agent ruft sich selbst als Filter auf, siehe VMAStrom.
			ich, err := os.Executable()
			if err != nil {
				return err
			}
			arg = append(arg, ich, "vma-strom")
		}
		teil := protokoll.Bericht{Art: protokoll.Sicherung, Start: time.Now().Unix()}
		err := a.backup(ctx, &teil, p.Name, append(arg, vzdumpBefehl, g.ID, "--stdout", "--mode", "snapshot", "--compress", "0", "--quiet", "1"))
		teil.Ende = time.Now().Unix()
		b.Gelesen, b.Neu, b.Gepackt = b.Gelesen+teil.Gelesen, b.Neu+teil.Neu, b.Gepackt+teil.Gepackt
		if err != nil {
			if codeVon(err) == "platte_voll" { // alles Weitere würde nur neue Reste hochladen
				return err
			}
			fehl = append(fehl, g.ID+": "+err.Error())
			continue
		}
		a.notiz(true, fmt.Sprintf("VM oder Container %s „%s“ gesichert: %s", g.ID, g.Name, teil.Kennzahlen()))
	}
	host := p
	host.Pfade = nil
	for _, x := range pveDateien {
		if _, err := os.Stat(x); err == nil {
			host.Pfade = append(host.Pfade, x)
		}
	}
	if err := a.sichereDateien(ctx, host, b); codeVon(err) == "platte_voll" {
		return err
	} else if err != nil && codeVon(err) != "unvollstaendig" {
		fehl = append(fehl, "Host-Konfiguration: "+err.Error())
	}
	if len(fehl) > 0 {
		return resticFehler{"vm", strings.Join(fehl, "; ")}
	}
	return nil
}

// VMAStrom führt vzdump aus und schreibt dessen Ausgabe geordnet weiter, damit
// restic unveränderte Teile der VM wiedererkennt. Jeder Fehler muss zum Aufrufer:
// Nur dann legt restic keinen halben Snapshot an.
func VMAStrom(ctx context.Context, w io.Writer, arg []string) error {
	if len(arg) == 0 {
		return errors.New("Befehl fehlt")
	}
	ctx, halt := context.WithCancel(ctx)
	defer halt()
	c := exec.CommandContext(ctx, arg[0], arg[1:]...) //nolint:gosec // Aufruf durch den eigenen Dienst
	c.Cancel = func() error { return beende(c.Process) }
	c.WaitDelay = 30 * time.Second
	c.Stderr = os.Stderr
	p, err := c.StdoutPipe()
	if err != nil {
		return err
	}
	if err := c.Start(); err != nil {
		return err
	}
	err = vma.Ordnen(w, p)
	if err != nil {
		halt()
	}
	if e := c.Wait(); err == nil && e != nil {
		return fmt.Errorf("vzdump: %w", e)
	}
	return err
}

// PVEAuftrag beschreibt die Wiederherstellung einer VM unter neuer ID.
type PVEAuftrag struct {
	Snapshot string `json:"snapshot"`
	Quelle   quelle `json:"quelle"`
	NeueID   string `json:"neue_id"`
	Storage  string `json:"storage"`
}

// StellePVEWieder leitet den Datenstrom aus restic an qmrestore oder pct weiter.
// Eine vorhandene ID wird nie überschrieben.
func (a *Agent) StellePVEWieder(ctx context.Context, w PVEAuftrag) error {
	if !snapRE.MatchString(w.Snapshot) || !gastRE.MatchString(w.NeueID) || !planRE.MatchString(w.Storage) || w.Quelle != eigener && w.Quelle != partner {
		return errors.New("Bitte Snapshot, neue VM-ID und Speicher angeben")
	}
	l, err := Gaeste(ctx)
	if err != nil {
		return err
	}
	if slices.ContainsFunc(l, func(g Gast) bool { return g.ID == w.NeueID }) {
		return fmt.Errorf("Die ID %s ist schon vergeben. Bitte eine freie wählen.", w.NeueID)
	}
	snaps, err := a.Snapshots(ctx, w.Quelle)
	if err != nil {
		return err
	}
	i := slices.IndexFunc(snaps, func(s Snapshot) bool { return strings.HasPrefix(s.ID, w.Snapshot) })
	if i < 0 || len(snaps[i].Paths) != 1 || !strings.Contains(snaps[i].Paths[0], "vzdump-") {
		return errors.New("Dieser Snapshot enthält keine VM")
	}
	datei := snaps[i].Paths[0][strings.LastIndex(snaps[i].Paths[0], "vzdump-"):]
	ziel := exec.CommandContext(ctx, qmrestoreBefehl, "-", w.NeueID, "--storage", w.Storage, "--unique", "1") //nolint:gosec // geprüfte Werte
	if strings.HasPrefix(datei, "vzdump-lxc-") {
		ziel = exec.CommandContext(ctx, pctBefehl, "restore", w.NeueID, "-", "--storage", w.Storage, "--unique", "1") //nolint:gosec // geprüfte Werte
	}
	a.arbeit.Lock()
	defer a.arbeit.Unlock()
	a.setzeLauf(Lauf{Aktiv: true, Was: "Wiederherstellung von " + datei, Beginn: time.Now().Unix()})
	defer a.setzeLauf(Lauf{})
	a.notiz(true, "Wiederherstellung von "+datei+" als "+w.NeueID+" begonnen, Quelle: "+w.Quelle.name())
	b := protokoll.Bericht{Art: protokoll.Wiederherstellung, Partner: w.Quelle == partner, Start: time.Now().Unix()}
	q := a.befehl(ctx, w.Quelle, "dump", "--no-lock", snaps[i].ID, "/"+datei)
	var f1, f2 grenzPuffer
	q.Stderr, ziel.Stderr, ziel.Stdout = &f1, &f2, &f2
	strom, err := q.StdoutPipe()
	if err != nil {
		return err
	}
	ziel.Stdin = strom
	if err := ziel.Start(); err != nil {
		_ = strom.Close()
		return a.wiederhergestellt(ctx, b, "Wiederherstellung von "+datei+" als "+w.NeueID, err)
	}
	e1 := q.Start()
	_ = strom.Close() // sonst wartet restic ewig, wenn Proxmox vorzeitig abbricht
	e2 := ziel.Wait()
	if e1 == nil {
		e1 = a.deute(q.Wait(), &f1)
	}
	if e2 != nil {
		e1 = nil // Folgefehler: restic verliert nur seinen Abnehmer
		e2 = fmt.Errorf("Proxmox meldet: %s", strings.TrimSpace(f2.String()))
	}
	return a.wiederhergestellt(ctx, b, "Wiederherstellung von "+datei+" als "+w.NeueID, errors.Join(e1, e2))
}
