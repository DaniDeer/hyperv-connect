package main

import (
	"context"
	"os"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/profile"
)

func main() {
	os.Exit(run(
		context.Background(),
		os.Args[1:],
		os.Stdout,
		os.Stderr,
		commandDependencies{
			loadProfile: profile.Load,
		},
	))
}
