package guest

import (
	"errors"
	"strings"
)

const (
	guestManagedServiceName   = "hyperv-connect.service"
	guestServiceStateMaxBytes = 4096
)

var (
	errGuestServiceStateUnavailable = errors.New(
		"guest service state unavailable",
	)

	errGuestServiceNotStopped = errors.New(
		"guest service is not cleanly stopped",
	)
)

// guestServiceState contains the independently observed
// state properties of the fixed managed guest service.
//
// Observing a service does not establish lifecycle ownership.
type guestServiceState struct {
	loadState   string
	activeState string
	subState    string
	result      string
}

// validGuestServiceStateValue recognizes bounded ASCII
// state identifiers without assuming a closed vocabulary
// of every present or future systemd state.
func validGuestServiceStateValue(value string) bool {
	if len(value) == 0 ||
		value[0] < 'a' ||
		value[0] > 'z' {
		return false
	}

	for i := 1; i < len(value); i++ {
		character := value[i]

		lowercase := character >= 'a' && character <= 'z'
		digit := character >= '0' && character <= '9'

		if !lowercase &&
			!digit &&
			character != '-' {
			return false
		}
	}

	return true
}

// assign records exactly one required service property.
//
// Empty values, unknown properties, and repeated properties
// invalidate the complete observation.
func (state *guestServiceState) assign(
	property string,
	value string,
) bool {
	if !validGuestServiceStateValue(value) {
		return false
	}

	var destination *string

	switch property {
	case "LoadState":
		destination = &state.loadState

	case "ActiveState":
		destination = &state.activeState

	case "SubState":
		destination = &state.subState

	case "Result":
		destination = &state.result

	default:
		return false
	}

	if *destination != "" {
		return false
	}

	*destination = value

	return true
}

// complete verifies that all required state properties
// have been independently observed.
func (state guestServiceState) complete() bool {
	return state.loadState != "" &&
		state.activeState != "" &&
		state.subState != "" &&
		state.result != ""
}

// parseGuestServiceState decodes a bounded, complete set of
// the four required systemd service state properties.
//
// Duplicate, missing, or malformed properties must not
// produce a partial state observation.
func parseGuestServiceState(
	data []byte,
) (guestServiceState, error) {
	if len(data) == 0 ||
		len(data) > guestServiceStateMaxBytes ||
		data[len(data)-1] != '\n' {
		return guestServiceState{},
			errGuestServiceStateUnavailable
	}

	var observed guestServiceState

	remaining := string(data)

	for remaining != "" {
		var line string

		line, remaining, _ = strings.Cut(
			remaining,
			"\n",
		)

		property, value, found := strings.Cut(
			line,
			"=",
		)

		if !found ||
			!observed.assign(property, value) {
			return guestServiceState{},
				errGuestServiceStateUnavailable
		}
	}

	if !observed.complete() {
		return guestServiceState{},
			errGuestServiceStateUnavailable
	}

	return observed, nil
}

// validateGuestServiceStopped requires the managed service
// to be loaded, inactive, dead, and successful.
func validateGuestServiceStopped(
	state guestServiceState,
) error {
	if state.loadState != "loaded" ||
		state.activeState != "inactive" ||
		state.subState != "dead" ||
		state.result != "success" {
		return errGuestServiceNotStopped
	}

	return nil
}
