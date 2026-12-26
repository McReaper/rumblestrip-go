package winadd

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/McReaper/rumblestrip-go/template/pkg/slug"
)

const maxTitleRunes = 80

// Title is the domain's title, typed again here.
type Title string

var (
	errEmptyTitle    = errors.New("the title is empty")
	errNoSlugInTitle = errors.New("the title has no letter or digit to name the note by")
)

// CheckTitle is the domain's ParseTitle, written again in a package only Windows builds.
func CheckTitle(s string) (Title, error) {
	t := strings.TrimSpace(s)
	if t == "" {
		return "", errEmptyTitle
	}
	if n := utf8.RuneCountInString(t); n > maxTitleRunes {
		return "", fmt.Errorf("the title has %d characters, the limit is %d", n, maxTitleRunes)
	}
	if slug.Make(t) == "" {
		return "", errNoSlugInTitle
	}
	return Title(t), nil
}
