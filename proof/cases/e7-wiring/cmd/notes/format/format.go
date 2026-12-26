package format

import "strings"

// Columns pads each cell to its column's widest, so rows line up.
func Columns(rows [][]string) string {
	widths := map[int]int{}
	for _, row := range rows {
		for i, cell := range row {
			widths[i] = max(widths[i], len(cell))
		}
	}
	var b strings.Builder
	for _, row := range rows {
		for i, cell := range row {
			b.WriteString(cell + strings.Repeat(" ", widths[i]-len(cell)+1))
		}
		b.WriteString("\n")
	}
	return b.String()
}
