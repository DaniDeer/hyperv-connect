package evidence

import (
	"os"
	"syscall"
)

func openEvidenceReadOnly(path string) (*os.File, error) {
	// #nosec G304 G703 -- Validated acceptance evidence destination.
	return os.OpenFile(
		path,
		os.O_RDONLY|syscall.O_NONBLOCK|syscall.O_NOFOLLOW,
		0,
	)
}
