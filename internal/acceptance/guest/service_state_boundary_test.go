package guest

import (
	"bytes"
	"errors"
	"strings"
	"testing"
)

func TestGuestServiceStateValueBoundaries(t *testing.T) {
	cases := []struct {
		value string
		valid bool
	}{
		{
			value: "x",
			valid: true,
		},
		{
			value: "future2",
			valid: true,
		},
		{
			value: "future-2-state",
			valid: true,
		},
		{
			value: "",
		},
		{
			value: "2state",
		},
		{
			value: "-state",
		},
		{
			value: "State",
		},
		{
			value: "future_state",
		},
		{
			value: "future.state",
		},
		{
			value: "future state",
		},
		{
			value: "state\x00",
		},
		{
			value: "状态",
		},
	}

	for _, tc := range cases {
		t.Run(tc.value, func(t *testing.T) {
			if validGuestServiceStateValue(tc.value) != tc.valid {
				t.Fatalf("unexpected state identifier validity: %q", tc.value)
			}
		})
	}
}

func TestGuestServiceStateParseExactSize(t *testing.T) {
	value := strings.Repeat(
		"x",
		guestServiceStateMaxBytes-
			len(guestServiceStateTestClean)+
			len("success"),
	)

	data := []byte(
		strings.Replace(
			guestServiceStateTestClean,
			"Result=success",
			"Result="+value,
			1,
		),
	)

	if len(data) != guestServiceStateMaxBytes {
		t.Fatal("incorrect exact-size service state fixture")
	}

	observed, err := parseGuestServiceState(data)

	expected := guestServiceStateTestExpected()
	expected.result = value

	if err != nil ||
		observed != expected {
		t.Fatalf("exact-size service state rejected: %v", err)
	}

	if err := validateGuestServiceStopped(
		observed,
	); !errors.Is(err, errGuestServiceNotStopped) {
		t.Fatalf("unfamiliar result accepted as successful: %v", err)
	}
}

func TestGuestServiceStateParseOversizedValidStructure(t *testing.T) {
	value := strings.Repeat(
		"x",
		guestServiceStateMaxBytes-
			len(guestServiceStateTestClean)+
			len("success")+1,
	)

	data := []byte(
		strings.Replace(
			guestServiceStateTestClean,
			"Result=success",
			"Result="+value,
			1,
		),
	)

	if len(data) != guestServiceStateMaxBytes+1 {
		t.Fatal("incorrect oversized service state fixture")
	}

	observed, err := parseGuestServiceState(data)

	if !errors.Is(err, errGuestServiceStateUnavailable) ||
		observed != (guestServiceState{}) {
		t.Fatalf("oversized valid structure accepted: %v", err)
	}
}

func TestGuestServiceStateDuplicateReplacingProperty(t *testing.T) {
	data := strings.Replace(
		guestServiceStateTestClean,
		"SubState=dead",
		"ActiveState=inactive",
		1,
	)

	observed, err := parseGuestServiceState(
		[]byte(data),
	)

	if !errors.Is(err, errGuestServiceStateUnavailable) ||
		observed != (guestServiceState{}) {
		t.Fatalf("duplicate replacing required property accepted: %+v, %v", observed, err)
	}
}

func TestGuestServiceStateCaseSensitiveProperty(t *testing.T) {
	data := strings.Replace(
		guestServiceStateTestClean,
		"LoadState=",
		"loadState=",
		1,
	)

	observed, err := parseGuestServiceState(
		[]byte(data),
	)

	if !errors.Is(err, errGuestServiceStateUnavailable) ||
		observed != (guestServiceState{}) {
		t.Fatalf("incorrect property identity accepted: %+v, %v", observed, err)
	}
}

func TestGuestServiceStateInputIsolation(t *testing.T) {
	data := []byte(guestServiceStateTestClean)

	original := bytes.Clone(data)

	observed, err := parseGuestServiceState(data)
	if err != nil {
		t.Fatal(err)
	}

	if !bytes.Equal(data, original) {
		t.Fatal("service state parser modified input")
	}

	clear(data)

	if observed != guestServiceStateTestExpected() {
		t.Fatalf("service state aliases mutable input: %+v", observed)
	}
}

func TestGuestServiceStateStrictStoppedIdentity(t *testing.T) {
	state := guestServiceStateTestExpected()
	state.result = "Success"

	err := validateGuestServiceStopped(state)

	if !errors.Is(err, errGuestServiceNotStopped) {
		t.Fatalf("noncanonical success result accepted: %v", err)
	}
}
