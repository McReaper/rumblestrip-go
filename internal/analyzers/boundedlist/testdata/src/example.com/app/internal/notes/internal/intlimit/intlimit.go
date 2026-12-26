package intlimit

type Args struct {
	Limit *int `json:"limit,omitempty"`
}

type Out struct {
	Notes []string `json:"notes"` // want `S8: Out\.Notes is a list, and Args has no op\.Limit`
}
