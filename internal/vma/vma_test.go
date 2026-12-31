package vma

import (
	"bytes"
	"crypto/rand"
	"encoding/binary"
	"io"
	mrand "math/rand/v2"
	"testing"
)

// erzeuge schreibt wie Proxmox: zufällige Kennung, Cluster leicht durcheinander,
// einzelne weit voraus.
func erzeuge(platten [][]byte, saat uint64, name string) []byte {
	z := mrand.New(mrand.NewPCG(saat, 1)) //nolint:gosec // Test
	h := make([]byte, dateikopf+64)
	copy(h, "VMA\x00\x00\x00\x00\x01")
	_, _ = rand.Read(h[8:24])
	id := bytes.Clone(h[8:24])
	binary.BigEndian.PutUint64(h[24:], saat)
	binary.BigEndian.PutUint32(h[48:], dateikopf)
	binary.BigEndian.PutUint32(h[52:], 64)
	binary.BigEndian.PutUint32(h[56:], uint32(len(h))) //nolint:gosec // klein
	h[dateikopf+1] = byte(len(name) + 1)               //nolint:gosec // kurzer Name
	copy(h[dateikopf+3:], name)
	var aus bytes.Buffer
	type c struct{ g, nr int }
	var l []c
	for g, p := range platten {
		binary.BigEndian.PutUint32(h[geraete+32*(g+1):], 1)
		binary.BigEndian.PutUint64(h[geraete+32*(g+1)+8:], uint64(len(p)))
		von := len(l)
		for i := 0; i*cluster < len(p); i++ {
			l = append(l, c{g, i})
		}
		t := l[von:]
		for i := range t {
			j := min(i+z.IntN(16), len(t)-1)
			t[i], t[j] = t[j], t[i]
		}
		for range len(t) / 200 {
			i, j := z.IntN(len(t)), z.IntN(len(t))
			t[i], t[j] = t[j], t[i]
		}
	}
	setzePruefsumme(h, 32)
	aus.Write(h)
	for len(l) > 0 {
		k, daten := make([]byte, kopf), []byte{}
		copy(k, "VMAE")
		copy(k[8:], id)
		n := min(gruppe, len(l))
		for i, x := range l[:n] {
			var m uint16
			p := platten[x.g]
			for b := range 16 {
				von := x.nr*cluster + b*block
				if von >= len(p) {
					break
				}
				s := make([]byte, block)
				copy(s, p[von:])
				if !bytes.Equal(s, make([]byte, block)) {
					m |= 1 << b
					daten = append(daten, s...)
				}
			}
			binary.BigEndian.PutUint64(k[40+8*i:], uint64(m)<<48|uint64(x.g+1)<<32|uint64(x.nr)) //nolint:gosec // klein
		}
		binary.BigEndian.PutUint16(k[6:], uint16(len(daten)/block)) //nolint:gosec // klein
		setzePruefsumme(k, 24)
		aus.Write(k)
		aus.Write(daten)
		l = l[n:]
	}
	return aus.Bytes()
}

// lade stellt die Datenträger unabhängig von Ordnen wieder her.
func lade(t *testing.T, b []byte, platten [][]byte) [][]byte {
	t.Helper()
	if !pruefsumme(b[:dateikopf+64], 32) {
		t.Fatal("Kopf")
	}
	id := b[8:24]
	var aus [][]byte
	da := map[uint64]bool{}
	for _, p := range platten {
		aus = append(aus, make([]byte, (len(p)+cluster-1)/cluster*cluster))
	}
	for b = b[dateikopf+64:]; len(b) > 0; {
		if string(b[:4]) != "VMAE" || !bytes.Equal(b[8:24], id) || !pruefsumme(b[:kopf], 24) {
			t.Fatal("Abschnitt")
		}
		pos, soll := kopf, kopf+block*int(binary.BigEndian.Uint16(b[6:]))
		for i := range plaetze {
			x := binary.BigEndian.Uint64(b[40+8*i:])
			if x == 0 {
				continue
			}
			if da[x&0xffffffffff] {
				t.Fatal("doppelt")
			}
			da[x&0xffffffffff] = true
			for j := range 16 {
				if x>>(48+j)&1 == 1 {
					copy(aus[int(x>>32&0xff)-1][int(x&0xffffffff)*cluster+j*block:], b[pos:pos+block]) //nolint:gosec // klein
					pos += block
				}
			}
		}
		if pos != soll {
			t.Fatal("Länge")
		}
		b = b[pos:]
	}
	for i, p := range platten {
		if len(da) == 0 {
			t.Fatal("leer")
		}
		aus[i] = aus[i][:len(p)]
	}
	return aus
}

func platten() [][]byte {
	a, b := make([]byte, 60<<20), make([]byte, 5<<20+3*block)
	_, _ = rand.Read(a[:30<<20])
	_, _ = rand.Read(a[40<<20 : 45<<20])
	_, _ = rand.Read(b)
	clear(a[7<<20 : 7<<20+5*block])
	return [][]byte{a, b}
}

func ordne(t *testing.T, b []byte, grenze int) []byte {
	t.Helper()
	var w bytes.Buffer
	if err := ordnen(&w, bytes.NewReader(b), grenze); err != nil {
		t.Fatal(err)
	}
	return w.Bytes()
}

func TestOrdnen(t *testing.T) {
	p := platten()
	eins, zwei := erzeuge(p, 1, "drive-scsi0"), erzeuge(p, 2, "drive-scsi0")
	for _, grenze := range []int{Speicher, 6 << 20, 1} {
		a := ordne(t, eins, grenze)
		for i, x := range lade(t, a, p) {
			if !bytes.Equal(x, p[i]) {
				t.Fatal("Inhalt verändert, Grenze", grenze, "Platte", i)
			}
		}
		if grenze == Speicher && !bytes.Equal(a[dateikopf+64:], ordne(t, zwei, grenze)[dateikopf+64:]) {
			t.Error("zwei Sicherungen derselben VM sind nicht gleich")
		}
	}
}

func TestOrdnenFehler(t *testing.T) {
	b := erzeuge(platten(), 1, "drive-scsi0")
	kaputt := bytes.Clone(b)
	kaputt[dateikopf+64+50] ^= 1
	mitte := dateikopf + 64 // erster Abschnitt fehlt ganz
	mitte += kopf + block*int(binary.BigEndian.Uint16(b[mitte+6:]))
	for name, x := range map[string][]byte{
		"mitten im Abschnitt zu Ende": b[:len(b)-1000],
		"Abschnitt beschädigt":        kaputt,
		"Abschnitt fehlt":             append(bytes.Clone(b[:dateikopf+64]), b[mitte:]...),
		"nur der Kopf":                b[:dateikopf+64],
		"Kopf abgeschnitten":          b[:dateikopf+10],
		"Kopf beschädigt":             append(append(bytes.Clone(b[:30]), b[30]^1), b[31:]...),
	} {
		if err := Ordnen(io.Discard, bytes.NewReader(x)); err == nil {
			t.Error(name, "nicht erkannt")
		}
	}
}

func TestUnbekanntesUnveraendert(t *testing.T) {
	v2 := erzeuge(platten(), 1, "drive-scsi0")
	v2[7] = 2
	for name, x := range map[string][]byte{"leer": nil, "kurz": []byte("abc"), "tar": bytes.Repeat([]byte("ustar"), 9999), "neue Version": v2, "vmstate": erzeuge(platten(), 1, "vmstate")} {
		if !bytes.Equal(ordne(t, x, Speicher), x) {
			t.Error(name, "verändert")
		}
	}
}
