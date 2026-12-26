package list

import "example.com/app/internal/platform/op"

type Args struct {
	Limit *op.Limit `json:"limit,omitempty"`
	Tag   string    `json:"tag,omitempty"`
}

type Out struct {
	Notes []string `json:"notes"`
}
