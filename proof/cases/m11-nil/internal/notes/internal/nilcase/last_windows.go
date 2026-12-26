package nilcase

func Last(items []*Item) *Item {
	if len(items) == 0 {
		return nil
	}
	return items[len(items)-1]
}

func LastName(items []*Item) string {
	return Last(items).Name
}
