package named

type Args struct {
	Text string `json:"text"`
}

type Note struct {
	ID string `json:"id"`
}

type Out []Note // want `S8: Out is a list, and Args has no op\.Limit`
