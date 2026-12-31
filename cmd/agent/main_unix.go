//go:build !windows

package main

import "errors"

func systemBefehl(arg []string) error { return unbekannt(arg[0]) }
func ohneBefehl() error               { return errors.New(hilfe) }
