package m11case

import (
	"context"
	"net/http"
)

func Root() context.Context {
	return context.TODO()
}

func Senders() []any {
	return []any{http.DefaultClient, http.Post, http.PostForm, http.Head}
}
