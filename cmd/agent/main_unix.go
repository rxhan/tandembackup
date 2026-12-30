//go:build !windows

package main

import (
	"errors"
	"net/http"
)

func systemBefehl([]string) error  { return errors.New(hilfe) }
func ohneBefehl() error            { return errors.New(hilfe) }
func anmelden(*http.Request) error { return nil } // den Socket öffnet nur root
func oberflaeche() http.Handler    { return http.NotFoundHandler() }
