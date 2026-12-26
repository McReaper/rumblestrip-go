package main

import (
	"fmt"
	"io"
	"strings"
	"unicode/utf8"
)

func preview(text string, width int) string {
	if utf8.RuneCountInString(text) <= width {
		return text
	}
	return string([]rune(text)[:width-1]) + "…"
}

func wordCount(text string) int {
	return len(strings.Fields(text))
}

func printSummary(out io.Writer, texts []string) error {
	for _, t := range texts {
		if _, err := fmt.Fprintf(out, "%3d %s\n", wordCount(t), preview(t, 40)); err != nil {
			return err
		}
	}
	return nil
}
