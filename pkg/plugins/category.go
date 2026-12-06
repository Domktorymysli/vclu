package plugins

import (
	"encoding/json"
	"slices"
)

// Categories a plugin's author picks from in plugin.json and plugins.json, in the panel's order.
var Categories = []string{"devices", "energy", "security", "notifications", "dashboards", "apps", "tools"}

// CategoryOther: a missing, unknown or differently cased category.
const CategoryOther = "other"

// Category is the "category" of plugin.json or of an index entry; a value that is not a
// string reads as none, so the field never refuses a plugin or an index.
type Category string

func (c *Category) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) != nil {
		s = ""
	}
	*c = Category(s)
	return nil
}

// Name is the category as the panel groups it: one of Categories or CategoryOther.
func (c Category) Name() string {
	if slices.Contains(Categories, string(c)) {
		return string(c)
	}
	return CategoryOther
}
