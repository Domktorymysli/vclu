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

var userFeatureType = regexp.MustCompile(`^_type\["([A-Za-z_][A-Za-z0-9_]*)"\]\s*=\s*"(number|string|boolean)"`)

// ParseUserFeatures lists the user features om.lua declares (`_type["name"] = "number"`
// next to `name = 0 -- number`), in their order.
func ParseUserFeatures(content string) []UserFeature {
	var out []UserFeature
	seen := map[string]bool{}
	for _, line := range strings.Split(content, "\n") {
		m := userFeatureType.FindStringSubmatch(strings.TrimSpace(line))
		if m == nil || seen[m[1]] {
			continue
		}
		seen[m[1]] = true
		out = append(out, UserFeature{Name: m[1], Type: m[2]})
	}
	return out
}
