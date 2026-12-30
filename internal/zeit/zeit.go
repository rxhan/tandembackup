// Package zeit wartet auf eine verlässliche Systemzeit. Ein Raspberry Pi ohne
// Batterieuhr startet sonst mit falschem Datum.
package zeit

import (
	"context"
	"errors"
	"time"

	"golang.org/x/sys/unix"
)

// ErrUnbekannt heißt: Der Host verrät nicht, ob die Uhr abgeglichen ist.
var ErrUnbekannt = errors.New("Abgleich der Uhr ist nicht feststellbar")

// Abgeglichen fragt den Kernel, ob ein Zeitdienst die Uhr abgeglichen hat.
func Abgeglichen() (bool, error) {
	var t unix.Timex
	zustand, err := unix.Adjtimex(&t)
	if err != nil {
		return false, ErrUnbekannt
	}
	return zustand != unix.TIME_ERROR && t.Status&unix.STA_UNSYNC == 0, nil
}

// Warten kehrt zurück, sobald die Uhr abgeglichen ist, spätestens nach max.
func Warten(ctx context.Context, max time.Duration) bool {
	ende := time.Now().Add(max)
	for {
		ok, err := Abgeglichen()
		if ok {
			return true
		}
		if err != nil || time.Now().After(ende) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(2 * time.Second):
		}
	}
}
