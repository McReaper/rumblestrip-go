// Package lint holds the configs of the linters Rumblestrip runs, embedded so
// that rumblestrip check applies them whatever an app carries.
package lint

import _ "embed"

// Config is golangci.yml, beside this file.
//
//go:embed golangci.yml
var Config []byte

// Arch is go-arch-lint.yml, beside this file: the layout's components and
// what each may import.
//
//go:embed go-arch-lint.yml
var Arch []byte

// Gitleaks is gitleaks.toml, beside this file: gitleaks' default rules and
// Rumblestrip's sensitive files.
//
//go:embed gitleaks.toml
var Gitleaks []byte
