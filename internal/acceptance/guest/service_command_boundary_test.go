package guest

import (
	"reflect"
	"testing"
	"time"
)

func TestGuestServiceCommandExecutablePathBoundaries(t *testing.T) {
	tests := []struct {
		value string
		name  string
		valid bool
	}{
		{"/sudo", "sudo", true},
		{"/systemctl", "systemctl", true},
		{"/run/wrappers/bin/sudo", "sudo", true},
		{"/run/current-system/sw/bin/systemctl", "systemctl", true},
		{"/opt/native tools/systemctl", "systemctl", true},
		{"/nix/store/example-systemd/bin/systemctl", "systemctl", true},
		{"", "sudo", false},
		{"/", "sudo", false},
		{"sudo", "sudo", false},
		{"//usr/bin/sudo", "sudo", false},
		{"/usr/./bin/sudo", "sudo", false},
		{"/usr/bin/sudo/.", "sudo", false},
		{"/usr/bin/Sudo", "sudo", false},
		{"/usr/bin/sudo-copy", "sudo", false},
		{"/usr/bin/systemctl", "sudo", false},
		{`C:\Windows\sudo`, "sudo", false},
	}

	for _, test := range tests {
		actual := validGuestServiceExecutablePath(
			test.value,
			test.name,
		)

		if actual != test.valid {
			t.Errorf(
				"path %q for %q: got %v, want %v",
				test.value,
				test.name,
				actual,
				test.valid,
			)
		}
	}
}

func TestGuestServiceCommandControlCharacters(t *testing.T) {
	for _, value := range []string{
		"/opt/\x00bin/sudo",
		"/opt/\x01bin/sudo",
		"/opt/\x1fbin/sudo",
		"/opt/\x7fbin/sudo",
		"/opt/\u0085bin/sudo",
		"/opt/\u009fbin/sudo",
	} {
		executables := guestServiceCommandTestExecutables()
		executables.sudo = value

		assertInvalidGuestServiceCommand(
			t,
			guestServiceAuthorize,
			executables,
		)
	}
}

func TestGuestServiceCommandLiteralPathArguments(t *testing.T) {
	// Construction preserves a resolved path as one argument.
	// This fixture does not establish executable trust.
	const systemctl = "/opt/tools $literal;name/systemctl"

	assertGuestServiceCommand(
		t,
		guestServiceStart,
		guestServiceExecutables{
			sudo:      "/run/wrappers/bin/sudo",
			systemctl: systemctl,
		},
		guestServiceCommand{
			executable: "/run/wrappers/bin/sudo",
			arguments: []string{
				"-n",
				systemctl,
				"start",
				"hyperv-connect.service",
			},
			timeout: 30 * time.Second,
		},
	)
}

func TestGuestServiceCommandExecutableInputIsolation(t *testing.T) {
	executables := guestServiceCommandTestExecutables()

	command, err := newGuestServiceCommand(
		guestServiceStart,
		executables,
	)
	if err != nil {
		t.Fatal(err)
	}

	executables.sudo = "/usr/bin/sudo"
	executables.systemctl = "/usr/bin/systemctl"

	expected := guestServiceCommand{
		executable: "/run/wrappers/bin/sudo",
		arguments: []string{
			"-n",
			"/run/current-system/sw/bin/systemctl",
			"start",
			"hyperv-connect.service",
		},
		timeout: 30 * time.Second,
	}

	if !reflect.DeepEqual(command, expected) {
		t.Fatalf("constructed command changed: %+v", command)
	}
}

func TestGuestServiceCommandOperationIsolation(t *testing.T) {
	executables := guestServiceCommandTestExecutables()

	start, err := newGuestServiceCommand(
		guestServiceStart,
		executables,
	)
	if err != nil {
		t.Fatal(err)
	}

	stop, err := newGuestServiceCommand(
		guestServiceStop,
		executables,
	)
	if err != nil {
		t.Fatal(err)
	}

	start.arguments[2] = "modified"
	start.arguments[3] = "modified.service"

	expected := []string{
		"-n",
		"/run/current-system/sw/bin/systemctl",
		"stop",
		"hyperv-connect.service",
	}

	if !reflect.DeepEqual(stop.arguments, expected) {
		t.Fatalf("stop command changed: %+v", stop)
	}

	assertGuestServiceCommand(
		t,
		guestServiceStart,
		executables,
		guestServiceCommand{
			executable: "/run/wrappers/bin/sudo",
			arguments: []string{
				"-n",
				"/run/current-system/sw/bin/systemctl",
				"start",
				"hyperv-connect.service",
			},
			timeout: 30 * time.Second,
		},
	)
}
