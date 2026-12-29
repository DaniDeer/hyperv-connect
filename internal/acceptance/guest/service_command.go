package guest

import (
	"errors"
	"path"
	"strings"
	"time"
	"unicode"
)

const (
	guestServiceAuthorizationTimeout = 120 * time.Second
	guestServiceObservationTimeout   = 10 * time.Second
	guestServiceControlTimeout       = 30 * time.Second
	guestServiceTerminationTimeout   = 5 * time.Second
)

var errInvalidGuestServiceCommand = errors.New(
	"invalid guest service command",
)

type guestServiceOperation uint8

const (
	guestServiceAuthorize guestServiceOperation = iota + 1
	guestServiceShow
	guestServiceStart
	guestServiceStop
)

// guestServiceExecutables contains resolved native executable
// paths supplied by the platform binding, not by the profile.
type guestServiceExecutables struct {
	sudo      string
	systemctl string
}

// guestServiceCommand describes one authorized operation.
//
// It does not acquire or execute a process.
type guestServiceCommand struct {
	executable  string
	arguments   []string
	timeout     time.Duration
	interactive bool
}

// validGuestServiceExecutablePath validates the lexical identity
// of a resolved Linux executable path.
//
// Filesystem availability and executable provenance belong to
// the native platform binding.
func validGuestServiceExecutablePath(
	value string,
	name string,
) bool {
	return path.IsAbs(value) &&
		path.Clean(value) == value &&
		path.Base(value) == name &&
		strings.IndexFunc(value, unicode.IsControl) == -1
}

func (executables guestServiceExecutables) valid() bool {
	return validGuestServiceExecutablePath(
		executables.sudo,
		"sudo",
	) && validGuestServiceExecutablePath(
		executables.systemctl,
		"systemctl",
	)
}

// newGuestServiceCommand constructs a closed service operation
// with an independently owned argument vector.
func newGuestServiceCommand(
	operation guestServiceOperation,
	executables guestServiceExecutables,
) (guestServiceCommand, error) {
	if !executables.valid() {
		return guestServiceCommand{}, errInvalidGuestServiceCommand
	}

	switch operation {
	case guestServiceAuthorize:
		return guestServiceCommand{
			executable:  executables.sudo,
			arguments:   []string{"-v"},
			timeout:     guestServiceAuthorizationTimeout,
			interactive: true,
		}, nil

	case guestServiceShow:
		return guestServiceCommand{
			executable: executables.systemctl,
			arguments: []string{
				"show",
				guestManagedServiceName,
				"-p", "LoadState",
				"-p", "ActiveState",
				"-p", "SubState",
				"-p", "Result",
			},
			timeout: guestServiceObservationTimeout,
		}, nil

	case guestServiceStart:
		return guestServiceCommand{
			executable: executables.sudo,
			arguments: []string{
				"-n",
				executables.systemctl,
				"start",
				guestManagedServiceName,
			},
			timeout: guestServiceControlTimeout,
		}, nil

	case guestServiceStop:
		return guestServiceCommand{
			executable: executables.sudo,
			arguments: []string{
				"-n",
				executables.systemctl,
				"stop",
				guestManagedServiceName,
			},
			timeout: guestServiceControlTimeout,
		}, nil

	default:
		return guestServiceCommand{}, errInvalidGuestServiceCommand
	}
}
