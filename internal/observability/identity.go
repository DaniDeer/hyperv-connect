package observability

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
)

// NewVMReferenceGenerator creates a process-scoped generator
// of opaque virtual machine references.
//
// The same canonical VM identity produces the same reference
// within one generator lifetime. Independently initialized
// generators use independent secret keys.
//
// The generator does not retain VM identities or references.
// It is safe for concurrent use.
//
// References are intended for diagnostics only and must
// never be used for network authorization.
func NewVMReferenceGenerator() (func(string) string, error) {
	var key [32]byte

	if _, err := rand.Read(key[:]); err != nil {
		return nil, fmt.Errorf(
			"generate VM reference key: %w",
			err,
		)
	}

	return func(vmID string) string {
		mac := hmac.New(sha256.New, key[:])

		// The hash implementation does not return write errors.
		_, _ = mac.Write([]byte(vmID))

		sum := mac.Sum(nil)

		return hex.EncodeToString(sum[:16])
	}, nil
}
