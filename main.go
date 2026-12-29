// Command gpcli manages listings, images, access and releases in Google Play.
package main

import (
	"context"
	"embed"
	"os"
	"os/signal"
	"syscall"

	"github.com/sepiro2000/gpcli/internal/cli"
	"golang.org/x/term"
)

//go:embed schemas/*.json skills/gpcli/SKILL.md
var resources embed.FS

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	app := cli.App{
		Files: resources, In: os.Stdin, Out: os.Stdout, ErrOut: os.Stderr,
		Terminal: term.IsTerminal(int(os.Stdout.Fd())), InputTerminal: term.IsTerminal(int(os.Stdin.Fd())),
	}
	status := app.Run(ctx, os.Args[1:])
	stop()
	os.Exit(status)
}
