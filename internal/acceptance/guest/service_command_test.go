package guest

import (
	"errors"
	"reflect"
	"testing"
	"time"
)

func guestServiceCommandTestExecutables() guestServiceExecutables {
	return guestServiceExecutables{
		sudo:      "/run/wrappers/bin/sudo",
		systemctl: "/run/current-system/sw/bin/systemctl",
	}
}

func assertGuestServiceCommand(
	t *testing.T,
	operation guestServiceOperation,
	executables guestServiceExecutables,
	expected guestServiceCommand,
) {
	t.Helper()

	actual, err := newGuestServiceCommand(
		operation,
		executables,
	)

	if err != nil {
		t.Fatalf("command construction failed: %v", err)
	}

	if !reflect.DeepEqual(actual, expected) {
		t.Fatalf(
			"unexpected command: got %+v, want %+v",
			actual,
			expected,
		)
	}
}

func assertInvalidGuestServiceCommand(
	t *testing.T,
	operation guestServiceOperation,
	executables guestServiceExecutables,
) {
	t.Helper()

	command, err := newGuestServiceCommand(
		operation,
		executables,
	)

	if !errors.Is(err, errInvalidGuestServiceCommand) {
		t.Fatalf("unexpected command error: %v", err)
	}

	if !reflect.DeepEqual(command, guestServiceCommand{}) {
		t.Fatalf("invalid command retained executable state: %+v", command)
	}
}

func TestGuestServiceCommandTimingContract(t *testing.T) {
	if guestServiceAuthorizationTimeout != 120*time.Second ||
		guestServiceObservationTimeout != 10*time.Second ||
		guestServiceControlTimeout != 30*time.Second ||
		guestServiceTerminationTimeout != 5*time.Second {
		t.Fatal("managed service timing contract changed")
	}
}

func TestGuestServiceCommandAuthorize(t *testing.T) {
	assertGuestServiceCommand(
		t,
		guestServiceAuthorize,
		guestServiceCommandTestExecutables(),
		guestServiceCommand{
			executable:  "/run/wrappers/bin/sudo",
			arguments:   []string{"-v"},
			timeout:     120 * time.Second,
			interactive: true,
		},
	)
}

func TestGuestServiceCommandShow(t *testing.T) {
	assertGuestServiceCommand(
		t,
		guestServiceShow,
		guestServiceCommandTestExecutables(),
		guestServiceCommand{
			executable: "/run/current-system/sw/bin/systemctl",
			arguments: []string{
				"show",
				"hyperv-connect.service",
				"-p", "LoadState",
				"-p", "ActiveState",
				"-p", "SubState",
				"-p", "Result",
			},
			timeout:     10 * time.Second,
			interactive: false,
		},
	)
}

func TestGuestServiceCommandStart(t *testing.T) {
	assertGuestServiceCommand(
		t,
		guestServiceStart,
		guestServiceCommandTestExecutables(),
		guestServiceCommand{
			executable: "/run/wrappers/bin/sudo",
			arguments: []string{
				"-n",
				"/run/current-system/sw/bin/systemctl",
				"start",
				"hyperv-connect.service",
			},
			timeout:     30 * time.Second,
			interactive: false,
		},
	)
}

func TestGuestServiceCommandStop(t *testing.T) {
	assertGuestServiceCommand(
		t,
		guestServiceStop,
		guestServiceCommandTestExecutables(),
		guestServiceCommand{
			executable: "/run/wrappers/bin/sudo",
			arguments: []string{
				"-n",
				"/run/current-system/sw/bin/systemctl",
				"stop",
				"hyperv-connect.service",
			},
			timeout:     30 * time.Second,
			interactive: false,
		},
	)
}

func TestGuestServiceCommandAlternativeExecutablePaths(t *testing.T) {
	assertGuestServiceCommand(
		t,
		guestServiceStart,
		guestServiceExecutables{
			sudo:      "/usr/bin/sudo",
			systemctl: "/usr/bin/systemctl",
		},
		guestServiceCommand{
			executable: "/usr/bin/sudo",
			arguments: []string{
				"-n",
				"/usr/bin/systemctl",
				"start",
				"hyperv-connect.service",
			},
			timeout: 30 * time.Second,
		},
	)
}

func TestGuestServiceCommandPathWithSpaces(t *testing.T) {
	assertGuestServiceCommand(
		t,
		guestServiceStop,
		guestServiceExecutables{
			sudo:      "/opt/native tools/sudo",
			systemctl: "/opt/native tools/systemctl",
		},
		guestServiceCommand{
			executable: "/opt/native tools/sudo",
			arguments: []string{
				"-n",
				"/opt/native tools/systemctl",
				"stop",
				"hyperv-connect.service",
			},
			timeout: 30 * time.Second,
		},
	)
}

func TestGuestServiceCommandArgumentOwnership(t *testing.T) {
	executables := guestServiceCommandTestExecutables()

	operations := []guestServiceOperation{
		guestServiceAuthorize,
		guestServiceShow,
		guestServiceStart,
		guestServiceStop,
	}

	for _, operation := range operations {
		first, err := newGuestServiceCommand(
			operation,
			executables,
		)
		if err != nil {
			t.Fatal(err)
		}

		second, err := newGuestServiceCommand(
			operation,
			executables,
		)
		if err != nil {
			t.Fatal(err)
		}

		expected := append([]string(nil), second.arguments...)

		if len(first.arguments) == 0 {
			t.Fatal("missing operation arguments")
		}

		first.arguments[0] = "modified"

		if !reflect.DeepEqual(second.arguments, expected) {
			t.Fatal("command arguments share mutable ownership")
		}

		third, err := newGuestServiceCommand(
			operation,
			executables,
		)
		if err != nil {
			t.Fatal(err)
		}

		if !reflect.DeepEqual(third.arguments, expected) {
			t.Fatal("command catalog was modified externally")
		}
	}
}

func TestGuestServiceCommandInvalidOperation(t *testing.T) {
	for _, operation := range []guestServiceOperation{
		0,
		5,
		16,
		255,
	} {
		assertInvalidGuestServiceCommand(
			t,
			operation,
			guestServiceCommandTestExecutables(),
		)
	}
}

func TestGuestServiceCommandMissingExecutables(t *testing.T) {
	for _, executables := range []guestServiceExecutables{
		{},
		{sudo: "/usr/bin/sudo"},
		{systemctl: "/usr/bin/systemctl"},
	} {
		for _, operation := range []guestServiceOperation{
			guestServiceAuthorize,
			guestServiceShow,
			guestServiceStart,
			guestServiceStop,
		} {
			assertInvalidGuestServiceCommand(
				t,
				operation,
				executables,
			)
		}
	}
}

func TestGuestServiceCommandInvalidSudoPath(t *testing.T) {
	for _, value := range []string{
		"sudo",
		"./sudo",
		"bin/sudo",
		"/usr/bin/../bin/sudo",
		"/usr//bin/sudo",
		"/usr/bin/sudo/",
		"/usr/bin/systemctl",
		"/usr/bin/sh",
		"/usr/bin/sudo\x00",
		"/usr/\nbin/sudo",
		"/",
	} {
		executables := guestServiceCommandTestExecutables()
		executables.sudo = value

		assertInvalidGuestServiceCommand(
			t,
			guestServiceStart,
			executables,
		)
	}
}

func TestGuestServiceCommandInvalidSystemctlPath(t *testing.T) {
	for _, value := range []string{
		"systemctl",
		"./systemctl",
		"bin/systemctl",
		"/usr/bin/../bin/systemctl",
		"/usr//bin/systemctl",
		"/usr/bin/systemctl/",
		"/usr/bin/sudo",
		"/usr/bin/sh",
		"/usr/bin/systemctl\x00",
		"/usr/\tbin/systemctl",
		"/",
	} {
		executables := guestServiceCommandTestExecutables()
		executables.systemctl = value

		assertInvalidGuestServiceCommand(
			t,
			guestServiceStop,
			executables,
		)
	}
}

func TestGuestServiceCommandInvalidUnusedExecutable(t *testing.T) {
	executables := guestServiceCommandTestExecutables()
	executables.systemctl = "systemctl"

	assertInvalidGuestServiceCommand(
		t,
		guestServiceAuthorize,
		executables,
	)

	executables = guestServiceCommandTestExecutables()
	executables.sudo = "sudo"

	assertInvalidGuestServiceCommand(
		t,
		guestServiceShow,
		executables,
	)
}
