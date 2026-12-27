package evidence

import (
	"crypto/sha256"
	"encoding/json"
	"maps"
)

// DigestWithout calculates a deterministic digest of the record,
// excluding only the specified top-level fields.
//
// Object keys are serialized deterministically, array order is
// preserved, and JSON number representations remain exact.
//
// The original record and its nested objects are not modified.
func (r Record) DigestWithout(
	fields ...string,
) ([sha256.Size]byte, error) {
	selected := make(map[string]any, len(r.fields))

	maps.Copy(selected, r.fields)

	for _, field := range fields {
		delete(selected, field)
	}

	encoded, err := json.Marshal(selected)
	if err != nil {
		return [sha256.Size]byte{}, ErrInvalidRecord
	}

	return sha256.Sum256(encoded), nil
}
