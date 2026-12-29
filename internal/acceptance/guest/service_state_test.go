package guest

import (
	"errors"
	"strings"
	"testing"
)

const guestServiceStateTestClean = "LoadState=loaded\n" +
	"ActiveState=inactive\n" +
	"SubState=dead\n" +
	"Result=success\n"

func guestServiceStateTestExpected() guestServiceState {
	return guestServiceState{
		loadState:   "loaded",
		activeState: "inactive",
		subState:    "dead",
		result:      "success",
	}
}

func TestGuestServiceStateContract(t *testing.T) {
	if guestManagedServiceName != "hyperv-connect.service" ||
		guestServiceStateMaxBytes != 4096 {
		t.Fatal("unexpected managed guest service contract")
	}
}

func TestGuestServiceStateParseClean(t *testing.T) {
	observed, err := parseGuestServiceState(
		[]byte(guestServiceStateTestClean),
	)

	if err != nil ||
		observed != guestServiceStateTestExpected() {
		t.Fatalf("clean service observation: %+v, %v", observed, err)
	}
}

func TestGuestServiceStateParseReordered(t *testing.T) {
	data := []byte(
		"Result=success\n" +
			"SubState=dead\n" +
			"LoadState=loaded\n" +
			"ActiveState=inactive\n",
	)

	observed, err := parseGuestServiceState(data)

	if err != nil ||
		observed != guestServiceStateTestExpected() {
		t.Fatalf("reordered service observation: %+v, %v", observed, err)
	}
}

func TestGuestServiceStateParseNonClean(t *testing.T) {
	cases := []struct {
		name     string
		data     string
		expected guestServiceState
	}{
		{
			name: "active service",
			data: "LoadState=loaded\n" +
				"ActiveState=active\n" +
				"SubState=running\n" +
				"Result=success\n",
			expected: guestServiceState{
				loadState:   "loaded",
				activeState: "active",
				subState:    "running",
				result:      "success",
			},
		},
		{
			name: "failed service",
			data: "LoadState=loaded\n" +
				"ActiveState=failed\n" +
				"SubState=failed\n" +
				"Result=exit-code\n",
			expected: guestServiceState{
				loadState:   "loaded",
				activeState: "failed",
				subState:    "failed",
				result:      "exit-code",
			},
		},
		{
			name: "missing service",
			data: "LoadState=not-found\n" +
				"ActiveState=inactive\n" +
				"SubState=dead\n" +
				"Result=success\n",
			expected: guestServiceState{
				loadState:   "not-found",
				activeState: "inactive",
				subState:    "dead",
				result:      "success",
			},
		},
		{
			name: "transitioning service",
			data: "LoadState=loaded\n" +
				"ActiveState=activating\n" +
				"SubState=start-pre\n" +
				"Result=success\n",
			expected: guestServiceState{
				loadState:   "loaded",
				activeState: "activating",
				subState:    "start-pre",
				result:      "success",
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			observed, err := parseGuestServiceState(
				[]byte(tc.data),
			)

			if err != nil ||
				observed != tc.expected {
				t.Fatalf("nonclean service observation: %+v, %v", observed, err)
			}

			err = validateGuestServiceStopped(observed)

			if !errors.Is(err, errGuestServiceNotStopped) {
				t.Fatalf("nonclean service accepted as stopped: %v", err)
			}
		})
	}
}

func TestGuestServiceStateParseFutureState(t *testing.T) {
	data := strings.Replace(
		guestServiceStateTestClean,
		"SubState=dead",
		"SubState=future-state",
		1,
	)

	observed, err := parseGuestServiceState([]byte(data))

	expected := guestServiceStateTestExpected()
	expected.subState = "future-state"

	if err != nil ||
		observed != expected {
		t.Fatalf("syntactically valid unfamiliar state rejected: %+v, %v", observed, err)
	}

	if err := validateGuestServiceStopped(
		observed,
	); !errors.Is(err, errGuestServiceNotStopped) {
		t.Fatalf("unfamiliar service state accepted as clean: %v", err)
	}
}

func TestGuestServiceStateValidateCleanStopped(t *testing.T) {
	err := validateGuestServiceStopped(
		guestServiceStateTestExpected(),
	)

	if err != nil {
		t.Fatalf("cleanly stopped service rejected: %v", err)
	}
}

func TestGuestServiceStateValidateNotStopped(t *testing.T) {
	cases := []struct {
		name   string
		mutate func(*guestServiceState)
	}{
		{
			name: "masked",
			mutate: func(state *guestServiceState) {
				state.loadState = "masked"
			},
		},
		{
			name: "active",
			mutate: func(state *guestServiceState) {
				state.activeState = "active"
			},
		},
		{
			name: "deactivating",
			mutate: func(state *guestServiceState) {
				state.activeState = "deactivating"
			},
		},
		{
			name: "exited",
			mutate: func(state *guestServiceState) {
				state.subState = "exited"
			},
		},
		{
			name: "failed result",
			mutate: func(state *guestServiceState) {
				state.result = "exit-code"
			},
		},
		{
			name: "missing result",
			mutate: func(state *guestServiceState) {
				state.result = ""
			},
		},
		{
			name: "zero state",
			mutate: func(state *guestServiceState) {
				*state = guestServiceState{}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			state := guestServiceStateTestExpected()

			tc.mutate(&state)

			err := validateGuestServiceStopped(state)

			if !errors.Is(err, errGuestServiceNotStopped) {
				t.Fatalf("nonclean service accepted: %+v, %v", state, err)
			}
		})
	}
}

func TestGuestServiceStateParseMissingProperties(t *testing.T) {
	properties := []string{
		"LoadState=loaded\n",
		"ActiveState=inactive\n",
		"SubState=dead\n",
		"Result=success\n",
	}

	for _, property := range properties {
		t.Run(property, func(t *testing.T) {
			data := strings.Replace(
				guestServiceStateTestClean,
				property,
				"",
				1,
			)

			observed, err := parseGuestServiceState(
				[]byte(data),
			)

			if !errors.Is(err, errGuestServiceStateUnavailable) ||
				observed != (guestServiceState{}) {
				t.Fatalf("missing property accepted: %+v, %v", observed, err)
			}
		})
	}
}

func TestGuestServiceStateParseDuplicateProperties(t *testing.T) {
	cases := []string{
		"LoadState=loaded\n",
		"ActiveState=active\n",
		"SubState=running\n",
		"Result=success\n",
	}

	for _, property := range cases {
		t.Run(property, func(t *testing.T) {
			observed, err := parseGuestServiceState(
				[]byte(guestServiceStateTestClean + property),
			)

			if !errors.Is(err, errGuestServiceStateUnavailable) ||
				observed != (guestServiceState{}) {
				t.Fatalf("duplicate service property accepted: %+v, %v", observed, err)
			}
		})
	}
}

func TestGuestServiceStateParseMalformedProperties(t *testing.T) {
	cases := []string{
		"Result",
		"Result=",
		"Result=Success",
		"Result= success",
		"Result=success ",
		"Result=success=other",
		"Result=success\t",
		"Result=success\r",
		"Result=success\x00",
		"Result=success/other",
		"Result=échec",
		"Result=exit code",
		"Result=success;other",
		"Unexpected=success",
	}

	for _, property := range cases {
		t.Run(property, func(t *testing.T) {
			data := strings.Replace(
				guestServiceStateTestClean,
				"Result=success",
				property,
				1,
			)

			observed, err := parseGuestServiceState(
				[]byte(data),
			)

			if !errors.Is(err, errGuestServiceStateUnavailable) ||
				observed != (guestServiceState{}) {
				t.Fatalf("malformed service property accepted: %+v, %v", observed, err)
			}
		})
	}
}

func TestGuestServiceStateParseUnexpectedOutput(t *testing.T) {
	cases := []string{
		guestServiceStateTestClean + "unexpected diagnostic\n",
		"warning: unexpected diagnostic\n" + guestServiceStateTestClean,
		guestServiceStateTestClean + "MainPID=123\n",
		guestServiceStateTestClean + "\n",
	}

	for i, data := range cases {
		observed, err := parseGuestServiceState(
			[]byte(data),
		)

		if !errors.Is(err, errGuestServiceStateUnavailable) ||
			observed != (guestServiceState{}) {
			t.Fatalf("unexpected output %d accepted: %+v, %v", i, observed, err)
		}
	}
}

func TestGuestServiceStateParseIncomplete(t *testing.T) {
	cases := [][]byte{
		nil,
		{},
		[]byte("LoadState=loaded\n"),
		[]byte(
			strings.TrimSuffix(
				guestServiceStateTestClean,
				"\n",
			),
		),
	}

	for i, data := range cases {
		observed, err := parseGuestServiceState(data)

		if !errors.Is(err, errGuestServiceStateUnavailable) ||
			observed != (guestServiceState{}) {
			t.Fatalf("incomplete service state %d accepted: %+v, %v", i, observed, err)
		}
	}
}

func TestGuestServiceStateParseOversized(t *testing.T) {
	data := []byte(
		guestServiceStateTestClean +
			strings.Repeat(
				"x",
				guestServiceStateMaxBytes,
			),
	)

	observed, err := parseGuestServiceState(data)

	if !errors.Is(err, errGuestServiceStateUnavailable) ||
		observed != (guestServiceState{}) {
		t.Fatalf("oversized service observation accepted: %+v, %v", observed, err)
	}
}
