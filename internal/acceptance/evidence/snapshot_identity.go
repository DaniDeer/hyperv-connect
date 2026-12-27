package evidence

import "crypto/sha256"

// Digest returns the SHA-256 digest of the observed snapshot bytes.
//
// For live snapshots, only the complete observed records contribute
// to the digest. A successful final snapshot contains all file bytes.
func (s Snapshot) Digest() [sha256.Size]byte {
	return sha256.Sum256(s.complete)
}

// SameSource reports whether two snapshots were acquired from
// the same underlying regular file.
//
// A source identity is an observation, not an open file reservation.
// Snapshots without an observed source never establish equivalence.
func (s Snapshot) SameSource(other Snapshot) bool {
	return sameEvidenceFile(s.source, other.source)
}
