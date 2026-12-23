package profile

import (
	"bytes"
	"fmt"

	"go.yaml.in/yaml/v3"
)

var errProfileFields = fmt.Errorf(
	"%w: invalid profile fields",
	ErrInvalidProfile,
)

type declaredString string

type declaredInteger int64

type declaredProfile struct {
	SchemaVersion *declaredInteger `yaml:"schemaVersion"`
	Role          declaredString   `yaml:"role"`
	Mode          declaredString   `yaml:"mode"`

	Host   *declaredHost   `yaml:"host"`
	Guest  *declaredGuest  `yaml:"guest"`
	Verify *declaredVerify `yaml:"verify"`
}

type declaredHost struct {
	ArtifactDirectory declaredString        `yaml:"artifactDirectory"`
	ExpectedRevision  declaredString        `yaml:"expectedRevision"`
	ProductionConfig  declaredString        `yaml:"productionConfig"`
	Evidence          *declaredHostEvidence `yaml:"evidence"`
}

type declaredHostEvidence struct {
	ConsoleLog declaredString `yaml:"consoleLog"`
	FileLog    declaredString `yaml:"fileLog"`
}

type declaredGuest struct {
	ReportDirectory declaredString        `yaml:"reportDirectory"`
	Network         *declaredGuestNetwork `yaml:"network"`
	Probes          *declaredGuestProbes  `yaml:"probes"`
}

type declaredGuestNetwork struct {
	Interface declaredString   `yaml:"interface"`
	Address   declaredString   `yaml:"address"`
	Gateway   *declaredGateway `yaml:"gateway"`
}

type declaredGateway struct {
	Address declaredString `yaml:"address"`
	Name    declaredString `yaml:"name"`
}

type declaredGuestProbes struct {
	DNS *declaredDNS `yaml:"dns"`
	TCP *declaredTCP `yaml:"tcp"`
	UDP *declaredUDP `yaml:"udp"`
}

type declaredDNS struct {
	FQDN          declaredString   `yaml:"fqdn"`
	ExpectedIPv4  declaredString   `yaml:"expectedIPv4"`
	ExpectedRCode *declaredInteger `yaml:"expectedRCode"`
}

type declaredTCP struct {
	Allowed []declaredString `yaml:"allowed"`
	Denied  declaredString   `yaml:"denied"`
}

type declaredUDP struct {
	Echo    declaredString `yaml:"echo"`
	Allowed declaredString `yaml:"allowed"`
	Denied  declaredString `yaml:"denied"`
}

type declaredVerify struct {
	ArtifactDirectory      declaredString `yaml:"artifactDirectory"`
	HostEvidenceDirectory  declaredString `yaml:"hostEvidenceDirectory"`
	GuestEvidenceDirectory declaredString `yaml:"guestEvidenceDirectory"`
	ExpectedRevision       declaredString `yaml:"expectedRevision"`
}

// decodeDeclaredProfile decodes a structurally valid profile declaration.
func decodeDeclaredProfile(data []byte) (declaredProfile, error) {
	if _, err := parseProfileYAML(data); err != nil {
		return declaredProfile{}, err
	}

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	var result declaredProfile

	if err := decoder.Decode(&result); err != nil {
		return declaredProfile{}, errProfileFields
	}

	return result, nil
}

// UnmarshalYAML accepts only explicitly string-typed YAML scalar nodes.
func (value *declaredString) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode ||
		node.ShortTag() != "!!str" {
		return errProfileFields
	}

	*value = declaredString(node.Value)
	return nil
}

// UnmarshalYAML accepts only integer-typed YAML scalar nodes.
func (value *declaredInteger) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode ||
		node.ShortTag() != "!!int" {
		return errProfileFields
	}

	var number int64

	if err := node.Decode(&number); err != nil {
		return errProfileFields
	}

	*value = declaredInteger(number)
	return nil
}
