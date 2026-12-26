package s8rowscase

type Args struct {
	Text string `json:"text"`
}

type Row struct {
	ID string `json:"id"`
}

type Out []Row
