package host

import (
	"errors"
	"path/filepath"
	"strings"

	"github.com/DaniDeer/hyperv-connect/internal/acceptance/reportfile"
)

const (
	hostRegressionReportFilename = "host-regression.tap"
	hostAcceptanceReportFilename = "host-acceptance.tap"

	hostReportCommonTAP = `TAP version 13
ok 1 - Hypervisor present
ok 2 - Hyper-V Virtual Machine Management running
ok 3 - Host binary integrity
ok 4 - Test binary integrity
ok 5 - Gateway test binary integrity
ok 6 - Dependency diagnostic test binary integrity
`

	hostRegressionReportTAP = hostReportCommonTAP + `ok 7 - Windows regression suite
ok 8 - Windows gateway regression suite
ok 9 - Windows dependency diagnostic regression suite
ok 10 - Structured runtime evidence not requested # SKIP
1..10
`

	hostAcceptanceReportTAP = hostReportCommonTAP + `ok 7 - Windows regression explicitly skipped # SKIP
ok 8 - Windows gateway regression explicitly skipped # SKIP
ok 9 - Windows dependency regression explicitly skipped # SKIP
ok 10 - Console and file structured JSON evidence
ok 11 - Console runtime lifecycle and recovery
ok 12 - File runtime lifecycle and recovery
ok 13 - Console TCP UDP policy and metric evidence
ok 14 - File TCP UDP policy and metric evidence
ok 15 - Matching critical logging sink evidence
ok 16 - Successful host process exit
1..16
`
)

var errHostReportIncomplete = errors.New(
	"host report: incomplete qualification",
)

// hostReportQualification represents checks already completed by
// the host acceptance orchestrator.
//
// Shutdown completion includes final evidence verification,
// mode-specific requirements, successful exit report publication,
// and guest completion correlation.
//
// Report generation must not establish or infer these prerequisites.
type hostReportQualification struct {
	preflightVerified         bool
	artifactsVerified         bool
	regressions               hostRegressionResult
	regressionReportPublished bool
	shutdownCompleted         bool
}

func (q hostReportQualification) regressionReady() bool {
	return q.preflightVerified &&
		q.artifactsVerified &&
		q.regressions.valid()
}

func (q hostReportQualification) acceptanceReady() bool {
	return q.regressionReady() &&
		q.regressionReportPublished &&
		q.shutdownCompleted
}

// renderHostRegressionReport renders the canonical successful
// regression TAP report after complete regression qualification.
func renderHostRegressionReport(
	qualified hostReportQualification,
) ([]byte, error) {
	if !qualified.regressionReady() {
		return nil, errHostReportIncomplete
	}

	return []byte(hostRegressionReportTAP), nil
}

// renderHostAcceptanceReport renders the canonical final TAP report
// only after complete host acceptance and regression publication.
func renderHostAcceptanceReport(
	qualified hostReportQualification,
) ([]byte, error) {
	if !qualified.acceptanceReady() {
		return nil, errHostReportIncomplete
	}

	return []byte(hostAcceptanceReportTAP), nil
}

// publishHostRegressionReport publishes a complete regression
// report in the validated artifact directory without replacement.
func publishHostRegressionReport(
	directory string,
	qualified hostReportQualification,
) error {
	contents, err := renderHostRegressionReport(qualified)
	if err != nil {
		return err
	}

	return publishHostReport(
		directory,
		hostRegressionReportFilename,
		contents,
	)
}

// publishHostAcceptanceReport publishes a complete final acceptance
// report in the validated artifact directory without replacement.
func publishHostAcceptanceReport(
	directory string,
	qualified hostReportQualification,
) error {
	contents, err := renderHostAcceptanceReport(qualified)
	if err != nil {
		return err
	}

	return publishHostReport(
		directory,
		hostAcceptanceReportFilename,
		contents,
	)
}

// publishHostReport shares destination validation and publication
// between the two canonical report types.
func publishHostReport(
	directory string,
	filename string,
	contents []byte,
) error {
	if !isCleanAbsolutePath(directory) ||
		strings.ContainsRune(directory, '\x00') {
		return errInvalidEvidenceWorkingDirectory
	}

	return reportfile.Publish(
		filepath.Join(directory, filename),
		contents,
	)
}
