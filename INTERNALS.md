# Guided tour of the Go MCP SDK

Every link is pinned to v1.9.1, so the line numbers stay correct. Read each stop after you pass the matching lab.

## The whole path of one tool call

```text
bytes on stdin
  -> ioConn read goroutine     splits the stream into JSON values
  -> ioConn.Read               decodes to *jsonrpc.Request
  -> Connection.readIncoming   the single read loop
  -> acceptRequest             registers the ID, lets the canceller look first
  -> handlerQueue              unbounded, ordered
  -> handleAsync               starts a goroutine per request
  -> ServerSession.handle      detects the protocol era, then releases the queue
  -> handleReceive             finds methodInfo, decodes params into a typed struct
  -> your middleware
  -> Server.callTool           looks up the tool
  -> wrapper from toolForErr   validates, unmarshals, calls YOUR function
  -> processResult             removes the ID, then writes the response
```

Four layers, each ignorant of the one above: **transport** (messages), **jsonrpc2** (calls and concurrency), **session** (MCP rules), **features** (tools, prompts, resources).

## Stop 1: framing and decoding

- [Transport and Connection interfaces](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/transport.go#L52). `Connection` moves whole messages, not bytes. That is why HTTP fits behind the same interface as stdio.
- [newIOConnLimited](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/transport.go#L589). A dedicated goroutine reads, so that `Close` can unblock `Read` even when stdin itself can't be interrupted.
- [ioConn.Write](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/transport.go#L882). The write lock is a one-element channel, not a `sync.Mutex`, because waiting for it can be abandoned when the context ends.
- [DecodeMessage](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/internal/jsonrpc2/messages.go#L197). Numbers are decoded with `UseNumber` so large integer IDs stay exact.
- [internal/json](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/internal/json/json.go#L1). Replaces `encoding/json` because the standard decoder matches field names case-insensitively. It also limits nesting depth.

Questions
1. If a proxy checks `"method"` case-sensitively and the server doesn't, what can an attacker do with `"Method"`?
2. `DecodeMessage` accepts some inputs that your lab must reject. Which?

## Stop 2: the JSON-RPC engine

- [inFlightState](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/internal/jsonrpc2/conn.go#L47). All shared state sits in one struct, changed only inside `updateInFlight`. Shutdown then becomes a single condition checked after each change.
- [readIncoming](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/internal/jsonrpc2/conn.go#L543). Never runs a handler. On read failure it fails all outgoing calls and cancels all incoming ones.
- [acceptRequest](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/internal/jsonrpc2/conn.go#L595). Read the comment on why the queue has to be unbounded.
- [handleAsync](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/internal/jsonrpc2/conn.go#L685) and [Async](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/internal/jsonrpc2/conn.go#L369). The best idea in the file. Each request gets a goroutine, but the queue waits until the handler returns **or** calls `Async`. So the handler decides when later messages may overtake it.
- [ServerSession.handle calls Async](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/server.go#L2294) for calls but not for notifications. That one `if` is the ordering guarantee.
- [canceller](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/transport.go#L259). Sees each message before the queue does, so a cancellation isn't stuck behind the work it should cancel.
- [call](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/transport.go#L305). When the caller's context ends, it retires the call and sends the cancellation from another goroutine.
- [notDone](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/internal/jsonrpc2/conn.go#L845). Deliberately cuts the connection's context off from handler contexts.

Questions
1. Why is the ID removed from `incomingByID` *before* the response is written?
2. What goes wrong if `handleAsync` uses a bounded worker pool?
3. A cancellation arrives after the handler returned but before the response is written. What does the client see?

## Stop 3: from Go function to tool

- [Server.AddTool](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/server.go#L338) is the raw form, and [AddTool](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/server.go#L628) the generic one. The generic one is a thin wrapper that panics on a bad schema, since that is a programming error.
- [toolForErr](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/server.go#L388). The type parameters exist only inside this closure. It returns a plain `ToolHandler`, so the registry can hold every tool in one map. This is type erasure.
- [applySchema](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/tool.go#L78). Validates a generic map first and fills in defaults, then unmarshals into your struct. A struct alone can't tell "missing" from "zero".
- [Error split](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/server.go#L448). A `*jsonrpc.Error` becomes a protocol error. Anything else becomes a result with `IsError`, which the model can read.

Questions
1. The split uses a type assertion, not `errors.As`. What happens to a *wrapped* `*jsonrpc.Error`? How does your lab differ?
2. Why does output that fails validation become a protocol error when bad input becomes a tool error?

## Stop 4: sessions in a protocol without sessions

- [ServerSession.handle](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/server.go#L2203). The most important function in the package. It decides, **per request**, which era of the protocol applies.
- [validateRequestMeta](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/shared.go#L638). Read the comment on why versions are checked by membership and not by comparison.
- [serverMethodInfos](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/server.go#L2124). The whole method table. Each entry turns a typed method into the uniform `MethodHandler`.
- [addMiddleware](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/shared.go#L130). Middleware in four lines. Note the backwards loop.
- [Client.Connect](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/client.go#L309). Tries `server/discover` first and falls back to `initialize`.
- [changeAndNotify](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/server.go#L771). Debounces list changes by 10 ms, so adding 50 tools sends one notification.
- [serveStateless](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/streamable.go#L417). A whole `ServerSession` is created and closed for a single HTTP POST.

Questions
1. `ServerSession` still exists. What does it mean now that the protocol has no sessions?
2. Why does `notifySessions` release the lock before sending?

## Stop 5: multi round-trip requests

- [clientMultiRoundTripMiddleware](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/mrtr.go#L76). The client's retry loop is ordinary middleware, capped at 10 rounds.
- [serverMultiRoundTripMiddleware](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/mrtr.go#L138). The bridge for old clients: it turns `input_required` back into real server-to-client requests. You write your handler once and both eras work.
- [setMultiRoundTripRetryParams](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/mrtr.go#L252). Copies the params instead of changing them. The comment describes the security bug this avoids.

Questions
1. Your handler runs again from the top on each retry. What does that demand of any side effects before the input request?

## Stop 6: Streamable HTTP

- [Design comment](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/streamable_server.go#L9). Read it first, but note that its session and resumption sections describe the legacy protocol.
- [ServeHTTP](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/streamable.go#L362) splits into stateless and stateful paths.
- [servePOST](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/streamable.go#L1577) and [Write](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/streamable.go#L2009). How an HTTP request feeds `Read`, and how a response finds its way back to the right HTTP reply.
- [idContextKey](https://github.com/modelcontextprotocol/go-sdk/blob/v1.9.1/mcp/streamable.go#L1350). The request ID travels in the context, so a notification sent by a handler lands on the right stream.

Questions
1. What breaks if a handler sends a progress notification with `context.Background()`?
