package networkprobe

import "testing"

func TestProbeSettingsValidationExternal(t *testing.T) {
	settings := newExternalPhaseTestFixture(
		t,
		externalProbeInitial,
		false,
	).settings

	if !settings.Valid() {
		t.Fatal("valid external probe settings rejected")
	}

	settings.DNSRCode = 16

	if settings.Valid() {
		t.Fatal("invalid DNS response code accepted")
	}
}

func TestProbeSettingsValidationLocal(t *testing.T) {
	settings := newLocalConnectivityTestFixture(t).settings

	if !settings.Valid() {
		t.Fatal("valid local connectivity settings rejected")
	}

	settings.Gateway = settings.Source

	if settings.Valid() {
		t.Fatal("conflicting source and gateway accepted")
	}
}

func TestProbeSettingsValidationInvalid(t *testing.T) {
	if (ExternalProbeSettings{}).Valid() {
		t.Fatal("empty external probe settings accepted")
	}

	if (LocalConnectivitySettings{}).Valid() {
		t.Fatal("empty local connectivity settings accepted")
	}
}
