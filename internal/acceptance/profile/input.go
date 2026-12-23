// Package profile loads and validates native acceptance profiles.
package profile

import (
	"errors"
	"fmt"
	"io"
)

// ErrInvalidProfile identifies an invalid acceptance profile.
var ErrInvalidProfile = errors.New("invalid acceptance profile")

const maxProfileBytes = 64 * 1024

var (
	errProfileRead = fmt.Errorf(
		"%w: profile input read failed",
		ErrInvalidProfile,
	)

	errProfileTooLarge = fmt.Errorf(
		"%w: profile input exceeds size limit",
		ErrInvalidProfile,
	)
)

// readProfile reads a complete profile within the configured size limit.
func readProfile(reader io.Reader) ([]byte, error) {
	if reader == nil {
		return nil, errProfileRead
	}

	data, err := io.ReadAll(
		io.LimitReader(reader, maxProfileBytes+1),
	)
	if err != nil {
		return nil, errProfileRead
	}

	if len(data) > maxProfileBytes {
		return nil, errProfileTooLarge
	}

	return data, nil
}
