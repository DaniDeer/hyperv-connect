package artifact

import (
	"os"

	"golang.org/x/sys/unix"
)

// openArtifactReadOnly avoids waiting for a writer if a
// regular artifact has been replaced by a named pipe.
//
// The acquired file must still pass regular file and
// identity validation before ownership transfer.
func openArtifactReadOnly(
	root *os.Root,
	filename string,
) (*os.File, error) {
	return root.OpenFile(
		filename,
		os.O_RDONLY|unix.O_NONBLOCK|unix.O_NOCTTY,
		0,
	)
}
