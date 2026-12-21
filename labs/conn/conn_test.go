package conn

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sync"
	"testing"
	"time"

	"minimcp/wire"
)

const patience = 5 * time.Second

// chanStream is an unbuffered in-memory stream, like the SDK's
// InMemoryTransport. Unbuffered is deliberate: buffering hides deadlocks.
type chanStream struct {
	in         <-chan wire.Message
	out        chan<- wire.Message
	closed     chan struct{}
	peerClosed <-chan struct{}
	once       sync.Once
}

func pipe() (*chanStream, *chanStream) {
	ab, ba := make(chan wire.Message), make(chan wire.Message)
	ac, bc := make(chan struct{}), make(chan struct{})
	return &chanStream{in: ba, out: ab, closed: ac, peerClosed: bc},
		&chanStream{in: ab, out: ba, closed: bc, peerClosed: ac}
}

func (s *chanStream) Read() (wire.Message, error) {
	select {
	case m := <-s.in:
		return m, nil
	case <-s.closed:
		return nil, io.EOF
	case <-s.peerClosed:
		return nil, io.EOF
	}
}

func (s *chanStream) Write(m wire.Message) error {
	select {
	case s.out <- m:
		return nil
	case <-s.closed:
		return io.ErrClosedPipe
	case <-s.peerClosed:
		return io.ErrClosedPipe
	}
}

func (s *chanStream) Close() error {
	s.once.Do(func() { close(s.closed) })
	return nil
}

func connect(t *testing.T, client, server Handler) (*Conn, *Conn) {
	t.Helper()
	a, b := pipe()
	c, s := New(a, client), New(b, server)
	t.Cleanup(func() { c.Close(); s.Close() })
	return c, s
}

func testContext(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), patience)
	t.Cleanup(cancel)
	return ctx
}

func wait(t *testing.T, ch <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-ch:
	case <-time.After(patience):
		t.Fatalf("timed out waiting for %s", what)
	}
}

func TestCall(t *testing.T) {
	c, _ := connect(t, nil, func(_ context.Context, req *wire.Request) (any, error) {
		var p struct{ A, B int }
		if err := json.Unmarshal(req.Params, &p); err != nil {
			return nil, err
		}
		return map[string]int{"sum": p.A + p.B}, nil
	})
	var res struct{ Sum int }
	if err := c.Call(testContext(t), "add", map[string]int{"a": 2, "b": 3}, &res); err != nil {
		t.Fatal(err)
	}
	if res.Sum != 5 {
		t.Errorf("sum = %d, want 5", res.Sum)
	}
}

func TestNilHandler(t *testing.T) {
	c, _ := connect(t, nil, nil)
	var werr *wire.Error
	err := c.Call(testContext(t), "x", nil, nil)
	if !errors.As(err, &werr) || werr.Code != wire.CodeMethodNotFound {
		t.Errorf("err = %v, want code %d", err, wire.CodeMethodNotFound)
	}
}

func TestErrorMapping(t *testing.T) {
	c, _ := connect(t, nil, func(_ context.Context, req *wire.Request) (any, error) {
		if req.Method == "coded" {
			return nil, fmt.Errorf("wrapped: %w", &wire.Error{Code: wire.CodeInvalidParams, Message: "bad"})
		}
		return nil, errors.New("boom")
	})
	for method, want := range map[string]int64{"coded": wire.CodeInvalidParams, "plain": wire.CodeInternalError} {
		var werr *wire.Error
		if err := c.Call(testContext(t), method, nil, nil); !errors.As(err, &werr) || werr.Code != want {
			t.Errorf("%s: err = %v, want code %d", method, err, want)
		}
	}
}

// Rule 2. The first call finishes only after the second one has been handled.
func TestCallsRunConcurrently(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	c, _ := connect(t, nil, func(ctx context.Context, req *wire.Request) (any, error) {
		switch req.Method {
		case "first":
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		case "second":
			close(release)
		}
		return struct{}{}, nil
	})
	ctx := testContext(t)
	first := make(chan error, 1)
	go func() { first <- c.Call(ctx, "first", nil, nil) }()
	wait(t, started, "the first call to start")
	if err := c.Call(ctx, "second", nil, nil); err != nil {
		t.Fatal(err)
	}
	if err := <-first; err != nil {
		t.Fatal(err)
	}
}

// Rule 1. A call sees the effects of every notification sent before it.
func TestNotificationsAreOrdered(t *testing.T) {
	const n = 50
	var mu sync.Mutex
	var got []int
	c, _ := connect(t, nil, func(_ context.Context, req *wire.Request) (any, error) {
		if req.Method == "add" {
			var i int
			if err := json.Unmarshal(req.Params, &i); err != nil {
				t.Error(err)
			}
			time.Sleep(time.Millisecond) // give misordered handlers a chance to overtake
			mu.Lock()
			defer mu.Unlock()
			got = append(got, i)
			return nil, nil
		}
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got), nil
	})
	ctx := testContext(t)
	var want []int
	for i := range n {
		if err := c.Notify(ctx, "add", i); err != nil {
			t.Fatal(err)
		}
		want = append(want, i)
	}
	var res []int
	if err := c.Call(ctx, "get", nil, &res); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res, want) {
		t.Errorf("got %v, want %v", res, want)
	}
}

// Rule 3. A notification handler holds up the queue while it calls back to the
// client. The response can arrive only if the read loop is still running.
func TestHandlerCanCallBack(t *testing.T) {
	var server *Conn
	ready, done := make(chan struct{}), make(chan struct{})
	client := func(context.Context, *wire.Request) (any, error) { return "pong", nil }
	c, s := connect(t, client, func(ctx context.Context, _ *wire.Request) (any, error) {
		<-ready
		var res string
		if err := server.Call(ctx, "ping", nil, &res); err != nil || res != "pong" {
			t.Errorf("callback = %q, %v", res, err)
		}
		close(done)
		return nil, nil
	})
	server = s
	close(ready)
	if err := c.Notify(testContext(t), "go", nil); err != nil {
		t.Fatal(err)
	}
	wait(t, done, "the callback")
}

// Rule 4. A blocked notification handler must not hold up a cancellation.
func TestCancelSkipsTheQueue(t *testing.T) {
	started, blocked := make(chan struct{}), make(chan struct{})
	cancelled, unblock := make(chan struct{}), make(chan struct{})
	defer close(unblock)
	c, _ := connect(t, nil, func(ctx context.Context, req *wire.Request) (any, error) {
		switch req.Method {
		case "slow":
			close(started)
			<-ctx.Done()
			close(cancelled)
			return nil, ctx.Err()
		case "block":
			close(blocked)
			<-unblock
		case MethodCancelled:
			t.Error("the Handler received the cancellation")
		}
		return nil, nil
	})
	ctx, cancel := context.WithCancel(testContext(t))
	defer cancel()
	res := make(chan error, 1)
	go func() { res <- c.Call(ctx, "slow", nil, nil) }()
	wait(t, started, "the slow call to start")
	if err := c.Notify(testContext(t), "block", nil); err != nil {
		t.Fatal(err)
	}
	wait(t, blocked, "the queue to block")
	cancel()
	if err := <-res; !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	wait(t, cancelled, "the handler's context to be cancelled")
}

// Here the test plays the peer, and never reads. Call must still return.
func TestCancelDoesNotWaitForPeer(t *testing.T) {
	a, b := pipe()
	defer b.Close()
	c := New(a, nil)
	defer c.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res := make(chan error, 1)
	go func() { res <- c.Call(ctx, "x", nil, nil) }()
	if _, err := b.Read(); err != nil { // take the request, then go silent
		t.Fatal(err)
	}
	cancel()
	select {
	case err := <-res:
		if !errors.Is(err, context.Canceled) {
			t.Errorf("err = %v, want context.Canceled", err)
		}
	case <-time.After(patience):
		t.Fatal("Call is waiting for a peer that is not reading")
	}
}

func TestCancelledCallGetsNoResponse(t *testing.T) {
	a, b := pipe()
	defer b.Close()
	s := New(a, func(ctx context.Context, req *wire.Request) (any, error) {
		if req.Method == "slow" {
			<-ctx.Done()
		}
		return struct{}{}, nil
	})
	defer s.Close()
	for _, m := range []*wire.Request{
		{ID: wire.IntID(1), Method: "slow"},
		{Method: MethodCancelled, Params: json.RawMessage(`{"requestId":1}`)},
		{ID: wire.IntID(2), Method: "fast"},
	} {
		if err := b.Write(m); err != nil {
			t.Fatal(err)
		}
	}
	got := make(chan wire.Message, 2)
	go func() {
		for {
			m, err := b.Read()
			if err != nil {
				return
			}
			got <- m
		}
	}()
	select {
	case m := <-got:
		if r, ok := m.(*wire.Response); !ok || r.ID != wire.IntID(2) {
			t.Fatalf("got %+v, want the response to call 2", m)
		}
	case <-time.After(patience):
		t.Fatal("no response to call 2")
	}
	select {
	case m := <-got:
		t.Errorf("unexpected message after the cancellation: %+v", m)
	case <-time.After(50 * time.Millisecond):
	}
}

func TestPeerDisconnect(t *testing.T) {
	started, cancelled := make(chan struct{}), make(chan struct{})
	a, b := pipe()
	c := New(a, nil)
	s := New(b, func(ctx context.Context, _ *wire.Request) (any, error) {
		close(started)
		<-ctx.Done()
		close(cancelled)
		return nil, ctx.Err()
	})
	defer c.Close()
	defer s.Close()
	res := make(chan error, 1)
	go func() { res <- c.Call(testContext(t), "x", nil, nil) }()
	wait(t, started, "the call to start")
	a.Close()
	if err := <-res; !errors.Is(err, ErrClosed) {
		t.Errorf("pending call: err = %v, want ErrClosed", err)
	}
	wait(t, cancelled, "the handler's context to be cancelled")
	if err := c.Call(testContext(t), "x", nil, nil); !errors.Is(err, ErrClosed) {
		t.Errorf("new call: err = %v, want ErrClosed", err)
	}
}
