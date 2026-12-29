package evidence

import (
	"errors"
	"io"
	"strconv"
	"strings"
)

const (
	maxTAPReportBytes = 64 * 1024
	maxTAPChecks      = 128
)

// ErrInvalidTAPReport identifies malformed, incomplete, failed,
// or unsupported acceptance TAP evidence.
var ErrInvalidTAPReport = errors.New(
	"acceptance evidence: invalid TAP report",
)

// TAPCheck describes one successful or explicitly skipped check.
type TAPCheck struct {
	Description string
	Skipped     bool
	SkipReason  string
}

// TAPReport contains the observed checks and diagnostic comments.
// Structural verification does not establish semantic acceptance.
type TAPReport struct {
	Checks   []TAPCheck
	Comments []string
}

// ReadTAP observes a complete, stable acceptance TAP report.
//
// Only the restricted TAP version 13 subset used by acceptance
// evidence producers is supported.
func ReadTAP(path string) (TAPReport, error) {
	snapshot, err := readFinalSnapshotWith(path, readTAPSnapshot)
	if err != nil {
		return TAPReport{}, err
	}

	return parseTAPReport(snapshot.complete)
}

func readTAPSnapshot(
	source io.Reader,
	size int64,
) (Snapshot, error) {
	if size > maxTAPReportBytes {
		return Snapshot{}, ErrInvalidSnapshotSize
	}

	return readFinalSnapshot(source, size)
}

func validTAPText(value string) bool {
	if value == "" || strings.TrimSpace(value) != value {
		return false
	}

	for _, character := range value {
		if character < 0x20 || character > 0x7e {
			return false
		}
	}

	return true
}

func parseTAPPlan(line string) (int, error) {
	value, found := strings.CutPrefix(line, "1..")
	if !found {
		return 0, ErrInvalidTAPReport
	}

	count, err := strconv.Atoi(value)

	if err != nil || count < 1 || count > maxTAPChecks ||
		strconv.Itoa(count) != value {
		return 0, ErrInvalidTAPReport
	}

	return count, nil
}

func parseTAPCheck(line string, number int) (TAPCheck, error) {
	prefix := "ok " + strconv.Itoa(number) + " - "

	value, found := strings.CutPrefix(line, prefix)
	if !found {
		return TAPCheck{}, ErrInvalidTAPReport
	}

	description, directive, directed := strings.Cut(value, " # ")

	if !validTAPText(description) ||
		strings.Contains(description, "#") {
		return TAPCheck{}, ErrInvalidTAPReport
	}

	if !directed {
		return TAPCheck{Description: description}, nil
	}

	check := TAPCheck{
		Description: description,
		Skipped:     true,
	}

	if directive == "SKIP" {
		return check, nil
	}

	reason, found := strings.CutPrefix(directive, "SKIP ")

	if !found || !validTAPText(reason) ||
		strings.Contains(reason, "#") {
		return TAPCheck{}, ErrInvalidTAPReport
	}

	check.SkipReason = reason

	return check, nil
}

type tapObservation struct {
	report   TAPReport
	plan     int
	trailing bool
}

func (observation *tapObservation) observe(line string) error {
	if !validTAPText(line) {
		return ErrInvalidTAPReport
	}

	switch {
	case strings.HasPrefix(line, "1.."):
		if observation.plan != 0 {
			return ErrInvalidTAPReport
		}

		plan, err := parseTAPPlan(line)
		if err != nil {
			return err
		}

		observation.plan = plan
		observation.trailing = len(observation.report.Checks) > 0

	case strings.HasPrefix(line, "# "):
		comment := strings.TrimPrefix(line, "# ")

		if !validTAPText(comment) {
			return ErrInvalidTAPReport
		}

		observation.report.Comments = append(
			observation.report.Comments, comment,
		)

	default:
		if observation.trailing ||
			len(observation.report.Checks) >= maxTAPChecks {
			return ErrInvalidTAPReport
		}

		check, err := parseTAPCheck(
			line, len(observation.report.Checks)+1,
		)
		if err != nil {
			return err
		}

		observation.report.Checks = append(
			observation.report.Checks, check,
		)
	}

	return nil
}

func parseTAPReport(contents []byte) (TAPReport, error) {
	text := string(contents)

	if !strings.HasSuffix(text, "\n") {
		return TAPReport{}, ErrInvalidTAPReport
	}

	lines := strings.Split(
		strings.TrimSuffix(text, "\n"), "\n",
	)

	if strings.TrimSuffix(lines[0], "\r") != "TAP version 13" {
		return TAPReport{}, ErrInvalidTAPReport
	}

	var observation tapObservation

	for _, line := range lines[1:] {
		if err := observation.observe(
			strings.TrimSuffix(line, "\r"),
		); err != nil {
			return TAPReport{}, err
		}
	}

	if observation.plan == 0 ||
		observation.plan != len(observation.report.Checks) {
		return TAPReport{}, ErrInvalidTAPReport
	}

	return observation.report, nil
}
