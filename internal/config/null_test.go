package config

import (
	"fmt"
	"strings"
	"testing"
)

const portValidationConfiguration = `
version: 1

connections:
  virtualMachines:
    - id: "11111111-1111-1111-1111-111111111111"
      policy: test

policies:
  test:
    tcp:
      default: deny
      rules:
        - action: allow
          destination: 192.0.2.10
%s
`

func TestDecodePortListValidation(t *testing.T) {
	tests := []struct {
		name      string
		ports     string
		wantError bool
		wantNull  bool
	}{
		{
			name: "omitted ports",
		},
		{
			name:  "empty port list",
			ports: "          ports: []",
		},
		{
			name:  "individual ports",
			ports: "          ports: [443, 8080]",
		},
		{
			name:  "port range",
			ports: `          ports: ["8000-9000"]`,
		},
		{
			name:      "null port list",
			ports:     "          ports: null",
			wantError: true,
			wantNull:  true,
		},
		{
			name:      "implicit null port list",
			ports:     "          ports:",
			wantError: true,
			wantNull:  true,
		},
		{
			name:      "null port element",
			ports:     "          ports: [null]",
			wantError: true,
			wantNull:  true,
		},
		{
			name:      "mixed valid and null ports",
			ports:     "          ports: [443, null]",
			wantError: true,
			wantNull:  true,
		},
		{
			name:      "alternative null representation",
			ports:     "          ports: [~]",
			wantError: true,
			wantNull:  true,
		},
		{
			name:      "implicit null sequence element",
			ports:     "          ports:\n            -",
			wantError: true,
			wantNull:  true,
		},
		{
			name:      "aliased null sequence element",
			ports:     "          ports: [&empty null, *empty]",
			wantError: true,
			wantNull:  true,
		},
		{
			name:      "empty port string",
			ports:     `          ports: [""]`,
			wantError: true,
		},
		{
			name:      "quoted null port",
			ports:     `          ports: ["null"]`,
			wantError: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			input := fmt.Sprintf(
				portValidationConfiguration,
				tt.ports,
			)

			assignments, err := Decode(
				strings.NewReader(input),
			)

			if tt.wantError {
				if err == nil {
					t.Fatal("expected configuration error")
				}

				if assignments.Count() != 0 {
					t.Fatal("invalid configuration authorized a VM")
				}

				if tt.wantNull &&
					!strings.Contains(err.Error(), "null value") {
					t.Fatalf(
						"expected null validation error, got %v",
						err,
					)
				}

				return
			}

			if err != nil {
				t.Fatal(err)
			}

			if assignments.Count() != 1 {
				t.Fatalf(
					"assignment count: got %d, want 1",
					assignments.Count(),
				)
			}
		})
	}
}
