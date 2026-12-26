// Package op binds one operation to both surfaces, an MCP tool and a CLI
// command, from a single arguments struct, and journals every run of an
// operation that changes something.
package op

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"strconv"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"github.com/spf13/cobra"
)

// Effect is what an operation does to its environment. It has no default:
// an operation that doesn't state its effect can't be registered.
type Effect int

const (
	// ReadOnly operations change nothing.
	ReadOnly Effect = iota + 1
	// Additive operations add and never overwrite or delete.
	Additive
	// Destructive operations may overwrite or delete.
	Destructive
)

// Op is one operation: its name, its description for agents, its effect, an
// example of its arguments and its implementation. A's json tags are the MCP
// arguments and the CLI flags. The example is required: agents read it in the
// tool's schema, and the smoke test calls every tool and command with it.
type Op[A, O any] struct {
	Name        string
	Description string
	Effect      Effect
	Example     *A
	Run         func(context.Context, A) (O, error)
}

// Journal records the runs of operations that change something.
type Journal interface {
	Record(op string, args any, failure error) error
}

// ErrNoJournal is returned when an operation is bound without a journal.
var ErrNoJournal = errors.New("no journal: every operation that changes something is journaled")

// ErrNoExample is returned when an operation is bound without an example.
var ErrNoExample = errors.New("no example: agents read one call in the tool's schema, and the smoke test runs it")

// Failure is the error of an operation run from its command: the operation
// ran and refused or failed, unlike a command line that didn't parse.
type Failure struct {
	Op  string
	Err error
}

// Error returns the operation's own message.
func (f *Failure) Error() string {
	return f.Err.Error()
}

// Unwrap returns the operation's error.
func (f *Failure) Unwrap() error {
	return f.Err
}

// Register adds o to s as a tool, with annotations derived from its effect and
// its example in its input schema, journaled in j unless it only reads.
func Register[A, O any](s *mcp.Server, j Journal, o Op[A, O]) error {
	ann, err := check(o, j)
	if err != nil {
		return fmt.Errorf("tool %s: %w", o.Name, err)
	}
	schema, err := jsonschema.For[A](&jsonschema.ForOptions{})
	if err != nil {
		return fmt.Errorf("tool %s: %w", o.Name, err)
	}
	schema.Examples = []any{*o.Example}
	tool := &mcp.Tool{Name: o.Name, Description: o.Description, Annotations: ann, InputSchema: schema}
	mcp.AddTool(s, tool, func(ctx context.Context, _ *mcp.CallToolRequest, a A) (*mcp.CallToolResult, O, error) {
		out, err := o.run(ctx, j, a)
		return nil, out, err
	})
	return nil
}

// WHY: the journal records what was asked and whether it failed; a run whose
// entry can't be written still happened, so the caller hears both.
func (o Op[A, O]) run(ctx context.Context, j Journal, a A) (O, error) {
	out, err := o.Run(ctx, a)
	if o.Effect == ReadOnly {
		return out, err
	}
	if jerr := j.Record(o.Name, a, err); jerr != nil {
		return out, errors.Join(err, fmt.Errorf("%s ran, but its journal entry failed: %w", o.Name, jerr))
	}
	return out, err
}

func check[A, O any](o Op[A, O], j Journal) (*mcp.ToolAnnotations, error) {
	ann, err := annotations(o.Effect)
	switch {
	case err != nil:
		return nil, err
	case j == nil:
		return nil, ErrNoJournal
	case o.Example == nil:
		return nil, ErrNoExample
	}
	return ann, nil
}

func annotations(e Effect) (*mcp.ToolAnnotations, error) {
	yes, no := true, false
	switch e {
	case ReadOnly:
		return &mcp.ToolAnnotations{ReadOnlyHint: true, OpenWorldHint: &no}, nil
	case Additive:
		return &mcp.ToolAnnotations{DestructiveHint: &no, OpenWorldHint: &no}, nil
	case Destructive:
		return &mcp.ToolAnnotations{DestructiveHint: &yes, OpenWorldHint: &no}, nil
	default:
		return nil, fmt.Errorf("effect %d is not ReadOnly, Additive or Destructive", e)
	}
}

// Command returns o as a CLI command whose flags are A's fields, named by
// their json tags with underscores turned into hyphens; a pointer field is
// an optional flag, nil when absent, a *Limit among them. It journals the
// run in j unless o only reads, and prints the result as JSON to out. The
// operation's own error comes back as a *Failure.
func Command[A, O any](o Op[A, O], j Journal, out io.Writer) (*cobra.Command, error) {
	if _, err := check(o, j); err != nil {
		return nil, fmt.Errorf("command %s: %w", o.Name, err)
	}
	var a A
	cmd := &cobra.Command{
		Use:   strings.ReplaceAll(o.Name, "_", "-"),
		Short: o.Description,
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			res, err := o.run(cmd.Context(), j, a)
			if err != nil {
				return &Failure{Op: o.Name, Err: err}
			}
			return json.NewEncoder(out).Encode(res)
		},
	}
	if err := bindFlags(cmd, reflect.ValueOf(&a).Elem()); err != nil {
		return nil, fmt.Errorf("command %s: %w", o.Name, err)
	}
	return cmd, nil
}

func bindFlags(cmd *cobra.Command, v reflect.Value) error {
	for i := range v.NumField() {
		f := v.Type().Field(i)
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			return fmt.Errorf("field %s has no json name", f.Name)
		}
		flag := strings.ReplaceAll(name, "_", "-")
		usage := f.Tag.Get("jsonschema")
		switch p := v.Field(i).Addr().Interface().(type) {
		case *string:
			cmd.Flags().StringVar(p, flag, *p, usage)
		case *int:
			cmd.Flags().IntVar(p, flag, *p, usage)
		case *bool:
			cmd.Flags().BoolVar(p, flag, *p, usage)
		case *[]string:
			cmd.Flags().StringSliceVar(p, flag, *p, usage)
		case **string:
			cmd.Flags().Var(optional[string]{p, func(s string) (string, error) { return s, nil }}, flag, usage)
		case **int:
			cmd.Flags().Var(optional[int]{p, strconv.Atoi}, flag, usage)
		case **Limit:
			cmd.Flags().Var(optional[Limit]{p, parseLimit}, flag, usage)
		default:
			return fmt.Errorf("field %s has type %s, which has no flag", f.Name, f.Type)
		}
	}
	return nil
}

// WHY: an optional argument's flag stays nil until given, so "not given"
// differs from the zero value.
type optional[T any] struct {
	p     **T
	parse func(string) (T, error)
}

func (o optional[T]) Set(s string) error {
	v, err := o.parse(s)
	if err != nil {
		return err
	}
	*o.p = &v
	return nil
}

func (o optional[T]) String() string {
	if *o.p == nil {
		return ""
	}
	return fmt.Sprint(**o.p)
}

// WHY: the help names the kind a flag takes, int for a Limit, not the Go
// type that holds it.
func (o optional[T]) Type() string {
	return reflect.TypeFor[T]().Kind().String()
}

func parseLimit(s string) (Limit, error) {
	n, err := strconv.Atoi(s)
	return Limit(n), err
}
