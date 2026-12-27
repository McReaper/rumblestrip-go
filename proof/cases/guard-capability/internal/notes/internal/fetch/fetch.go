// Package fetch reads a note's name from the web.
package fetch

import "web.example/lib"

// Name returns the name the addresses give, of those the list holds, a
// line each.
func Name(addresses string) (string, error) {
	v, err := lib.Get[struct {
		Name string `json:"name"`
	}]([]byte(addresses))
	return v.Name, err
}
