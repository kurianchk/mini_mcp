// Package wire is lab 1: the JSON-RPC 2.0 codec and newline framing under MCP.
//
// Implement every function that panics with "TODO". Standard library only.
// Run: go test -race ./wire
package wire

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strconv"
	"sync"
)

// Standard JSON-RPC error codes, plus the one MCP code the labs need.
const (
	CodeParseError         = -32700
	CodeInvalidRequest     = -32600
	CodeMethodNotFound     = -32601
	CodeInvalidParams      = -32602
	CodeInternalError      = -32603
	CodeUnsupportedVersion = -32022
)

// ErrFrameTooLarge is returned by Reader.Read when a line exceeds the limit.
var ErrFrameTooLarge = errors.New("wire: frame too large")

// ID is a request ID: an int64, a string, or (the zero ID) absent.
// It is comparable, so it can be a map key.
type ID struct{ v any }

func IntID(i int64) ID     { return ID{v: i} }
func StringID(s string) ID { return ID{v: s} }

// IsValid reports whether the ID is present.
func (id ID) IsValid() bool { return id.v != nil }

// Raw returns the int64, the string, or nil.
func (id ID) Raw() any { return id.v }

func (id ID) String() string { return fmt.Sprintf("%v", id.v) }

// Message is a *Request or a *Response.
type Message interface{ isMessage() }

// Request is a call if ID is valid, otherwise a notification.
type Request struct {
	ID     ID
	Method string
	Params json.RawMessage // nil if absent
}

// Response answers the call with the same ID. Exactly one of Result and Error
// is set.
type Response struct {
	ID     ID
	Result json.RawMessage
	Error  *Error
}

func (*Request) isMessage()  {}
func (*Response) isMessage() {}

// IsCall reports whether the request expects a response.
func (r *Request) IsCall() bool { return r.ID.IsValid() }

// Error is a JSON-RPC error object. It is also a Go error.
type Error struct {
	Code    int64           `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *Error) Error() string { return fmt.Sprintf("%s (code %d)", e.Message, e.Code) }

// MakeID converts a decoded requestId to an ID. raw must be a JSON string or
// an integer that fits in int64. Anything else, null included, is an error.
//
// Trap: 9007199254740993 must survive. It does not fit in a float64.
func MakeID(raw json.RawMessage) (ID, error) {
	//panic("TODO lab 1: MakeID")
	var id string
	if len(raw) == 0 {
		return ID{}, fmt.Errorf("id is empty")
	}
	if raw[0] == '"' && raw[len(raw)-1] == '"' {
		err := json.Unmarshal([]byte(raw), &id)
		if err != nil {
			return ID{}, err
		}
		return StringID(string(id)), nil
	}
	num_id, err := strconv.ParseInt(string(raw), 10, 64)
	if err != nil {
		return ID{}, err
	}
	return IntID(num_id), nil
}

// Encode returns msg as one line of JSON without the trailing newline.
// It always writes "jsonrpc":"2.0", and omits "id" for notifications.
func Encode(msg Message) ([]byte, error) {
	//	panic("TODO lab 1: Encode")

	type wireRequest struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      any             `json:"id,omitempty"`
		Method  string          `json:"method"`
		Params  json.RawMessage `json:"params,omitempty"`
	}

	type wireResponse struct {
		JSONRPC string          `json:"jsonrpc"`
		ID      any             `json:"id,omitempty"`
		Result  json.RawMessage `json:"result,omitempty"`
		Error   *Error          `json:"error,omitempty"`
	}

	switch message_resolved := msg.(type) {
	case *Request:
		var req = wireRequest{}
		req.JSONRPC = "2.0"
		req.ID = message_resolved.ID.v
		req.Method = message_resolved.Method
		if message_resolved.Params != nil {
			req.Params = message_resolved.Params
		}

		msg_bytes, err := json.Marshal(req)
		if err != nil {
			return nil, err
		}
		return msg_bytes, nil
	case *Response:
		var resp = wireResponse{}
		resp.JSONRPC = "2.0"
		if !message_resolved.ID.IsValid() {
			return nil, fmt.Errorf("invalid id in response")
		}

		resp.ID = message_resolved.ID.v
		if message_resolved.Result == nil && message_resolved.Error == nil {
			return nil, fmt.Errorf("Both result and error are missing")
		}
		if message_resolved.Result != nil && message_resolved.Error != nil {
			return nil, fmt.Errorf("Both result and error are non empty")
		}
		if message_resolved.Result != nil {
			resp.Result = message_resolved.Result
		}
		if message_resolved.Error != nil {
			resp.Error = message_resolved.Error
		}

		msg_bytes, err := json.Marshal(resp)
		if err != nil {
			return nil, err
		}
		return msg_bytes, nil
	default:
		return nil, fmt.Errorf("Wire cannot decode type %T", message_resolved)

	}

}

// Decode parses one message.
//
//   - "jsonrpc" must be exactly "2.0".
//   - A message with "method" is a Request. If it has an "id", MakeID must
//     accept it: MCP forbids a null request ID.
//   - A message without "method" is a Response. It needs a valid "id" and
//     exactly one of "result" and "error".
//   - Field names match case-sensitively.
//
// Traps: encoding/json matches struct fields case-INsensitively, and decoding
// null into most Go types looks the same as the field being absent.
func Decode(data []byte) (Message, error) {
	var message_body map[string]json.RawMessage
	var error_message Message
	req := &Request{}
	err := json.Unmarshal(data, &message_body)
	if err != nil {
		return error_message, err
	}
	jsonrpc, ok := message_body["jsonrpc"]
	if ok {
		var jsonrpc_formatted string
		err = json.Unmarshal(jsonrpc, &jsonrpc_formatted)
		if err != nil {
			return error_message, err
		}
		if jsonrpc_formatted != "2.0" {
			return error_message, fmt.Errorf("jsonrpc not valid")
		}
		method, ok := message_body["method"]
		if ok {
			// this is a request
			var method_string string
			err = json.Unmarshal(method, &method_string)
			if err != nil {
				return error_message, err
			}
			if method_string == "" {
				return error_message, fmt.Errorf(" method is empty")
			}
			req.Method = method_string
			id_raw, ok := message_body["id"]
			if ok {
				id, err := MakeID(id_raw)
				if err != nil {
					return error_message, err
				} else {
					req.ID = id
				}
			}
			req.Params = message_body["params"]
			return req, nil
		} else {
			// this is a response
			resp := &Response{}
			id_raw, ok := message_body["id"]
			if ok {
				id, err := MakeID(id_raw)
				if err != nil {
					return error_message, err
				} else {
					resp.ID = id
				}
			} else {
				return error_message, fmt.Errorf("ID not present in response")
			}

			result, ok := message_body["result"]
			err_val, is_err := message_body["error"]
			if ok || is_err {
				if is_err {
					if string(err_val) == "null" {
						return error_message, fmt.Errorf("error is null")
					}
					var error_formatted Error
					err := json.Unmarshal(err_val, &error_formatted)
					if err != nil {
						return error_message, err
					}
					resp.Error = &error_formatted
				}
				if ok {
					resp.Result = result
				}
				if is_err && ok {
					return error_message, fmt.Errorf("Both error and result are present in response")
				}
				return resp, nil
			} else {
				return error_message, fmt.Errorf("Response has neither result nor error")
			}
		}
	} else {
		return error_message, fmt.Errorf("jsonrpc not set properly")
	}

}

// Reader reads newline-delimited messages.
type Reader struct {
	// Add your fields.
	s   *bufio.Scanner
	max int
}

// NewReader returns a Reader that rejects lines longer than max bytes.
func NewReader(r io.Reader, max int) *Reader {
	//panic("TODO lab 1: NewReader")
	s := bufio.NewScanner(r)
	s.Buffer(nil, max+2)
	return &Reader{s: s, max: max}
}

// Read returns the next message, skipping blank lines. It returns io.EOF at a
// clean end of input, and an error wrapping ErrFrameTooLarge if a line is
// longer than the limit. It must not buffer an unbounded line to find that out.
func (r *Reader) Read() (Message, error) {
	for r.s.Scan() {
		line := r.s.Bytes()
		if len(line) > r.max {
			return nil, ErrFrameTooLarge

		}
		if len(bytes.TrimSpace(line)) == 0 {
			continue
		}
		return Decode(line)
	}
	if r.s.Err() != nil {
		if r.s.Err() == bufio.ErrTooLong {
			return nil, ErrFrameTooLarge
		} else {
			return nil, r.s.Err()
		}

	}
	return nil, io.EOF
}

// Writer writes newline-delimited messages. It is safe for concurrent use.
type Writer struct {
	// Add your fields.
	mu sync.Mutex
	w  io.Writer
}

func NewWriter(w io.Writer) *Writer {
	return &Writer{w: w}
}

// Write encodes msg and emits it, with its newline, in ONE call to the
// underlying writer.
func (w *Writer) Write(msg Message) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	bytes, err := Encode(msg)
	if err != nil {
		return err
	}
	bytes = append(bytes, '\n')
	_, err = w.w.Write(bytes)
	if err != nil {
		return err
	}
	return nil
}
