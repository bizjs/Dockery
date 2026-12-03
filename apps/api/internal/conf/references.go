package conf

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

func resolveConfigReferences(node *yaml.Node, values map[string]any) error {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!str" {
		value, err := expandReferences(node.Value, values, nil)
		if err != nil {
			return err
		}
		node.Value = value
	}
	for i, child := range node.Content {
		if node.Kind == yaml.MappingNode && i%2 == 0 {
			continue
		}
		if err := resolveConfigReferences(child, values); err != nil {
			if node.Kind == yaml.MappingNode {
				return fmt.Errorf("%s: %w", node.Content[i-1].Value, err)
			}
			return err
		}
	}
	return nil
}

func expandReferences(value string, values map[string]any, chain []string) (string, error) {
	if !strings.Contains(value, "${") {
		return value, nil
	}
	var result strings.Builder
	for {
		prefix, rest, found := strings.Cut(value, "${")
		result.WriteString(prefix)
		if !found {
			return result.String(), nil
		}
		expr, tail, closed := strings.Cut(rest, "}")
		if !closed || strings.Contains(expr, "${") {
			return "", fmt.Errorf("invalid configuration reference")
		}
		key, fallback, hasFallback := strings.Cut(strings.TrimSpace(expr), ":")
		if key == "" {
			return "", fmt.Errorf("empty configuration reference")
		}
		replacement, err := resolveReference(values, key, fallback, hasFallback, chain)
		if err != nil {
			return "", err
		}
		result.WriteString(replacement)
		value = tail
	}
}

func resolveReference(values map[string]any, key, fallback string, hasFallback bool, chain []string) (string, error) {
	if slices.Contains(chain, key) {
		return "", fmt.Errorf("cyclic configuration reference %q", key)
	}
	ref, found := lookupReference(values, key)
	if !found {
		if hasFallback {
			return fallback, nil
		}
		return "", fmt.Errorf("unresolved configuration reference %q", key)
	}
	switch value := ref.(type) {
	case string:
		return expandReferences(value, values, append(chain, key))
	case bool, int, int64, uint64, float64, time.Time:
		return fmt.Sprint(value), nil
	default:
		return "", fmt.Errorf("configuration reference %q must point to a scalar value", key)
	}
}

func lookupReference(values map[string]any, key string) (any, bool) {
	for {
		part, rest, nested := strings.Cut(key, ".")
		value, found := values[part]
		if !found || !nested {
			return value, found
		}
		group, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		values, key = group, rest
	}
}
