# minimcp

A small MCP (Model Context Protocol) SDK in Go, built from scratch with only the standard library to learn how the [official Go SDK](https://github.com/modelcontextprotocol/go-sdk) works inside.

It is a learning project. For real servers, use the official SDK.

| Package | What it does |
|---|---|
| `labs/wire` | JSON-RPC messages and newline-delimited framing |
| `labs/conn` | Two-way connection: calls, notifications, cancellation |
| `labs/tools` | Typed tools: schemas from Go structs, validation, registry |
| `labs/server` | Routes `tools/list` and `tools/call`, and serves over stdio |

## Example server

A tool is two structs and a function. The library infers the JSON schemas from the structs and checks the arguments before your function runs.

Save this as `labs/cmd/greet/main.go`:

```go
// Command greet is a minimal MCP server on stdio.
package main

import (
	"context"
	"log"
	"os"

	"minimcp/server"
	"minimcp/tools"
)

type greetIn struct {
	Name string `json:"name" jsonschema:"who to greet"`
}

type greetOut struct {
	Greeting string `json:"greeting"`
}

func greet(_ context.Context, in greetIn) (greetOut, error) {
	return greetOut{Greeting: "hello " + in.Name}, nil
}

func main() {
	r := new(tools.Registry)
	if err := tools.Add(r, tools.Tool{Name: "greet", Description: "Greet someone"}, greet); err != nil {
		log.Fatal(err)
	}
	s := &server.Server{Tools: r}
	if err := s.Run(context.Background(), server.NewStdio(os.Stdin, os.Stdout)); err != nil {
		log.Fatal(err)
	}
}
```

Call the tool from the `labs` folder:

```bash
(echo '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"greet","arguments":{"name":"Ada"}}}'; sleep 1) | go run ./cmd/greet
```

It answers:

```json
{"jsonrpc":"2.0","id":1,"result":{"content":[{"type":"text","text":"{\"greeting\":\"hello Ada\"}"}],"structuredContent":{"greeting":"hello Ada"}}}
```

The `sleep` keeps stdin open. The server stops when its input ends, and requests still running at that point get no answer.

Stdout carries the protocol, so a server must never print to it. Use `log`, which writes to stderr.

## Status

The server answers `tools/list` and `tools/call`. It does not yet have `server/discover`, the `_meta` checks or `resultType`, so standard MCP clients can't use it yet.

## Tests

From the `labs` folder:

```bash
go test -race ./...
```

## Course

- [COURSE.md](COURSE.md): the modules, their goals and resources
- [INTERNALS.md](INTERNALS.md): a guided tour of the official SDK's source
