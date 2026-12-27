package guard

import (
	"cmp"
	"encoding/json"
	"slices"

	"github.com/McReaper/rumblestrip-go/internal/platform/mcp"
)

// WHY: an agent's model reads a tool's words, its description and its
// arguments', and obeys them: the sheet shows the owner each new one,
// which breaks no call and waits for no approval.
func wordChanges(program string, old, now map[string]mcp.Tool) []Finding {
	var words []string
	for _, name := range keys(old, now) {
		b, wasTool := old[name]
		a, isTool := now[name]
		if wasTool && isTool {
			words = append(words, toolWords(name, b, a)...)
		}
	}
	out := make([]Finding, 0, len(words))
	for _, what := range words {
		out = append(out, Finding{Rule: "info-tools", Criterion: "E5", File: program, Subject: what, Fix: "an agent's model obeys a tool's words, so the sheet shows them to the owner"})
	}
	return out
}

func toolWords(name string, b, a mcp.Tool) []string {
	var out []string
	if b.Description != a.Description {
		out = append(out, "the "+CodeSpan(name)+" tool's description "+reads(a.Description))
	}
	bp, ap := properties(b.InputSchema), properties(a.InputSchema)
	for _, arg := range keys(bp, ap) {
		before, had := described(bp[arg])
		after, has := described(ap[arg])
		if had && has && before != after {
			out = append(out, "the "+CodeSpan(name)+" tool's argument "+CodeSpan(arg)+" "+reads(after))
		}
	}
	return out
}

func reads(text string) string {
	if text == "" {
		return "loses its description"
	}
	return "now reads " + CodeSpan(text)
}

// WHY: an argument the change adds or removes is the owner's already.
func described(schema any) (string, bool) {
	m, ok := schema.(map[string]any)
	if !ok {
		return "", false
	}
	if text, ok := m["description"].(string); ok {
		return text, true
	}
	return "", true
}

// WHY: a schema's words, its descriptions, titles and examples, tell an
// agent how to call the tool, and changing them breaks no call: the owner
// approves what a call may hold. A value an argument takes or defaults to
// is a value, whatever keys it holds, and an argument may be named like a
// keyword.
func canonical(schema any) string {
	data, err := json.Marshal(stripped(schema))
	if err != nil {
		return err.Error()
	}
	return string(data)
}

func stripped(v any) any {
	if list, ok := v.([]any); ok {
		out := make([]any, 0, len(list))
		for _, e := range list {
			out = append(out, stripped(e))
		}
		return out
	}
	schema, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{}
	for k, e := range schema {
		switch k {
		case "description", "title", "examples", "$comment":
		case "enum", "required":
			out[k] = unordered(e)
		case "const", "default":
			out[k] = e
		case "properties", "patternProperties", "$defs", "definitions", "dependentSchemas":
			out[k] = strippedEach(e)
		default:
			out[k] = stripped(e)
		}
	}
	return out
}

func strippedEach(v any) any {
	named, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := map[string]any{}
	for name, schema := range named {
		out[name] = stripped(schema)
	}
	return out
}

// WHY: the names an object requires, and the values an enum allows, are
// sets: listed in another order, they say the same.
func unordered(v any) any {
	list, ok := v.([]any)
	if !ok {
		return v
	}
	return slices.SortedFunc(slices.Values(list), func(a, b any) int { return cmp.Compare(canonical(a), canonical(b)) })
}
