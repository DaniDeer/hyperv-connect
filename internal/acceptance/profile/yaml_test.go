package profile

import (
	"errors"
	"strings"
	"testing"

	"go.yaml.in/yaml/v3"
)

func TestParseProfileYAMLValid(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{
			name:  "mapping",
			input: "schemaVersion: 1\nrole: guest\n",
		},
		{
			name:  "nested_mapping",
			input: "guest:\n  network:\n    interface: hvconnect0\n",
		},
		{
			name:  "sequence",
			input: "allowed:\n  - first\n  - second\n",
		},
		{
			name:  "empty_mapping",
			input: "{}\n",
		},
		{
			name:  "empty_sequence_value",
			input: "allowed: []\n",
		},
		{
			name:  "comments",
			input: "# profile\nrole: host # role\n",
		},
		{
			name:  "explicit_document_boundaries",
			input: "---\nrole: guest\n...\n",
		},
		{
			name:  "supported_explicit_tags",
			input: "role: !!str guest\nschemaVersion: !!int 1\n",
		},
		{
			name:  "flow_mapping",
			input: "{role: guest, schemaVersion: 1}\n",
		},
		{
			name:  "quoted_null_string",
			input: "value: \"null\"\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root, err := parseProfileYAML([]byte(test.input))

			if err != nil {
				t.Fatalf("parseProfileYAML() failed: %v", err)
			}

			if root == nil {
				t.Fatal("expected a validated YAML root")
			}

			if root.Kind != yaml.MappingNode {
				t.Errorf("unexpected root node kind: %d", root.Kind)
			}
		})
	}
}

func TestParseProfileYAMLInvalid(t *testing.T) {
	tests := []struct {
		name  string
		input string
	}{
		{"empty_input", ""},
		{"comments_only", "# comment\n"},
		{"empty_document", "---\n"},
		{"scalar_root", "guest\n"},
		{"sequence_root", "- host\n- guest\n"},
		{"malformed_yaml", "role: [guest\n"},
		{"multiple_documents", "role: host\n---\nrole: guest\n"},
		{"additional_empty_document", "role: host\n---\n"},
		{"malformed_trailing_document", "role: host\n---\n["},
		{"duplicate_key", "role: host\nrole: guest\n"},
		{"duplicate_quoted_key", "role: host\n\"role\": guest\n"},
		{"duplicate_nested_key", "guest:\n  mode: a\n  mode: b\n"},
		{"explicit_null", "guest: null\n"},
		{"implicit_null", "guest:\n"},
		{"null_shorthand", "guest: ~\n"},
		{"null_sequence_element", "allowed: [first, null]\n"},
		{"anchored_value", "role: &role guest\n"},
		{"anchored_key", "&key role: guest\n"},
		{"alias", "first: &value host\nsecond: *value\n"},
		{"undefined_alias", "role: *undefined\n"},
		{"merge_key", "guest:\n  <<: {mode: standard}\n"},
		{"quoted_merge_key", "\"<<\": {role: guest}\n"},
		{"custom_scalar_tag", "role: !custom guest\n"},
		{"custom_mapping_tag", "guest: !custom {mode: standard}\n"},
		{"custom_sequence_tag", "allowed: !custom [first, second]\n"},
		{"boolean_scalar", "value: true\n"},
		{"floating_point_scalar", "value: 1.5\n"},
		{"timestamp_scalar", "value: 2026-12-23\n"},
		{"integer_key", "1: guest\n"},
		{"null_key", "null: guest\n"},
		{"empty_string_key", "\"\": guest\n"},
		{"complex_mapping_key", "? [first, second]\n: guest\n"},
		{"mapping_tag_on_sequence", "value: !!map [first]\n"},
		{"sequence_tag_on_mapping", "value: !!seq {key: first}\n"},
		{"mapping_tag_on_scalar", "value: !!map first\n"},
		{
			"sensitive_malformed_input",
			"nonpublic-profile-key: [nonpublic-profile-value\n",
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			root, err := parseProfileYAML([]byte(test.input))

			if !errors.Is(err, errProfileYAML) {
				t.Fatalf("unexpected error: %v", err)
			}

			if !errors.Is(err, ErrInvalidProfile) {
				t.Error("expected invalid profile classification")
			}

			if root != nil {
				t.Error("invalid YAML returned a partial structure")
			}

			if strings.Contains(err.Error(), "nonpublic-profile") {
				t.Error("YAML diagnostic exposed private information")
			}
		})
	}
}

func TestParseProfileYAMLDepth(t *testing.T) {
	nested := func(sequenceDepth int) []byte {
		return []byte(
			"value: " +
				strings.Repeat("[", sequenceDepth) +
				"item" +
				strings.Repeat("]", sequenceDepth),
		)
	}

	t.Run("exact_depth_limit", func(t *testing.T) {
		root, err := parseProfileYAML(nested(14))

		if err != nil {
			t.Fatalf("parseProfileYAML() failed: %v", err)
		}

		if root == nil {
			t.Fatal("expected validated root at the depth limit")
		}
	})

	t.Run("above_depth_limit", func(t *testing.T) {
		root, err := parseProfileYAML(nested(15))

		if !errors.Is(err, errProfileYAML) {
			t.Fatalf("unexpected error: %v", err)
		}

		if root != nil {
			t.Error("excessively nested input returned partial data")
		}
	})
}
