package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"
)

const devVersion = "dev"

var version = devVersion

const usageExit = 2

type terminal struct {
	stdin  *os.File
	reader *bufio.Reader
	stdout io.Writer
	stderr io.Writer
}

func versionLine() string {
	return "tgc " + version
}

func main() {
	term := terminal{
		stdin:  os.Stdin,
		reader: bufio.NewReader(os.Stdin),
		stdout: os.Stdout,
		stderr: os.Stderr,
	}

	os.Exit(execute(os.Args[1:], term))
}

func execute(args []string, term terminal) int {
	verb := ""
	if len(args) > 0 {
		verb = args[0]
	}

	if verb == "hook" {
		hook(context.Background(), term, args[1:])

		return 0
	}

	ctx, stop := signal.NotifyContext(
		context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP,
	)
	defer stop()

	var err error

	switch verb {
	case "version":
		_, err = fmt.Fprintln(term.stdout, versionLine())
	case "setup":
		err = setup(ctx, term)
	case "signout":
		err = signout(ctx, term)
	case "start":
		err = start(ctx, term)
	case "settings":
		err = settings(term, args[1:])
	case "voice":
		err = voice(ctx, term, args[1:])
	case "stop":
		err = stopBackground(ctx, term)
	case "status":
		err = status(ctx, term)
	case "uninstall":
		err = uninstall(ctx, term)
	case "update":
		err = update(ctx, term)
	case finishUpdateVerb:
		err = finishUpdate(ctx, term)
	case "":
		err = run(ctx, term)
	default:
		return unknownVerb(term, verb)
	}

	if err != nil {
		_, _ = fmt.Fprintln(term.stderr, err.Error())

		return 1
	}

	return 0
}

func unknownVerb(term terminal, verb string) int {
	_, _ = fmt.Fprintf(
		term.stderr,
		"Unknown verb %q. "+
			"Use setup, start, stop, status, settings, voice, signout, update, "+
			"uninstall, hook or version.\n",
		verb,
	)

	return usageExit
}
