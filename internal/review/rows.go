package review

import (
	"slices"
	"strings"
)

// LabelLines are labels, as Sheet.Labels gives them, as a step reads
// them, a line each, by name: +name to add the label, -name to remove it.
//
// WHY: the names are sorted from a slice, not through maps.Keys: capslock
// can't follow an iterator, and would give the package every power.
func LabelLines(labels map[string]bool) string {
	names := make([]string, 0, len(labels))
	for name := range labels {
		names = append(names, name)
	}
	slices.Sort(names)
	var b strings.Builder
	for _, name := range names {
		sign := "-"
		if labels[name] {
			sign = "+"
		}
		b.WriteString(sign + name + "\n")
	}
	return b.String()
}

// Row is one item of the sheet, as rumblestrip review --json writes it: its
// section, the spec's by kind of change, or the approval or information
// one, and the file, the line and the text to read there.
type Row struct {
	Section string `json:"section"`
	File    string `json:"file"`
	Line    int    `json:"line"`
	Text    string `json:"text"`
}

// Rows are the sheet's items, the spec's first, then what the owner
// approves, then what they may read.
func (s Sheet) Rows() []Row {
	rows := []Row{}
	add := func(section string, items []Item) {
		for _, it := range items {
			rows = append(rows, Row{Section: section, File: it.File, Line: it.Line, Text: it.Text})
		}
	}
	for _, c := range s.Spec {
		rows = append(rows, Row{Section: "spec-" + string(c.Kind), File: c.File, Line: c.Line, Text: c.Name})
	}
	add("approval", s.Approval)
	add("information", s.Info)
	return rows
}
