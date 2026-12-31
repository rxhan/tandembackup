// Package vma ordnet den Datenstrom von vzdump, damit restic Gleiches wiedererkennt.
//
// Proxmox schreibt in jeden Abschnitt (rund 3,8 MB) eine zufällige Kennung und legt
// die Daten in der Reihenfolge ab, in der sie gerade gelesen wurden. Zwei Sicherungen
// derselben VM haben deshalb wenig gemeinsam. Ordnen setzt eine feste Kennung ein und
// sortiert. Das Ergebnis bleibt eine normale VMA-Datei für qmrestore und vma.
// Format: https://github.com/proxmox/pve-qemu, vma.h.
package vma

import (
	"bufio"
	"bytes"
	"crypto/md5" //nolint:gosec // vom Format vorgegeben
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math/bits"
	"slices"
)

const (
	block     = 4096
	cluster   = 16 * block
	plaetze   = 59 // Cluster je Abschnitt laut Format
	gruppe    = 58 // so viele schreibt Proxmox selbst
	kopf      = 512
	dateikopf = 12288
	geraete   = 4096 // Beginn der Geräteliste im Dateikopf
	maxKopf   = 8 * cluster
)

// Speicher begrenzt, wie viele Daten beim Sortieren gleichzeitig warten.
const Speicher = 128 << 20

type ort struct {
	geraet uint8
	nr     uint32 // Cluster / gruppe
}

type stueck struct {
	maske uint16
	da    bool
	daten []byte
}

type abschnitt struct {
	teile  [gruppe]stueck
	anzahl int
	bytes  int
}

type ordner struct {
	w       io.Writer
	kennung [16]byte
	groesse [256]uint64   // Cluster je Gerät
	da      [256][]uint64 // ein Bit je Cluster
	offen   map[ort]*abschnitt
	naechst ort
	belegt  int
	grenze  int
}

// Ordnen liest einen VMA-Strom und schreibt ihn sortiert. Unbekannte Formate gehen
// unverändert durch. Ein unvollständiger oder beschädigter Strom ist ein Fehler.
func Ordnen(w io.Writer, r io.Reader) error { return ordnen(w, r, Speicher) }

func ordnen(w io.Writer, r io.Reader, grenze int) error {
	br, bw := bufio.NewReaderSize(r, 1<<20), bufio.NewWriterSize(w, 1<<20)
	h, err := br.Peek(dateikopf)
	if err != nil && !errors.Is(err, io.EOF) {
		return err
	}
	if len(h) < dateikopf || !bytes.Equal(h[:8], []byte("VMA\x00\x00\x00\x00\x01")) {
		return durchreichen(bw, br)
	}
	n := int(binary.BigEndian.Uint32(h[56:]))
	if n < dateikopf || n > maxKopf {
		return fmt.Errorf("VMA: ungültige Kopflänge %d", n)
	}
	h, err = br.Peek(n)
	if err != nil {
		return fmt.Errorf("VMA: Kopf unvollständig: %w", err)
	}
	h = bytes.Clone(h)
	alt := [16]byte(h[8:24])
	if !pruefsumme(h, 32) {
		return errors.New("VMA: Prüfsumme des Kopfes falsch")
	}
	o := &ordner{w: bw, offen: map[ort]*abschnitt{}, grenze: grenze, naechst: ort{geraet: 1}}
	for i := 1; i < 256; i++ {
		d := h[geraete+32*i:]
		g := binary.BigEndian.Uint64(d[8:])
		if g == 0 {
			continue
		}
		if name(h, binary.BigEndian.Uint32(d)) == "vmstate" { // muss in Reihenfolge bleiben, Proxmox sichert ihn nicht
			return durchreichen(bw, br)
		}
		o.groesse[i] = (g + cluster - 1) / cluster
		if o.groesse[i] > 1<<32 {
			return errors.New("VMA: Datenträger zu groß")
		}
		o.da[i] = make([]uint64, (o.groesse[i]+63)/64)
	}
	o.kennung = md5.Sum(append([]byte("TandemBackup"), h[geraete:dateikopf]...)) //nolint:gosec // nur eine Kennung
	copy(h[8:24], o.kennung[:])
	setzePruefsumme(h, 32)
	if _, err := br.Discard(n); err != nil {
		return err
	}
	if _, err := bw.Write(h); err != nil {
		return err
	}
	if err := o.lies(br, alt); err != nil {
		return err
	}
	for len(o.offen) > 0 {
		if err := o.schreibe(o.kleinster()); err != nil {
			return err
		}
	}
	for i, l := range o.da {
		fehlt := o.groesse[i]
		for _, x := range l {
			fehlt -= uint64(bits.OnesCount64(x)) //nolint:gosec // nie negativ
		}
		if fehlt > 0 {
			return fmt.Errorf("VMA: unvollständig, bei Datenträger %d fehlen %d Blöcke", i, fehlt)
		}
	}
	return bw.Flush()
}

func durchreichen(w *bufio.Writer, r io.Reader) error {
	if _, err := io.Copy(w, r); err != nil {
		return err
	}
	return w.Flush()
}

func name(h []byte, p uint32) string {
	a := uint64(binary.BigEndian.Uint32(h[48:])) + uint64(p)
	if p == 0 || a+2 > uint64(len(h)) {
		return ""
	}
	n := uint64(h[a]) | uint64(h[a+1])<<8
	if a+2+n > uint64(len(h)) {
		return ""
	}
	return string(bytes.TrimRight(h[a+2:a+2+n], "\x00"))
}

func (o *ordner) lies(r io.Reader, kennung [16]byte) error {
	k := make([]byte, kopf)
	for {
		if _, err := io.ReadFull(r, k); errors.Is(err, io.EOF) {
			return nil
		} else if err != nil {
			return fmt.Errorf("VMA: Abschnitt unvollständig: %w", err)
		}
		if string(k[:4]) != "VMAE" || [16]byte(k[8:24]) != kennung || !pruefsumme(k, 24) {
			return errors.New("VMA: Abschnitt beschädigt")
		}
		bloecke := int(binary.BigEndian.Uint16(k[6:]))
		for i := range plaetze {
			b := binary.BigEndian.Uint64(k[40+8*i:])
			if b == 0 {
				continue
			}
			g, nr, m := uint8(b>>32), uint32(b), uint16(b>>48) //nolint:gosec // Bitfelder
			if uint64(nr) >= o.groesse[g] || o.da[g][nr/64]>>(nr%64)&1 == 1 {
				return errors.New("VMA: Block doppelt oder außerhalb des Datenträgers")
			}
			o.da[g][nr/64] |= 1 << (nr % 64)
			n := bits.OnesCount16(m)
			if bloecke -= n; bloecke < 0 {
				return errors.New("VMA: Abschnitt widersprüchlich")
			}
			d := make([]byte, n*block)
			if _, err := io.ReadFull(r, d); err != nil {
				return fmt.Errorf("VMA: Daten unvollständig: %w", err)
			}
			if err := o.nimm(g, nr, stueck{m, true, d}); err != nil {
				return err
			}
		}
		if bloecke != 0 {
			return errors.New("VMA: Abschnitt widersprüchlich")
		}
	}
}

func (o *ordner) nimm(g uint8, nr uint32, s stueck) error {
	k := ort{g, nr / gruppe}
	a := o.offen[k]
	if a == nil {
		a = &abschnitt{}
		o.offen[k] = a
	}
	a.teile[nr%gruppe] = s
	a.anzahl++
	a.bytes += len(s.daten)
	o.belegt += len(s.daten) + 128
	for { // alles schreiben, was der Reihe nach vollständig ist
		for o.naechst.geraet < 255 && uint64(o.naechst.nr)*gruppe >= o.groesse[o.naechst.geraet] {
			o.naechst = ort{geraet: o.naechst.geraet + 1}
		}
		v := o.offen[o.naechst]
		if v == nil || !o.voll(o.naechst, v) {
			break
		}
		if err := o.schreibe(o.naechst); err != nil {
			return err
		}
		o.naechst.nr++
	}
	// Eine arbeitende VM liefert einzelne Blöcke weit voraus. Reicht der Speicher
	// nicht, gehen zuerst die entferntesten als eigener Abschnitt hinaus.
	for o.belegt > o.grenze && len(o.offen) > 0 {
		var fern ort
		for k := range o.offen {
			if vergleiche(k, fern) > 0 {
				fern = k
			}
		}
		if err := o.schreibe(fern); err != nil {
			return err
		}
	}
	return nil
}

// voll heißt: Für diesen Abschnitt kommt nichts mehr.
func (o *ordner) voll(k ort, a *abschnitt) bool {
	if a.anzahl == gruppe {
		return true
	}
	von := uint64(k.nr) * gruppe
	for i := von; i < min(von+gruppe, o.groesse[k.geraet]); i++ {
		if o.da[k.geraet][i/64]>>(i%64)&1 == 0 {
			return false
		}
	}
	return true
}

func vergleiche(a, b ort) int {
	if a.geraet != b.geraet {
		return int(a.geraet) - int(b.geraet)
	}
	switch {
	case a.nr < b.nr:
		return -1
	case a.nr > b.nr:
		return 1
	}
	return 0
}

func (o *ordner) kleinster() ort {
	l := make([]ort, 0, len(o.offen))
	for k := range o.offen {
		l = append(l, k)
	}
	return slices.MinFunc(l, vergleiche)
}

func (o *ordner) schreibe(k ort) error {
	a := o.offen[k]
	delete(o.offen, k)
	o.belegt -= a.bytes + 128*a.anzahl
	h := make([]byte, kopf)
	copy(h, "VMAE")
	binary.BigEndian.PutUint16(h[6:], uint16(a.bytes/block)) //nolint:gosec // höchstens 928
	copy(h[8:], o.kennung[:])
	n := 0
	for i, s := range a.teile {
		if s.da {
			nr := uint64(k.nr)*gruppe + uint64(i) //nolint:gosec // i < 58
			binary.BigEndian.PutUint64(h[40+8*n:], uint64(s.maske)<<48|uint64(k.geraet)<<32|nr)
			n++
		}
	}
	setzePruefsumme(h, 24)
	if _, err := o.w.Write(h); err != nil {
		return err
	}
	for _, s := range a.teile {
		if _, err := o.w.Write(s.daten); err != nil {
			return err
		}
	}
	return nil
}

func setzePruefsumme(b []byte, stelle int) {
	clear(b[stelle : stelle+16])
	s := md5.Sum(b) //nolint:gosec // vom Format vorgegeben
	copy(b[stelle:], s[:])
}

func pruefsumme(b []byte, stelle int) bool {
	c := bytes.Clone(b)
	setzePruefsumme(c, stelle)
	return bytes.Equal(b, c)
}
