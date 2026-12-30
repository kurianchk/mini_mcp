# MCP in Go, from the wire up

**Goal:** explain, rebuild and change the internals of the official Go MCP SDK.

**How:** you build a small SDK (`minimcp`) using only the standard library. After each layer you read the matching official code and find out what yours missed.

**Versions:** MCP spec 2026-07-28, Go SDK v1.9.1. Checked on 20 December 2026.

## Read this before any tutorial

The 2026-07-28 spec changed the core of MCP, so most older material teaches a protocol that is now legacy.

| Older tutorials say | Since 2026-07-28 |
|---|---|
| Start with an `initialize` handshake | No handshake. Every request carries its version and client capabilities in `_meta` |
| The server keeps a session (`Mcp-Session-Id`) | No protocol sessions. State travels as explicit handles |
| The server sends requests to the client | The server returns `input_required`, and the client retries with answers |
| Use roots, sampling and logging | All three are deprecated |
| Use the HTTP+SSE transport | Deprecated. Use Streamable HTTP |

The SDK serves both eras from one code path. Much of its complexity comes from that, so you need to know both.

## Targets

You pass a module when its gate is green **and** you can answer its questions without looking.

| # | You build | Gate | Then read in [INTERNALS.md](INTERNALS.md) |
|---|---|---|---|
| 1 | Codec and framing | `go test -race ./wire` | Stop 1 |
| 2 | Bidirectional connection | `go test -race -count=20 ./conn` | Stop 2 |
| 3 | Typed tools | `go test -race ./tools` | Stop 3 |
| 4 | Protocol layer | Your server passes the checks below | Stop 4 |
| 5 | Multi round-trip requests | A tool asks for confirmation and resumes, and a tampered state is rejected | Stop 5 |
| 6 | Capstone: interop and a contribution | The official client drives your server | Stop 6 |
| 7 | `stdiocheck`: a tester for stdio servers | `go test -race ./cmd/stdiocheck` | Stop 1, again |

Suggested pace: two weeks at about two focused hours a day. Adjust it after lab 1, once you know your real speed.

### Module 4: protocol layer

Join labs 1 to 3 into a stdio server with one entry point, `Run(ctx, stream)`. Write the tests yourself this time.

- `server/discover` returns the supported versions, capabilities and server info.
- `tools/list` and `tools/call` work. Every result has `resultType: "complete"`, and the list result also has `ttlMs` and `cacheScope`.
- A request without `_meta` `io.modelcontextprotocol/protocolVersion` or `io.modelcontextprotocol/clientCapabilities` fails with `-32602`.
- An unknown version fails with `-32022`, and the error data lists `supported` and `requested`.
- Middleware has the shape `func(Handler) Handler`, and the first one added runs first.

### Module 5: multi round-trip requests

Write a `delete_file` tool that needs confirmation.

- The first call returns `resultType: "input_required"` with `inputRequests` and `requestState`.
- The client retries with a **new** request ID, `inputResponses` and the same `requestState`.
- Protect `requestState` with an HMAC that also covers the tool, its arguments and an expiry. The client is free to modify it, so treat it as hostile input.
- The server keeps nothing in memory between the two calls.

### Module 6: capstone

1. Drive your server from the official SDK: `mcp.CommandTransport`, then list and call your tools.
2. Force the client onto the legacy protocol with `ClientSessionOptions.ProtocolVersion`. Add `initialize` support until that passes too.
3. Write a custom `mcp.Transport` for the official SDK over a Unix socket.
4. Pick an open issue in the SDK, reproduce it with a failing test, and explain the cause. Send a pull request if you want to.

### Module 7: stdiocheck

A command that sends bad messages to any MCP server on stdio and reports whether it survives. It needs only modules 1 to 3, so you can do it before module 4.

```bash
go run ./cmd/stdiocheck -- ./my-server --its-args
```

The test messages in `messages.go` are given. Implement the functions that panic with `TODO`, in this order:

| Step | File | Test |
|---|---|---|
| 1. Read a server's replies | `check.go`: `parseReply` | `go test -race -run TestParseReply ./cmd/stdiocheck` |
| 2. Run a server you don't trust | `process.go` | `go test -race -run TestProcess ./cmd/stdiocheck` |
| 3. Reach a verdict | `check.go`: `check` | `go test -race -run TestCheck ./cmd/stdiocheck` |
| 4. Build the command | `main.go`: `run` | `go test -race -run TestRun ./cmd/stdiocheck` |

Then point it at your own server: save the example from the [README](README.md), build it with `go build -o greet ./cmd/greet`, and run `stdiocheck` on it. Predict each verdict first, then fix what dies.

"Died" means fragile, not wrong. The spec forbids clients from sending invalid messages, and its stdio page has no rule that servers must survive them. Keep that in mind when you report a bug to someone else.

Questions
1. Your server exits with status 0 when it dies. Why, and who does that mislead?
2. After a truncated line, a server that reads newline-delimited lines can recover, but one that uses a streaming `json.Decoder` can't. Why?
3. Which bad messages can a server answer with the request's ID, and which can it not?

## Setup

Install Go 1.25 or later from [go.dev/doc/install](https://go.dev/doc/install), then run this from the `labs` folder:

```bash
go vet ./...
```

It should print nothing. The tests will panic with `TODO` until you implement them. Clone the SDK next to your labs, because you'll be reading it constantly:

```bash
git clone --branch v1.9.1 https://github.com/modelcontextprotocol/go-sdk
```

## Ground rules

- Predict before you run. Write down what you expect, then check.
- Stay stuck for 20 minutes before asking for a hint. Ask for a hint before asking for code.
- Don't open the SDK source for a layer until your version passes.

## Resources

**Specification (the source of truth)**
- [Spec 2026-07-28](https://modelcontextprotocol.io/specification/2026-07-28) and its [changelog](https://modelcontextprotocol.io/specification/2026-07-28/changelog). Start with the changelog.
- [stdio](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/stdio), [Streamable HTTP](https://modelcontextprotocol.io/specification/2026-07-28/basic/transports/streamable-http), [tools](https://modelcontextprotocol.io/specification/2026-07-28/server/tools), [multi round-trip requests](https://modelcontextprotocol.io/specification/2026-07-28/basic/patterns/mrtr)
- [JSON-RPC 2.0](https://www.jsonrpc.org/specification): short, read all of it

**Official Go SDK**
- [API reference](https://pkg.go.dev/github.com/modelcontextprotocol/go-sdk/mcp)
- [design.md](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/design/design.md): why the API looks the way it does
- [mrtr.md](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/design/mrtr.md): the design for multi round-trip requests
- [rough_edges.md](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/docs/rough_edges.md): the maintainers' own list of mistakes
- [Examples](https://github.com/modelcontextprotocol/go-sdk/tree/v1.9.1/examples)

**Comparison and tooling**
- [mark3labs/mcp-go](https://github.com/mark3labs/mcp-go): the main community SDK. Compare its design after module 3.
- [MCP Inspector](https://github.com/modelcontextprotocol/inspector): poke at a running server
- [Conformance suite](https://github.com/modelcontextprotocol/conformance): useful in module 6

**Go background**
- [Context](https://go.dev/blog/context) and [pipelines and cancellation](https://go.dev/blog/pipelines)
