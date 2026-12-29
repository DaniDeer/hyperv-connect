package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/guest"
	"github.com/DaniDeer/hyperv-connect/internal/acceptance/host"
)

func main() {
	ctx, stop := signal.NotifyContext(
		context.Background(),
		os.Interrupt,
		syscall.SIGTERM,
	)

	code := run(
		ctx,
		os.Args[1:],
		os.Stdout,
		os.Stderr,
		nativeCommandDependencies(
			os.Stdin,
			os.Stdout,
			os.Stderr,
			host.Run,
			guest.Run,
		),
	)

	stop()

	os.Exit(code)
}
