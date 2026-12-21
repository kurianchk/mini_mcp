// Package conn is lab 2: a bidirectional JSON-RPC connection. This is the heart
// of any MCP SDK, and the counterpart of internal/jsonrpc2/conn.go.
//
// Run: go test -race -count=20 ./conn
package conn

import (
	"context"
	"errors"

	"minimcp/wire"
)

// ErrClosed is wrapped by errors from calls on a closed or broken connection.
var ErrClosed = errors.New("conn: closed")

// MethodCancelled is the notification that cancels an in-flight call.
// Its params are {"requestId": <id>, "reason": "..."}.
const MethodCancelled = "notifications/cancelled"

// Stream carries messages. Write may be called concurrently. Close unblocks a
// pending Read.
type Stream interface {
	Read() (wire.Message, error)
	Write(wire.Message) error
	Close() error
}

// Handler handles an incoming request. For a call, the result is marshaled
// into the response. For a notification, both return values are ignored.
type Handler func(ctx context.Context, req *wire.Request) (any, error)

// Conn is one end of a connection. Both ends can send calls.
//
// Dispatch rules, which are the same as the official SDK's:
//
//  1. Messages are dispatched in arrival order. A notification is handled to
//     completion before the next message is dispatched.
//  2. Calls run concurrently: a slow call delays nothing behind it.
//  3. The read loop never waits for a handler. Otherwise a handler that makes
//     a Call of its own would deadlock waiting for a response nobody reads.
//  4. MethodCancelled skips the queue, so it works even while a notification
//     handler is blocking it. It is not passed to the Handler.
type Conn struct {
	// Add your fields. Think first about which state needs the lock.
}

// New starts serving s. h may be nil if no requests are expected, in which
// case calls are answered with CodeMethodNotFound.
func New(s Stream, h Handler) *Conn {
	panic("TODO lab 2: New")
}

// Call sends a request and waits for its response, which it unmarshals into
// result unless result is nil. An error response is returned as a *wire.Error.
//
// If ctx ends first, Call returns ctx.Err() at once and tells the peer with
// MethodCancelled. A slow peer must not delay the return.
//
// If the connection breaks, Call returns an error wrapping ErrClosed.
func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	panic("TODO lab 2: Call")
}

// Notify sends a notification.
func (c *Conn) Notify(ctx context.Context, method string, params any) error {
	panic("TODO lab 2: Notify")
}

// Close closes the stream, fails pending calls and cancels running handlers.
// It may be called more than once.
func (c *Conn) Close() error {
	panic("TODO lab 2: Close")
}

// Error mapping for responses to calls:
//
//   - a handler error that is (or wraps) a *wire.Error keeps its code;
//   - any other handler error becomes CodeInternalError;
//   - a call the peer cancelled gets NO response (2026-07-28 stdio rule).
