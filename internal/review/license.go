package review

import (
	"context"
	"regexp"
	"strings"

	"github.com/McReaper/rumblestrip-go/internal/guard"
	"github.com/McReaper/rumblestrip-go/internal/platform/files"
	"github.com/McReaper/rumblestrip-go/internal/platform/gomod"
)

// WHY: the license is the one thing about a new dependency the owner can
// judge without reading code: a copyleft one, or none, changes what the app
// may become. The common ones are known by a sentence of their text.
func licenses() []struct{ name, text string } {
	return []struct{ name, text string }{
		{"AGPL", "gnu affero general public license"},
		{"LGPL", "gnu lesser general public license"},
		{"GPL", "gnu general public license"},
		{"MPL-2.0", "mozilla public license"},
		{"Apache-2.0", "apache license version 2.0"},
		{"MIT", "permission is hereby granted, free of charge"},
		{"ISC", "permission to use, copy, modify, and/or distribute this software for any purpose"},
		{"BSD-3-Clause", "neither the name of"},
		{"BSD-2-Clause", "redistribution and use in source and binary forms"},
		{"Unlicense", "this is free and unencumbered software released into the public domain"},
		{"CC0-1.0", "cc0 1.0 universal"},
	}
}

// LicenseName names the license whose text is given, or returns "" for one
// Rumblestrip doesn't recognize.
func LicenseName(text string) string {
	plain := strings.ToLower(strings.Join(strings.Fields(text), " "))
	for _, l := range licenses() {
		if strings.Contains(plain, l.text) {
			return l.name
		}
	}
	return ""
}

// WHY: the sheet runs where the network is, in CI's review job, so it reads
// the license there; the guard, which runs in the agent's hooks too, keeps
// to the diff.
func dependencyLicense(ctx context.Context, dir string, f guard.Finding) string {
	module, version := requiredAt(dir, f)
	if module == "" {
		return "its license couldn't be read"
	}
	text, err := gomod.License(ctx, module, version)
	switch {
	case err != nil:
		return "its license couldn't be read"
	case text == "":
		return "no license found"
	case LicenseName(text) == "":
		return "a license Rumblestrip doesn't recognize"
	}
	return LicenseName(text)
}

// WHY: the guard's finding names the go.mod line; the version is on it.
func requiredAt(dir string, f guard.Finding) (module, version string) {
	data, err := files.ReadIn(dir, f.File)
	lines := strings.Split(string(data), "\n")
	if err != nil || f.Line < 1 || f.Line > len(lines) {
		return "", ""
	}
	m := regexp.MustCompile(`^\s*(?:require\s+)?(\S+)\s+(v\S+)`).FindStringSubmatch(lines[f.Line-1])
	if m == nil {
		return "", ""
	}
	return m[1], m[2]
}
