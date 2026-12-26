package s8intcase

type Args struct {
	Limit *int `json:"limit,omitempty"`
}

type Out struct {
	Notes []string `json:"notes"`
}
