package config

import "gopkg.in/yaml.v3"

// rawKey reports whether the raw file names a section's key: a value the
// decoder cannot tell from its zero (an explicit `0`) keeps its meaning.
func rawKey(top map[string]yaml.Node, section, key string) bool {
	node, ok := top[section]
	if !ok || node.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if node.Content[i].Value == key {
			return true
		}
	}
	return false
}
