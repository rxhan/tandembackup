//go:build !windows

package main

import "errors"

func systemBefehl([]string) error { return errors.New(hilfe) }
func ohneBefehl() error           { return errors.New(hilfe) }
func zeigeBrowser(string) error   { return nil }
func mehrRechte() bool            { return false }
func zeigeFehler(error)           {}
