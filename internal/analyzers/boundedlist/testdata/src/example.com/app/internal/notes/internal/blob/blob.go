package blob

import (
	"encoding/json"
	"time"
)

type Args struct {
	Name string `json:"name"`
}

// A tree points at itself, time.Time hides a list in fields no caller
// sees, and JSON leaves out a field tagged "-": none is a list the caller
// gets.
type Tree struct {
	Name string `json:"name"`
	Next *Tree  `json:"next"`
}

type Out struct {
	Data []byte          `json:"data"`
	Raw  json.RawMessage `json:"raw"`
	At   time.Time       `json:"at"`
	Root Tree            `json:"root"`
	Rows []string        `json:"-"`
	rows []string
}
