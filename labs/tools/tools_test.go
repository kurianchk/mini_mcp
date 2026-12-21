package tools

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"minimcp/wire"
)

type searchIn struct {
	Query  string   `json:"query" jsonschema:"what to look for"`
	Limit  int      `json:"limit,omitempty"`
	Tags   []string `json:"tags,omitempty"`
	Nested *struct {
		Score float64 `json:"score"`
	} `json:"nested,omitempty"`
	Hidden string `json:"-"`
	secret string
}

type searchOut struct {
	Hits []string `json:"hits"`
}

func TestSchemaFor(t *testing.T) {
	got, err := SchemaFor[searchIn]()
	if err != nil {
		t.Fatal(err)
	}
	closed := false
	want := &Schema{
		Type: "object",
		Properties: map[string]*Schema{
			"query": {Type: "string", Description: "what to look for"},
			"limit": {Type: "integer"},
			"tags":  {Type: "array", Items: &Schema{Type: "string"}},
			"nested": {
				Type:                 "object",
				Properties:           map[string]*Schema{"score": {Type: "number"}},
				Required:             []string{"score"},
				AdditionalProperties: &closed,
			},
		},
		Required:             []string{"query"},
		AdditionalProperties: &closed,
	}
	if !reflect.DeepEqual(got, want) {
		g, _ := json.MarshalIndent(got, "", "  ")
		w, _ := json.MarshalIndent(want, "", "  ")
		t.Errorf("got:\n%s\nwant:\n%s", g, w)
	}
}

func TestSchemaForUnsupported(t *testing.T) {
	if _, err := SchemaFor[struct{ C chan int }](); err == nil || !strings.Contains(err.Error(), "chan int") {
		t.Errorf("err = %v, want one that names chan int", err)
	}
}

// newRegistry returns a registry with a "search" tool that counts its calls.
func newRegistry(t *testing.T) (*Registry, *int) {
	t.Helper()
	calls := 0
	r := new(Registry) // the zero Registry must be usable
	err := Add(r, Tool{Name: "search"}, func(_ context.Context, in searchIn) (searchOut, error) {
		calls++
		switch in.Query {
		case "fail":
			return searchOut{}, errors.New("index offline")
		case "protocol":
			return searchOut{}, &wire.Error{Code: wire.CodeInternalError, Message: "fatal"}
		}
		return searchOut{Hits: []string{in.Query}}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return r, &calls
}

func TestCallSuccess(t *testing.T) {
	r, _ := newRegistry(t)
	res, err := r.Call(context.Background(), "search", json.RawMessage(`{"query":"go","limit":3}`))
	if err != nil {
		t.Fatal(err)
	}
	const want = `{"hits":["go"]}`
	if res.IsError || string(res.StructuredContent) != want {
		t.Errorf("got %+v, want structured content %s", res, want)
	}
	if len(res.Content) != 1 || res.Content[0] != (Text{Type: "text", Text: want}) {
		t.Errorf("content = %+v, want the same JSON as text", res.Content)
	}
}

func TestInvalidArgumentsAreToolErrors(t *testing.T) {
	for _, tc := range []struct{ name, args, mention string }{
		{"missing", `{}`, "query"},
		{"absent args", ``, "query"},
		{"null args", `null`, "query"},
		{"wrong type", `{"query":5}`, "query"},
		{"fractional integer", `{"query":"a","limit":1.5}`, "limit"},
		{"wrong item type", `{"query":"a","tags":[1]}`, "tags"},
		{"unknown property", `{"query":"a","qeury":"b"}`, "qeury"},
		{"nested", `{"query":"a","nested":{}}`, "score"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r, calls := newRegistry(t)
			res, err := r.Call(context.Background(), "search", json.RawMessage(tc.args))
			if err != nil {
				t.Fatalf("got a protocol error, want a tool error: %v", err)
			}
			if !res.IsError || len(res.Content) == 0 {
				t.Fatalf("got %+v, want IsError with content", res)
			}
			if !strings.Contains(res.Content[0].Text, tc.mention) {
				t.Errorf("message %q does not mention %q", res.Content[0].Text, tc.mention)
			}
			if *calls != 0 {
				t.Error("the handler ran on invalid input")
			}
		})
	}
}

func TestHandlerErrors(t *testing.T) {
	r, _ := newRegistry(t)
	res, err := r.Call(context.Background(), "search", json.RawMessage(`{"query":"fail"}`))
	if err != nil {
		t.Fatalf("got a protocol error, want a tool error: %v", err)
	}
	if !res.IsError || len(res.Content) == 0 || !strings.Contains(res.Content[0].Text, "index offline") {
		t.Errorf("got %+v, want IsError with the handler's message", res)
	}
	if res.StructuredContent != nil {
		t.Errorf("structured content on an error: %s", res.StructuredContent)
	}

	var werr *wire.Error
	_, err = r.Call(context.Background(), "search", json.RawMessage(`{"query":"protocol"}`))
	if !errors.As(err, &werr) || werr.Code != wire.CodeInternalError {
		t.Errorf("err = %v, want code %d", err, wire.CodeInternalError)
	}
	_, err = r.Call(context.Background(), "nope", nil)
	if !errors.As(err, &werr) || werr.Code != wire.CodeInvalidParams {
		t.Errorf("unknown tool: err = %v, want code %d", err, wire.CodeInvalidParams)
	}
}

func TestAddRejectsNonStructInput(t *testing.T) {
	err := Add(new(Registry), Tool{Name: "bad"}, func(context.Context, string) (string, error) { return "", nil })
	if err == nil {
		t.Error("Add accepted a string input; tool arguments must be an object")
	}
}

func TestListIsSorted(t *testing.T) {
	r := new(Registry)
	for _, name := range []string{"c", "a", "b"} {
		if err := Add(r, Tool{Name: name}, func(context.Context, struct{}) (searchOut, error) { return searchOut{}, nil }); err != nil {
			t.Fatal(err)
		}
	}
	var names string
	for _, tool := range r.List() {
		names += tool.Name
		if tool.InputSchema == nil || tool.OutputSchema == nil {
			t.Errorf("tool %s has no schema", tool.Name)
		}
	}
	if names != "abc" {
		t.Errorf("order = %q, want abc", names)
	}
}
