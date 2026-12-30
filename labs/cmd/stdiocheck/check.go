package main

import (
	"encoding/json"
	"fmt"
	"time"
)

// reply is the part of a server message that the checks need.
type reply struct {
	ID         string // raw JSON, such as `2` or `"a"`. Empty if absent or null
	IsResponse bool   // a result or an error, not a notification
}

// parseReply reads one line of server output. The line must be a JSON object
// with "jsonrpc":"2.0". Anything else is an error, because the spec forbids a
// server from writing anything but MCP messages to stdout.
//
// A message with a "method" is not a response. Without one, it must have a
// "result" or an "error".
//
// Trap: wire.Decode is too strict here. An error response may leave out its ID
// when the server couldn't read the ID of the request.
func parseReply(line []byte) (reply, error) {
	var reply_formatted reply
	var reply_map map[string]json.RawMessage

	err := json.Unmarshal(line, &reply_map)
	if err != nil {
		return reply_formatted, err
	}
	if string(reply_map["jsonrpc"]) != `"2.0"` {
		return reply{}, fmt.Errorf("invalid jsonrpc version")
	}

	id, idPresent := reply_map["id"]
	_, methodPresent := reply_map["method"]
	_, resultPresent := reply_map["result"]
	_, errorPresent := reply_map["error"]

	if idPresent && string(id) == "null" {
		reply_formatted.ID = ""
	} else {
		reply_formatted.ID = string(id)
	}
	reply_formatted.IsResponse = !methodPresent

	if !methodPresent && !resultPresent && !errorPresent {
		return reply_formatted, fmt.Errorf("no result, method or error")
	}

	return reply_formatted, nil
}

// Verdict says how a server coped with one message.
type Verdict int

const (
	Answered Verdict = iota // responded to the message and kept working
	Ignored                 // no response to the message, but kept working
	Dirty                   // kept working, but wrote something else to stdout
	Stuck                   // still running, but the next request got no response
	Died                    // exited, or closed its input or output
	Unusable                // didn't answer the first request, so nothing was tested
)

func (v Verdict) String() string {
	names := []string{"answered", "ignored", "dirty output", "stuck", "died", "unusable"}
	if v < 0 || int(v) >= len(names) {
		return fmt.Sprintf("Verdict(%d)", int(v))
	}
	return names[v]
}

// Fails reports whether the verdict should fail the run.
func (v Verdict) Fails() bool { return v != Answered && v != Ignored }

// Report is the outcome of sending one test message.
type Report struct {
	Message Message
	Verdict Verdict
	Detail  string // for people: the exit status, or the offending output
}

// The IDs of the two valid requests. Test messages never use them.
const (
	firstID = 1
	nextID  = 2
)

// settle is how long check waits for a late response to the test message.
const settle = 200 * time.Millisecond

// check starts a fresh server and does this:
//
//  1. Send validRequest(firstID) and wait for its response.
//  2. Send m.Line.
//  3. Send validRequest(nextID) and wait for its response.
//  4. If nothing has responded to m yet, keep listening for the settle time.
//  5. Stop the server.
//
// An error response to a valid request is fine: the server is alive.
//
// timeout applies to each of the first three steps. If several verdicts apply, the
// one listed last in the constants wins. Dirty covers the whole exchange, so a
// startup banner counts.
//
// The detail of Died contains the exit status, and the detail of Dirty contains
// the offending output, shortened if it is long.
//
// Traps:
//   - Servers run calls concurrently, so the response to m can arrive after the
//     response to nextID. That is what step 4 is for.
//   - A server that writes notifications non-stop must not extend the timeout.
//   - A notification is not a response to the test message.
//   - A server can answer the test message and exit afterwards. That is Died.
func check(argv []string, m Message, timeout time.Duration) Report {
	panic("TODO lab 7: check")
}
