package dnsprov

import (
	"net/netip"
	"time"
)

// Waechter hält die zuletzt gemeldete Adresse fest, damit IONOS bei
// verzögerter Übernahme nicht ständig neu angefragt wird.
type Waechter struct {
	gemeldet netip.Addr
	wann     time.Time
}

// Melden entscheidet, ob ein DynDNS-Update nötig ist.
func (w *Waechter) Melden(eigene netip.Addr, imDNS []netip.Addr, dnsErr error, jetzt time.Time) bool {
	if dnsErr == nil && len(imDNS) == 1 && imDNS[0] == eigene {
		return false
	}
	if dnsErr != nil && w.gemeldet == eigene {
		return false
	}
	return w.gemeldet != eigene || jetzt.Sub(w.wann) >= 3*time.Minute
}

// Gemeldet merkt sich ein erfolgreiches Update.
func (w *Waechter) Gemeldet(a netip.Addr, jetzt time.Time) { w.gemeldet, w.wann = a, jetzt }
