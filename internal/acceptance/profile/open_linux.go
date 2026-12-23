package profile

import (
	"os"
	"syscall"
)

func openProfileFile(path string) (*os.File, error) {
	return os.OpenFile( // #nosec G304 -- Explicit operator-selected profile.
		path,
		os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW,
		0,
	)
}
