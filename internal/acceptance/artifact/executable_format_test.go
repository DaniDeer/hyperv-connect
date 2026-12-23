package artifact

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

const (
	fixturePEOffset      = 0x80
	fixtureCOFFOffset    = fixturePEOffset + 4
	fixtureOptionalStart = fixtureCOFFOffset + 20
)

// windowsExecutableFixture constructs a synthetic PE image
// independently of the production executable format parser.
//
// Numeric format identifiers and field offsets are
// intentionally expressed directly in the fixture.
func windowsExecutableFixture(
	machine uint16,
	magic uint16,
	characteristics uint16,
) []byte {
	data := make([]byte, 1024)

	put16 := func(offset int, value uint16) {
		binary.LittleEndian.PutUint16(
			data[offset:offset+2],
			value,
		)
	}

	put32 := func(offset int, value uint32) {
		binary.LittleEndian.PutUint32(
			data[offset:offset+4],
			value,
		)
	}

	copy(data[:2], "MZ")

	put32(0x3c, fixturePEOffset)

	copy(
		data[fixturePEOffset:fixturePEOffset+4],
		"PE\x00\x00",
	)

	optionalSize := 240
	directoryCountOffset := 108

	if magic == 0x010b {
		optionalSize = 224
		directoryCountOffset = 92
	}

	put16(fixtureCOFFOffset, machine)
	put16(fixtureCOFFOffset+2, 1)
	put16(fixtureCOFFOffset+16, uint16(optionalSize))
	put16(fixtureCOFFOffset+18, characteristics)

	optional := fixtureOptionalStart

	put16(optional, magic)
	put32(optional+4, 512)
	put32(optional+16, 0x1000)
	put32(optional+20, 0x1000)
	put32(optional+32, 0x1000)
	put32(optional+36, 0x200)
	put32(optional+56, 0x2000)
	put32(optional+60, 0x200)
	put16(optional+68, 3)

	put32(
		optional+directoryCountOffset,
		16,
	)

	section := optional + optionalSize

	copy(data[section:section+8], ".text")

	put32(section+8, 1)
	put32(section+12, 0x1000)
	put32(section+16, 0x200)
	put32(section+20, 0x200)
	put32(section+36, 0x60000020)

	data[0x200] = 0xc3

	return data
}

func TestValidateWindowsExecutableValid(t *testing.T) {
	tests := []struct {
		name            string
		characteristics uint16
	}{
		{
			name:            "AMD64 executable image",
			characteristics: 0x0002,
		},
		{
			name:            "AMD64 large address aware executable",
			characteristics: 0x0022,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			data := windowsExecutableFixture(
				0x8664,
				0x020b,
				test.characteristics,
			)

			reader := bytes.NewReader(data)

			if err := validateWindowsExecutable(reader); err != nil {
				t.Fatalf(
					"validateWindowsExecutable() failed: %v",
					err,
				)
			}

			if position, err := reader.Seek(0, io.SeekCurrent); err != nil ||
				position != 0 {
				t.Errorf(
					"reader position = %d, error = %v; want zero position",
					position,
					err,
				)
			}

			signature := make([]byte, 2)

			if _, err := reader.ReadAt(signature, 0); err != nil {
				t.Fatalf("reader unavailable after validation: %v", err)
			}

			if string(signature) != "MZ" {
				t.Errorf(
					"reader signature = %q, want MZ",
					signature,
				)
			}
		})
	}
}

func TestValidateWindowsExecutableInvalid(t *testing.T) {
	validFixture := func() []byte {
		return windowsExecutableFixture(
			0x8664,
			0x020b,
			0x0022,
		)
	}

	invalidDOS := validFixture()
	invalidDOS[0] = 'X'

	invalidPESignature := validFixture()
	invalidPESignature[fixturePEOffset] = 'X'

	invalidPEOffset := validFixture()
	binary.LittleEndian.PutUint32(
		invalidPEOffset[0x3c:0x40],
		0x7fffffff,
	)

	invalidMagic := validFixture()
	binary.LittleEndian.PutUint16(
		invalidMagic[fixtureOptionalStart:fixtureOptionalStart+2],
		0xffff,
	)

	missingOptionalHeader := validFixture()
	binary.LittleEndian.PutUint16(
		missingOptionalHeader[fixtureCOFFOffset+16:fixtureCOFFOffset+18],
		0,
	)

	missingSections := validFixture()
	binary.LittleEndian.PutUint16(
		missingSections[fixtureCOFFOffset+2:fixtureCOFFOffset+4],
		0,
	)

	tests := []struct {
		name string
		data []byte
	}{
		{
			name: "empty executable",
			data: nil,
		},
		{
			name: "non executable text",
			data: []byte("not an executable"),
		},
		{
			name: "ELF signature",
			data: []byte("\x7fELF"),
		},
		{
			name: "invalid DOS signature",
			data: invalidDOS,
		},
		{
			name: "invalid PE signature",
			data: invalidPESignature,
		},
		{
			name: "invalid PE offset",
			data: invalidPEOffset,
		},
		{
			name: "truncated DOS header",
			data: validFixture()[:32],
		},
		{
			name: "truncated COFF header",
			data: validFixture()[:fixtureCOFFOffset+10],
		},
		{
			name: "truncated optional header",
			data: validFixture()[:fixtureOptionalStart+16],
		},
		{
			name: "missing optional header",
			data: missingOptionalHeader,
		},
		{
			name: "invalid optional header magic",
			data: invalidMagic,
		},
		{
			name: "COFF without DOS and PE headers",
			data: validFixture()[fixtureCOFFOffset:],
		},
		{
			name: "missing sections",
			data: missingSections,
		},
		{
			name: "x86 executable",
			data: windowsExecutableFixture(
				0x014c,
				0x010b,
				0x0002,
			),
		},
		{
			name: "ARM64 executable",
			data: windowsExecutableFixture(
				0xaa64,
				0x020b,
				0x0002,
			),
		},
		{
			name: "AMD64 with PE32 header",
			data: windowsExecutableFixture(
				0x8664,
				0x010b,
				0x0002,
			),
		},
		{
			name: "AMD64 DLL image",
			data: windowsExecutableFixture(
				0x8664,
				0x020b,
				0x2002,
			),
		},
		{
			name: "missing executable image flag",
			data: windowsExecutableFixture(
				0x8664,
				0x020b,
				0x0020,
			),
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			err := validateWindowsExecutable(
				bytes.NewReader(test.data),
			)

			if !errors.Is(err, errInvalidWindowsExecutable) {
				t.Errorf(
					"validateWindowsExecutable() error = %v, want %v",
					err,
					errInvalidWindowsExecutable,
				)
			}
		})
	}
}

func TestValidateWindowsExecutableMissingReader(t *testing.T) {
	err := validateWindowsExecutable(nil)

	if !errors.Is(err, errInvalidWindowsExecutable) {
		t.Errorf(
			"validateWindowsExecutable(nil) error = %v, want %v",
			err,
			errInvalidWindowsExecutable,
		)
	}
}
