package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"

	"go.yaml.in/yaml/v3"
)

// Load reads a configuration file and returns validated,
// compiled virtual machine policy assignments.
func Load(path string) (Assignments, error) {
	compiled, err := LoadCompiled(path)
	if err != nil {
		return Assignments{}, err
	}

	return compiled.Assignments(), nil
}

// LoadCompiled loads and validates the complete configuration.
func LoadCompiled(path string) (CompiledConfig, error) {
	// The configuration path belongs to the local operator, not to the guest.
	file, err := os.Open(path) // #nosec G304 -- Operator-selected configuration file.
	if err != nil {
		return CompiledConfig{}, fmt.Errorf(
			"open configuration: %w",
			err,
		)
	}

	compiled, err := DecodeCompiled(file)
	closeErr := file.Close()
	if err != nil {
		return CompiledConfig{}, fmt.Errorf(
			"configuration %q: %w",
			path,
			errors.Join(err, closeErr),
		)
	}

	if closeErr != nil {
		return CompiledConfig{}, fmt.Errorf(
			"close configuration %q: %w",
			path,
			closeErr,
		)
	}

	return compiled, nil
}

// Decode reads exactly one YAML configuration document,
// validates it, and compiles its virtual machine assignments.
//
// Unknown fields, explicit null values, and invalid
// configurations are rejected.
func Decode(reader io.Reader) (Assignments, error) {
	compiled, err := DecodeCompiled(reader)
	if err != nil {
		return Assignments{}, err
	}

	return compiled.Assignments(), nil
}

// DecodeCompiled validates exactly one YAML configuration
// document and compiles all configuration sections.
func DecodeCompiled(reader io.Reader) (CompiledConfig, error) {
	data, err := io.ReadAll(reader)
	if err != nil {
		return CompiledConfig{}, fmt.Errorf(
			"read configuration: %w",
			err,
		)
	}

	// Validate the YAML representation before typed decoding.
	// Typed YAML decoding may silently discard null sequence
	// elements, changing the meaning of destination rules.
	var document yaml.Node

	if err := yaml.Unmarshal(data, &document); err != nil {
		return CompiledConfig{}, fmt.Errorf(
			"decode configuration: %w",
			err,
		)
	}

	if err := rejectNullValues(&document); err != nil {
		return CompiledConfig{}, fmt.Errorf(
			"validate YAML structure: %w",
			err,
		)
	}

	var cfg Config

	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)

	if err := decoder.Decode(&cfg); err != nil {
		return CompiledConfig{}, fmt.Errorf(
			"decode configuration: %w",
			err,
		)
	}

	var additional any

	err = decoder.Decode(&additional)

	switch {
	case errors.Is(err, io.EOF):
		// Exactly one YAML document was provided.

	case err == nil:
		return CompiledConfig{}, fmt.Errorf(
			"multiple YAML documents are not supported",
		)

	default:
		return CompiledConfig{}, fmt.Errorf(
			"invalid trailing YAML content: %w",
			err,
		)
	}

	compiled, err := cfg.Compile()
	if err != nil {
		return CompiledConfig{}, fmt.Errorf(
			"validate configuration: %w",
			err,
		)
	}

	return compiled, nil
}

// rejectNullValues rejects YAML null scalars before typed
// decoding can discard them.
//
// Optional configuration fields must be omitted rather
// than assigned null values. Empty sequences and mappings
// remain supported.
func rejectNullValues(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode &&
		node.ShortTag() == "!!null" {
		return fmt.Errorf(
			"null value at line %d, column %d",
			node.Line,
			node.Column,
		)
	}

	for _, child := range node.Content {
		if err := rejectNullValues(child); err != nil {
			return err
		}
	}

	return nil
}
