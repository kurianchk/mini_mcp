package main

import (
	"fmt"
	"strings"
)

// Nothing to implement in this file.

// Message is a line to send to a server, including its newline.
type Message struct {
	Name string
	Line []byte
}

const meta = `"_meta":{"io.modelcontextprotocol/protocolVersion":"2026-07-28",` +
	`"io.modelcontextprotocol/clientCapabilities":{}}`

// validRequest returns a correct tools/list request, including its newline.
func validRequest(id int) []byte {
	return fmt.Appendf(nil, `{"jsonrpc":"2.0","id":%d,"method":"tools/list","params":{%s}}`+"\n", id, meta)
}

// messages returns the test messages. The first is valid: if a server fails that
// one, suspect the checker.
func messages() []Message {
	text := func(name, line string) Message { return Message{Name: name, Line: []byte(line + "\n")} }
	const depth = 20_000
	return []Message{
		{Name: "valid request", Line: validRequest(5)},

		// Not JSON, or not one JSON value per line.
		text("blank line", ``),
		text("not JSON", `hello`),
		text("truncated JSON", `{"jsonrpc":"2.0","id":5,"method":`),
		text("invalid UTF-8", `{"jsonrpc":"2.0","id":5,"method":"`+"\xff\xfe"+`"}`),

		// JSON, but not a valid JSON-RPC message.
		text("id is true", `{"jsonrpc":"2.0","id":true,"method":"tools/list"}`),
		text("id is null", `{"jsonrpc":"2.0","id":null,"method":"tools/list"}`),
		text("id is an object", `{"jsonrpc":"2.0","id":{},"method":"tools/list"}`),
		text("missing jsonrpc", `{"id":5,"method":"tools/list"}`),
		text("jsonrpc is 1.0", `{"jsonrpc":"1.0","id":5,"method":"tools/list"}`),
		text("empty method", `{"jsonrpc":"2.0","id":5,"method":""}`),
		text("wrong-case method", `{"jsonrpc":"2.0","id":5,"Method":"tools/list"}`),
		text("batch", `[{"jsonrpc":"2.0","id":5,"method":"tools/list"}]`),

		// Valid JSON-RPC that the server doesn't expect.
		text("unknown method", `{"jsonrpc":"2.0","id":5,"method":"nope","params":{`+meta+`}}`),
		text("unknown notification", `{"jsonrpc":"2.0","method":"notifications/nope"}`),
		text("unexpected response", `{"jsonrpc":"2.0","id":99,"result":{}}`),
		text("params is a string", `{"jsonrpc":"2.0","id":5,"method":"tools/call","params":"x"}`),

		// Resource limits.
		text("nested 20,000 deep", `{"jsonrpc":"2.0","id":5,"method":"tools/list","params":{"a":`+
			strings.Repeat("[", depth)+strings.Repeat("]", depth)+`}}`),
		text("5 MiB line", `{"jsonrpc":"2.0","id":5,"method":"tools/list","params":{"a":"`+
			strings.Repeat("x", 5<<20)+`"}}`),
	}
}
