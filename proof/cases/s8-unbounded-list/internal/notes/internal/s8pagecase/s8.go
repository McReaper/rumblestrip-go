package s8pagecase

type Args struct {
	Text string `json:"text"`
}

type Page struct {
	Notes []string `json:"notes"`
}

type Out struct {
	Digest []byte `json:"digest"`
	Page   Page   `json:"page"`
}
