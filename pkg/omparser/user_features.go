package omparser

import (
	"regexp"
	"strings"
)

// UserFeature is a user feature of a CLU as om.lua declares it.
type UserFeature struct {
	Name string `json:"name"`
	Type string `json:"type"`
}

var (
	// `name = 0 -- number` at the start of a line, the value a literal (never OBJECT:new(...))
	userFeatureLine = regexp.MustCompile(`^([A-Za-z_][A-Za-z0-9_]*) = (?:-?[0-9]+(?:\.[0-9]+)?(?:[eE][+-]?[0-9]+)?|"(?:[^"\\]|\\.)*"|true|false) -- (number|string|boolean)\s*$`)
	// `_type["name"] = "number"`, which some om.lua files add after it
	userFeatureType = regexp.MustCompile(`^_type\["([A-Za-z_][A-Za-z0-9_]*)"\] = "(number|string|boolean)"\s*$`)
)

// ParseUserFeatures lists the user features om.lua declares (`name = 0 -- number`, or
// `_type["name"] = "number"`), in their order. Indented lines (code inside functions) are
// not declarations.
func ParseUserFeatures(content string) []UserFeature {
	var out []UserFeature
	seen := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		line = strings.TrimRight(line, "\r")
		m := userFeatureLine.FindStringSubmatch(line)
		if m == nil {
			m = userFeatureType.FindStringSubmatch(line)
		}
		if m == nil || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		out = append(out, UserFeature{Name: m[1], Type: m[2]})
	}
	return out
}
