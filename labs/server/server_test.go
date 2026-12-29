package server

import (
	"context"
	"encoding/json"
	"testing"

	"minimcp/tools"
	"minimcp/wire"
)

type greetIn struct {
	Name string `json:"name"`
}

type greetOut struct {
	Greeting string `json:"greeting"`
}

func newServer(t *testing.T) *Server {
	t.Helper()
	r := new(tools.Registry)
	err := tools.Add(r, tools.Tool{Name: "greet"}, func(_ context.Context, in greetIn) (greetOut, error) {
		return greetOut{Greeting: "hello " + in.Name}, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return &Server{Tools: r}
}

func TestToolsCall(t *testing.T) {
	s := newServer(t)
	req := &wire.Request{
		ID:     wire.IntID(1),
		Method: "tools/call",
		Params: json.RawMessage(`{"name":"greet","arguments":{"name":"Ada"}}`),
	}
	got, err := s.handle(context.Background(), req)
	if err != nil {
		t.Fatal(err)
	}
	res, ok := got.(*tools.Result)
	if !ok {
		t.Fatalf("got %T, want *tools.Result", got)
	}
	if want := `{"greeting":"hello Ada"}`; res.IsError || string(res.StructuredContent) != want {
		t.Errorf("got %+v, want structured content %s", res, want)
	}
}
