package profile

import (
	"bytes"
	"errors"
	"fmt"
	"io"

	"go.yaml.in/yaml/v3"
)

const maxYAMLDepth = 16

var errProfileYAML = fmt.Errorf(
	"%w: invalid YAML structure",
	ErrInvalidProfile,
)

// parseProfileYAML validates a bounded YAML document and returns its root.
func parseProfileYAML(data []byte) (*yaml.Node, error) {
	decoder := yaml.NewDecoder(bytes.NewReader(data))

	var document yaml.Node

	if err := decoder.Decode(&document); err != nil {
		return nil, errProfileYAML
	}

	if document.Kind != yaml.DocumentNode ||
		len(document.Content) != 1 {
		return nil, errProfileYAML
	}

	root := document.Content[0]

	if root.Kind != yaml.MappingNode {
		return nil, errProfileYAML
	}

	var additional yaml.Node

	if err := decoder.Decode(&additional); !errors.Is(err, io.EOF) {
		return nil, errProfileYAML
	}

	if !validYAMLNode(root, 1) {
		return nil, errProfileYAML
	}

	return root, nil
}

// validYAMLNode validates the supported profile node representation.
func validYAMLNode(node *yaml.Node, depth int) bool {
	if depth > maxYAMLDepth || node.Anchor != "" {
		return false
	}

	switch node.Kind {
	case yaml.MappingNode:
		return validYAMLMapping(node, depth)

	case yaml.SequenceNode:
		if node.ShortTag() != "!!seq" {
			return false
		}

		for _, child := range node.Content {
			if !validYAMLNode(child, depth+1) {
				return false
			}
		}

		return true

	case yaml.ScalarNode:
		switch node.ShortTag() {
		case "!!str", "!!int":
			return true
		default:
			return false
		}

	default:
		return false
	}
}

// validYAMLMapping rejects unsupported and repeated mapping keys.
func validYAMLMapping(node *yaml.Node, depth int) bool {
	if node.ShortTag() != "!!map" ||
		len(node.Content)%2 != 0 {
		return false
	}

	seen := make(map[string]struct{}, len(node.Content)/2)

	for i := 0; i < len(node.Content); i += 2 {
		key := node.Content[i]
		value := node.Content[i+1]

		if !validYAMLNode(key, depth+1) ||
			key.Kind != yaml.ScalarNode ||
			key.ShortTag() != "!!str" ||
			key.Value == "" ||
			key.Value == "<<" {
			return false
		}

		if _, exists := seen[key.Value]; exists {
			return false
		}

		seen[key.Value] = struct{}{}

		if !validYAMLNode(value, depth+1) {
			return false
		}
	}

	return true
}
