package exitevidence

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/evidence"
)

const maxExitReportBytes = 4096

var (
	// ErrInvalidExitReport identifies malformed or unsupported evidence.
	ErrInvalidExitReport = errors.New(
		"exit evidence: invalid exit report",
	)

	// ErrConsoleDigestMismatch identifies inconsistent console evidence.
	ErrConsoleDigestMismatch = errors.New(
		"exit evidence: console digest mismatch",
	)
)

// Verify validates the derived process exit report against the
// independently observed console digest.
//
// Verification does not observe a live process, reacquire the console
// log, modify evidence files, or establish their authenticity.
func Verify(
	consolePath string,
	consoleDigest [sha256.Size]byte,
) error {
	path, err := ReportPath(consolePath)
	if err != nil {
		return err
	}

	record, err := evidence.ReadFinalRecord(path, maxExitReportBytes)
	if err != nil {
		return err
	}

	version, versionOK := record.Uint64("schemaVersion")
	exitCode, exitOK := record.Uint64("exitCode")
	encoded, digestOK := record.String("consoleSHA256")

	if record.FieldCount() != 3 ||
		!versionOK || version != reportSchemaVersion ||
		!exitOK ||
		!digestOK || len(encoded) != hex.EncodedLen(sha256.Size) {
		return ErrInvalidExitReport
	}

	var observed [sha256.Size]byte

	if _, err := hex.Decode(observed[:], []byte(encoded)); err != nil {
		return ErrInvalidExitReport
	}

	if exitCode != 0 {
		return ErrInvalidExitResult
	}

	if observed != consoleDigest {
		return ErrConsoleDigestMismatch
	}

	return nil
}
