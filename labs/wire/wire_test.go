package wire

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
)

func TestDecodeRequest(t *testing.T) {
	msg, err := Decode([]byte(`{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{"cursor":"a"}}`))
	if err != nil {
		t.Fatal(err)
	}
	req, ok := msg.(*Request)
	if !ok {
		t.Fatalf("got %T, want *Request", msg)
	}
	if req.ID != IntID(1) || req.Method != "tools/list" || string(req.Params) != `{"cursor":"a"}` {
		t.Errorf("got %+v", req)
	}
	if !req.IsCall() {
		t.Error("IsCall = false, want true")
	}
}

func TestDecodeNotification(t *testing.T) {
	msg, err := Decode([]byte(`{"jsonrpc":"2.0","method":"notifications/cancelled"}`))
	if err != nil {
		t.Fatal(err)
	}
	req, ok := msg.(*Request)
	if !ok || req.IsCall() {
		t.Fatalf("got %T %+v, want a notification", msg, msg)
	}
}

func TestDecodeResponse(t *testing.T) {
	msg, err := Decode([]byte(`{"jsonrpc":"2.0","id":"x","error":{"code":-32601,"message":"nope"}}`))
	if err != nil {
		t.Fatal(err)
	}
	resp, ok := msg.(*Response)
	if !ok {
		t.Fatalf("got %T, want *Response", msg)
	}
	if resp.ID != StringID("x") || resp.Error == nil || resp.Error.Code != CodeMethodNotFound {
		t.Errorf("got %+v", resp)
	}
}

func TestIDKeepsPrecision(t *testing.T) {
	msg, err := Decode([]byte(`{"jsonrpc":"2.0","id":9007199254740993,"method":"m"}`))
	if err != nil {
		t.Fatal(err)
	}
	if got := msg.(*Request).ID; got != IntID(9007199254740993) {
		t.Errorf("ID = %v, want 9007199254740993 (did it pass through a float64?)", got)
	}
}

func TestIntAndStringIDsDiffer(t *testing.T) {
	if IntID(1) == StringID("1") {
		t.Error(`IntID(1) == StringID("1")`)
	}
}

func TestDecodeRejects(t *testing.T) {
	for name, in := range map[string]string{
		"not JSON":            `{`,
		"wrong version":       `{"jsonrpc":"1.0","id":1,"method":"m"}`,
		"missing version":     `{"id":1,"method":"m"}`,
		"null request ID":     `{"jsonrpc":"2.0","id":null,"method":"m"}`,
		"fractional ID":       `{"jsonrpc":"2.0","id":1.5,"method":"m"}`,
		"object ID":           `{"jsonrpc":"2.0","id":{},"method":"m"}`,
		"method not a string": `{"jsonrpc":"2.0","id":1,"method":7}`,
		"response without ID": `{"jsonrpc":"2.0","result":{}}`,
		"result and error":    `{"jsonrpc":"2.0","id":1,"result":{},"error":{"code":1,"message":"x"}}`,
		"neither":             `{"jsonrpc":"2.0","id":1}`,
		"wrong-case method":   `{"jsonrpc":"2.0","id":1,"METHOD":"m"}`,
	} {
		t.Run(name, func(t *testing.T) {
			if msg, err := Decode([]byte(in)); err == nil {
				t.Errorf("Decode(%s) = %+v, want an error", in, msg)
			}
		})
	}
}

func TestEncode(t *testing.T) {
	for name, tc := range map[string]struct {
		msg  Message
		want map[string]string // field name to raw JSON
	}{
		"call": {
			&Request{ID: IntID(7), Method: "m", Params: json.RawMessage(`{"a":1}`)},
			map[string]string{"jsonrpc": `"2.0"`, "id": `7`, "method": `"m"`, "params": `{"a":1}`},
		},
		"notification": {
			&Request{Method: "m"},
			map[string]string{"jsonrpc": `"2.0"`, "method": `"m"`},
		},
		"result": {
			&Response{ID: StringID("s"), Result: json.RawMessage(`{}`)},
			map[string]string{"jsonrpc": `"2.0"`, "id": `"s"`, "result": `{}`},
		},
		"error": {
			&Response{ID: IntID(1), Error: &Error{Code: -32603, Message: "x"}},
			map[string]string{"jsonrpc": `"2.0"`, "id": `1`, "error": `{"code":-32603,"message":"x"}`},
		},
	} {
		t.Run(name, func(t *testing.T) {
			data, err := Encode(tc.msg)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]json.RawMessage
			if err := json.Unmarshal(data, &got); err != nil {
				t.Fatalf("Encode wrote invalid JSON %q: %v", data, err)
			}
			if len(got) != len(tc.want) {
				t.Errorf("got fields %s, want exactly %v", data, tc.want)
			}
			for k, want := range tc.want {
				if string(got[k]) != want {
					t.Errorf("%s = %s, want %s", k, got[k], want)
				}
			}
		})
	}
}

// The stdio transport forbids newlines inside a message. Params can arrive
// pretty-printed, so Encode has to cope.
func TestEncodeHasNoNewlines(t *testing.T) {
	data, err := Encode(&Request{ID: IntID(1), Method: "m", Params: json.RawMessage("{\n  \"a\": \"x\\ny\"\n}")})
	if err != nil {
		t.Fatal(err)
	}
	if bytes.ContainsAny(data, "\r\n") {
		t.Errorf("Encode wrote a line break: %q", data)
	}
}

func TestReader(t *testing.T) {
	in := `{"jsonrpc":"2.0","id":1,"method":"a"}` + "\n\n" +
		`{"jsonrpc":"2.0","id":2,"method":"b"}` + "\r\n"
	r := NewReader(strings.NewReader(in), 1024)
	for _, want := range []string{"a", "b"} {
		msg, err := r.Read()
		if err != nil {
			t.Fatal(err)
		}
		if got := msg.(*Request).Method; got != want {
			t.Errorf("method = %q, want %q", got, want)
		}
	}
	if _, err := r.Read(); err != io.EOF {
		t.Errorf("err = %v, want io.EOF", err)
	}
}

// bufio.Scanner stops at 64 KiB by default. Tool results are often larger.
func TestReaderLongLine(t *testing.T) {
	line := `{"jsonrpc":"2.0","method":"m","params":{"s":"` + strings.Repeat("x", 200_000) + `"}}`
	r := NewReader(strings.NewReader(line+"\n"), 1<<20)
	if _, err := r.Read(); err != nil {
		t.Fatalf("200 KB line under a 1 MiB limit: %v", err)
	}
}

// endless never sends a newline. Reading it must stop soon after the limit.
type endless struct{ n int }

func (e *endless) Read(p []byte) (int, error) {
	if e.n > 1<<20 {
		return 0, errors.New("read over 1 MiB for a 1000-byte limit")
	}
	for i := range p {
		p[i] = 'x'
	}
	e.n += len(p)
	return len(p), nil
}

func TestReaderLimit(t *testing.T) {
	if _, err := NewReader(&endless{}, 1000).Read(); !errors.Is(err, ErrFrameTooLarge) {
		t.Errorf("err = %v, want ErrFrameTooLarge", err)
	}
}

// countingWriter records each Write call. It has no lock on purpose: with
// -race, an unsynchronized Writer fails here.
type countingWriter struct {
	buf   bytes.Buffer
	calls int
}

func (w *countingWriter) Write(p []byte) (int, error) {
	w.calls++
	return w.buf.Write(p)
}

func TestWriterConcurrent(t *testing.T) {
	const n = 100
	var cw countingWriter
	w := NewWriter(&cw)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := w.Write(&Request{ID: IntID(int64(i)), Method: "m"}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if cw.calls != n {
		t.Errorf("underlying Write called %d times, want %d: one call per message", cw.calls, n)
	}
	seen := map[ID]bool{}
	r := NewReader(&cw.buf, 1024)
	for {
		msg, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		seen[msg.(*Request).ID] = true
	}
	if len(seen) != n {
		t.Errorf("read back %d messages, want %d", len(seen), n)
	}
}
