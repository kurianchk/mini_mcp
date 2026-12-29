// Package conn is lab 2: a bidirectional JSON-RPC connection. This is the heart
// of any MCP SDK, and the counterpart of internal/jsonrpc2/conn.go.
//
// Run: go test -race -count=20 ./conn
package conn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync"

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
	stream  Stream
	handler Handler
	mu      sync.Mutex
	nextID  int64
	pending map[wire.ID]chan *wire.Response
	running map[wire.ID]context.CancelFunc
	cancel  context.CancelFunc
	ctx     context.Context
	queue   []incoming
	wake    chan struct{}
	done    chan struct{}
}
type incoming struct {
	req *wire.Request
	ctx context.Context
}

// New starts serving s. h may be nil if no requests are expected, in which
// case calls are answered with CodeMethodNotFound.
func New(s Stream, h Handler) *Conn {
	pending := make(map[wire.ID]chan *wire.Response, 1)
	wake := make(chan struct{}, 1)
	done := make(chan struct{})
	running := make(map[wire.ID]context.CancelFunc)
	c := &Conn{stream: s, handler: h, pending: pending, wake: wake, done: done, running: running}
	c.ctx, c.cancel = context.WithCancel(context.Background())
	go c.readLoop()
	go c.dispatchLoop()
	return c
}
func (c *Conn) enqueue(req *wire.Request) {
	ctx := c.ctx
	c.mu.Lock()
	if req.IsCall() {
		if _, exists := c.running[req.ID]; exists {
			c.mu.Unlock()
			return
		}
		var cancel context.CancelFunc
		ctx, cancel = context.WithCancel(ctx)
		c.running[req.ID] = cancel
	}
	c.queue = append(c.queue, incoming{req: req, ctx: ctx})
	c.mu.Unlock()
	select {
	case c.wake <- struct{}{}:
	default:
	}
}

func (c *Conn) next() (incoming, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if len(c.queue) == 0 {
		return incoming{}, false
	}
	req := c.queue[0]
	c.queue = c.queue[1:]
	return req, true
}

func (c *Conn) dispatchLoop() {
	for {
		in, ok := c.next()
		if ok {

			if in.req.IsCall() {
				go c.handleCall(in.ctx, in.req)
			} else {
				if c.handler != nil {
					c.handler(in.ctx, in.req)
				}
			}
		} else {
			select {
			case _ = <-c.wake:
				continue
			case _ = <-c.done:
				return
			}
		}
	}
}
func (c *Conn) readLoop() {
	defer close(c.done)
	defer c.cancel()
	for {
		msg, err := c.stream.Read()
		if err != nil {
			return
		}
		switch m := msg.(type) {
		case *wire.Request:
			if m.Method == MethodCancelled {
				c.cancelRunning(m)
			} else {

				c.enqueue(m)
			}

		case *wire.Response:
			c.mu.Lock()
			channel, ok := c.pending[m.ID]
			c.mu.Unlock()
			if ok && channel != nil {
				channel <- m
			}

		}
	}
}

func (c *Conn) cancelRunning(wr *wire.Request) {
	type req struct {
		RequestID json.RawMessage `json:"requestId"`
	}
	var wreq req
	err := json.Unmarshal(wr.Params, &wreq)
	if err != nil {
		_ = err
		return
	}
	req_id, err := wire.MakeID(wreq.RequestID)
	if err != nil {
		_ = err
		return
	}
	c.mu.Lock()
	cancel, ok := c.running[req_id]
	c.mu.Unlock()
	if ok {
		cancel()
	}
}

func (c *Conn) handleCall(ctx context.Context, req *wire.Request) {
	defer func() {
		c.mu.Lock()
		cancel := c.running[req.ID]
		delete(c.running, req.ID)
		c.mu.Unlock()
		cancel()
	}()
	resp := &wire.Response{ID: req.ID}
	if c.handler == nil {
		resp.Error = &wire.Error{Code: wire.CodeMethodNotFound, Message: "Method not found"}
		c.stream.Write(resp)
		return
	}

	value, err := c.handler(ctx, req)
	if ctx.Err() != nil {
		return
	}
	if err == nil {
		resp.Result, err = json.Marshal(value)
	}
	if err != nil {
		var werr *wire.Error
		if errors.As(err, &werr) {
			resp.Error = werr
		} else {
			resp.Error = &wire.Error{Code: wire.CodeInternalError, Message: err.Error()}
		}
		resp.Result = nil
	}
	c.stream.Write(resp)
}

// Call sends a request and waits for its response, which it unmarshals into
// result unless result is nil. An error response is returned as a *wire.Error.
//
// If ctx ends first, Call returns ctx.Err() at once and tells the peer with
// MethodCancelled. A slow peer must not delay the return.
//
// If the connection breaks, Call returns an error wrapping ErrClosed.
func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	var data json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err
		}
		data = b

	}

	ch := make(chan *wire.Response, 1)
	c.mu.Lock()
	c.nextID++
	id := wire.IntID(c.nextID)
	c.pending[id] = ch
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
	}()
	err := c.stream.Write(&wire.Request{ID: id, Method: method, Params: data})
	if err != nil {
		return fmt.Errorf("%w: %v", ErrClosed, err)
	}
	select {
	case <-ctx.Done():
		go c.Notify(context.Background(), MethodCancelled, map[string]any{"requestId": id.Raw()})
		return ctx.Err()
	case <-c.done:
		return ErrClosed
	case resp := <-ch:
		if resp.Error != nil {
			return resp.Error
		}
		if result == nil {
			return nil
		}
		return json.Unmarshal(resp.Result, result)
	}
}

// Notify sends a notification.
func (c *Conn) Notify(ctx context.Context, method string, params any) error {
	var data json.RawMessage
	if params != nil {
		b, err := json.Marshal(params)
		if err != nil {
			return err

		}
		data = b
	}
	return c.stream.Write(&wire.Request{Method: method, Params: data})
}

// Close closes the stream, fails pending calls and cancels running handlers.
// It may be called more than once.
func (c *Conn) Close() error {
	return c.stream.Close()
}
func (c *Conn) Done() <-chan struct{} {
	return c.done
}

// Error mapping for responses to calls:
//
//   - a handler error that is (or wraps) a *wire.Error keeps its code;
//   - any other handler error becomes CodeInternalError;
//   - a call the peer cancelled gets NO response (2026-07-28 stdio rule).
