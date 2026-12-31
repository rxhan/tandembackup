// agent sichert dieses Gerät. Er baut Verbindungen nur selbst auf.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"tandembackup/internal/agent"
)

// version setzt der Build.
var version = "dev"

func ordner() string {
	if o := os.Getenv("TB_AGENT_ORDNER"); o != "" {
		return o
	}
	return agent.StandardOrdner
}

func dienst(ctx context.Context) error {
	a, err := agent.Neu(ordner(), version)
	if err != nil {
		return err
	}
	if err := a.Starten(ctx); err != nil {
		return err
	}
	return a.Bedienen(ctx)
}

func main() {
	if len(os.Args) < 2 {
		if err := ohneBefehl(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		return
	}
	if os.Args[1] == "dienst" {
		ctx, halt := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
		err := dienst(ctx)
		halt()
		if err != nil {
			fmt.Fprintln(os.Stderr, "FEHLER:", err)
			os.Exit(1)
		}
		return
	}
	if os.Args[1] == "vma-strom" { // nur für den Dienst selbst
		ctx, halt := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
		err := agent.VMAStrom(ctx, os.Stdout, os.Args[2:])
		halt()
		if err != nil {
			fmt.Fprintln(os.Stderr, "FEHLER:", err)
			os.Exit(1)
		}
		return
	}
	if err := befehl(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "FEHLER:", err)
		os.Exit(1)
	}
}
