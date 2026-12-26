package nested

type Args struct{}

type Page struct {
	Notes []string `json:"notes"`
}

type Out struct {
	Total int   `json:"total"`
	Page  *Page `json:"page"` // want `S8: Out\.Page\.Notes is a list, and Args has no op\.Limit`
}
