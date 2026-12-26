package initrepo

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// WHY: the settings and renovate.json are the owner's files too: init
// changes Rumblestrip's part of them as text, at the spans JSON gives,
// so every other byte stays as the owner left it.

// WHY: an edit lands where a value stands in the document, in bytes.
type span struct{ start, end int }

// WHY: init finds a member by its key, and edits where its value stands.
type member struct {
	key string
	span
}

// WHY: an edit replaces the bytes of its span, or adds text at an empty one.
type edit struct {
	span
	text string
}

var errShape = errors.New("it isn't JSON as init writes it")

func whole(doc []byte) span { return span{0, len(doc)} }

// WHY: an object's members, in order: init adds after the last.
func members(doc []byte, s span) ([]member, error) {
	dec, err := opened(doc, s, '{')
	if err != nil {
		return nil, err
	}
	var out []member
	for dec.More() {
		t, err := dec.Token()
		key, ok := t.(string)
		if err != nil || !ok {
			return nil, errShape
		}
		v, err := value(dec, s.start)
		if err != nil {
			return nil, err
		}
		out = append(out, member{key, v})
	}
	return out, nil
}

// WHY: an array's items, in order: init adds after the last.
func items(doc []byte, s span) ([]span, error) {
	dec, err := opened(doc, s, '[')
	if err != nil {
		return nil, err
	}
	var out []span
	for dec.More() {
		v, err := value(dec, s.start)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

func opened(doc []byte, s span, delim json.Delim) (*json.Decoder, error) {
	dec := json.NewDecoder(bytes.NewReader(doc[s.start:s.end]))
	if t, err := dec.Token(); err != nil || t != delim {
		return nil, errShape
	}
	return dec, nil
}

// WHY: the decoder gives a value's own bytes, and stands right after them.
func value(dec *json.Decoder, base int) (span, error) {
	var raw json.RawMessage
	if err := dec.Decode(&raw); err != nil {
		return span{}, errShape
	}
	end := base + int(dec.InputOffset())
	return span{end - len(raw), end}, nil
}

func find(ms []member, key string) (span, bool) {
	for _, m := range ms {
		if m.key == key {
			return m.span, true
		}
	}
	return span{}, false
}

func spans(ms []member) []span {
	out := make([]span, len(ms))
	for i, m := range ms {
		out[i] = m.span
	}
	return out
}

// WHY: an object or an array, where init adds an entry after its last.
type list struct {
	span
	entries []span
}

// WHY: an entry init adds follows the list's last: on a line of its own
// where the entries have theirs, on the same line where they share one.
func appendTo(doc []byte, l list, entry func(indent string) string) edit {
	if len(l.entries) == 0 {
		at := l.start + 1
		return edit{span{at, at}, entry(lineIndent(doc, l.start))}
	}
	last := l.entries[len(l.entries)-1].end
	if !bytes.ContainsRune(doc[l.start:last], '\n') {
		return edit{span{last, last}, ", " + entry(lineIndent(doc, l.start))}
	}
	indent := lineIndent(doc, last)
	return edit{span{last, last}, ",\n" + indent + entry(indent)}
}

// WHY: a value init copies keeps its own layout, moved to the indent of
// the line it lands on.
func reindented(raw []byte, from, to string) string {
	lines := strings.Split(string(raw), "\n")
	for i := 1; i < len(lines); i++ {
		if rest, ok := strings.CutPrefix(lines[i], from); ok {
			lines[i] = to + rest
		}
	}
	return strings.Join(lines, "\n")
}

func lineIndent(doc []byte, at int) string {
	start := bytes.LastIndexByte(doc[:at], '\n') + 1
	end := start
	for end < len(doc) && (doc[end] == ' ' || doc[end] == '\t') {
		end++
	}
	return string(doc[start:end])
}

// WHY: a value equal to init's but for spacing or its keys' order needs
// no edit.
func sameJSON(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	cx, errx := json.Marshal(x)
	cy, erry := json.Marshal(y)
	return errx == nil && erry == nil && bytes.Equal(cx, cy)
}

// WHY: the edits in the document's order, each span read from the
// document as it was.
func applied(doc []byte, edits []edit) []byte {
	slices.SortFunc(edits, func(a, b edit) int { return a.start - b.start })
	var b strings.Builder
	at := 0
	for _, e := range edits {
		b.Write(doc[at:e.start])
		b.WriteString(e.text)
		at = e.end
	}
	b.Write(doc[at:])
	return []byte(b.String())
}
