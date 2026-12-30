package main

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"testing"
	"time"
)

// patience is for servers that should respond. impatience is for servers that
// never will: it is the time such a test takes, and it still has to be long
// enough for a process to start.
const (
	patience   = 20 * time.Second
	impatience = 2 * time.Second
)

// The test binary doubles as the server under test: with "fake-server" as its
// first argument it plays one, and the second argument picks its flaw.
func TestMain(m *testing.M) {
	if len(os.Args) == 3 && os.Args[1] == "fake-server" {
		fakeServer(os.Args[2])
		os.Exit(0)
	}
	// Under -race, a Go program sleeps for a second before it exits. The fake
	// servers inherit this setting, which turns that off.
	os.Setenv("GORACE", "atexit_sleep_ms=0")
	os.Exit(m.Run())
}

func fake(t *testing.T, flaw string) []string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return []string{exe, "fake-server", flaw}
}

const notification = `{"jsonrpc":"2.0","method":"notifications/message","params":{}}`

func fakeServer(flaw string) {
	say := func(s string) { fmt.Println(s) }
	parseError := func() { say(`{"jsonrpc":"2.0","error":{"code":-32700,"message":"parse error"}}`) }
	respond := func(id int) { say(fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"pid":%d}}`, id, os.Getpid())) }

	switch flaw {
	case "exits at once":
		os.Exit(4)
	case "never answers":
		io.Copy(io.Discard, os.Stdin)
		return
	case "never reads":
		time.Sleep(time.Minute)
	case "prints a banner":
		say("Server started")
	case "logs a lot":
		os.Stderr.Write(bytes.Repeat([]byte("log line\n"), 1<<17))
	case "sends a blank line":
		say("")
	}

	in := bufio.NewReader(os.Stdin)
	for {
		line, err := in.ReadBytes('\n')
		if err != nil {
			break
		}
		switch {
		case bytes.Equal(line, validRequest(firstID)):
			switch flaw {
			case "answers with errors":
				say(`{"jsonrpc":"2.0","id":1,"error":{"code":-32601,"message":"no tools"}}`)
			case "long answers":
				say(`{"jsonrpc":"2.0","id":1,"result":{"x":"` + strings.Repeat("x", 1<<20) + `"}}`)
			default:
				respond(firstID)
			}
			continue
		case bytes.Equal(line, validRequest(nextID)):
			respond(nextID)
			switch flaw {
			case "answers out of order":
				parseError()
			case "exits a little later":
				time.Sleep(20 * time.Millisecond)
				os.Exit(3)
			}
			continue
		}

		// Anything else is the test message.
		switch flaw {
		case "ignores", "answers out of order", "exits a little later":
		case "notifies":
			say(notification)
		case "exits 0":
			os.Exit(0)
		case "exits 3":
			os.Exit(3)
		case "answers then exits":
			parseError()
			os.Exit(3)
		case "prints then exits":
			say("panic: oops")
			os.Exit(3)
		case "prints a log line":
			say("cannot parse message")
		case "prints a number":
			say("42")
		case "stops answering":
			io.Copy(io.Discard, in)
			return
		case "stops reading":
			time.Sleep(time.Minute)
		case "swallows the next line":
			in.ReadBytes('\n')
		case "only notifies":
			for {
				say(notification)
				time.Sleep(10 * time.Millisecond)
			}
		default:
			parseError()
		}
	}
	if flaw == "ignores end of input" {
		time.Sleep(time.Minute)
	}
}

// Step 1.

func TestParseReply(t *testing.T) {
	good := []struct {
		name, line string
		want       reply
	}{
		{"result", `{"jsonrpc":"2.0","id":2,"result":{}}`, reply{ID: `2`, IsResponse: true}},
		{"string ID", `{"jsonrpc":"2.0","id":"2","result":{}}`, reply{ID: `"2"`, IsResponse: true}},
		{"error", `{"jsonrpc":"2.0","id":2,"error":{"code":1,"message":"x"}}`, reply{ID: `2`, IsResponse: true}},
		{"error without ID", `{"jsonrpc":"2.0","error":{"code":-32700,"message":"x"}}`, reply{IsResponse: true}},
		{"error with null ID", `{"jsonrpc":"2.0","id":null,"error":{"code":-32700,"message":"x"}}`, reply{IsResponse: true}},
		{"notification", notification, reply{}},
		{"carriage return", "{\"jsonrpc\":\"2.0\",\"id\":2,\"result\":{}}\r", reply{ID: `2`, IsResponse: true}},
	}
	for _, tt := range good {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseReply([]byte(tt.line))
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.want {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}

	bad := map[string]string{
		"text":            `Server started`,
		"number":          `42`,
		"null":            `null`,
		"array":           `[{"jsonrpc":"2.0","id":2,"result":{}}]`,
		"missing version": `{"id":2,"result":{}}`,
		"wrong version":   `{"jsonrpc":"1.0","id":2,"result":{}}`,
		"nothing in it":   `{"jsonrpc":"2.0","id":2}`,
	}
	for name, line := range bad {
		t.Run(name, func(t *testing.T) {
			if got, err := parseReply([]byte(line)); err == nil {
				t.Errorf("accepted %s as %+v", line, got)
			}
		})
	}
}

// Step 2.

func startFake(t *testing.T, flaw string) *process {
	t.Helper()
	p, err := start(fake(t, flaw))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if t.Failed() {
			return // stop may be what is broken
		}
		p.stop()
	})
	return p
}

func mustSend(t *testing.T, p *process, line []byte) {
	t.Helper()
	if err := p.send(line, time.Now().Add(patience)); err != nil {
		t.Fatalf("send: %v", err)
	}
}

func mustRecv(t *testing.T, p *process) string {
	t.Helper()
	line, err := p.recv(time.Now().Add(patience))
	if err != nil {
		t.Fatalf("recv: %v", err)
	}
	return string(line)
}

// within fails the test, instead of hanging it, when f doesn't return.
func within(t *testing.T, d time.Duration, what string, f func()) {
	t.Helper()
	done := make(chan struct{})
	go func() { defer close(done); f() }()
	select {
	case <-done:
	case <-time.After(d):
		t.Fatalf("%s did not return within %v", what, d)
	}
}

func TestProcessExchange(t *testing.T) {
	t.Parallel()
	p := startFake(t, "none")
	mustSend(t, p, validRequest(firstID))
	if got := mustRecv(t, p); !strings.Contains(got, `"id":1`) || strings.HasSuffix(got, "\n") {
		t.Errorf("got %q, want the response to request 1 without its newline", got)
	}
	if got := p.stop(); got != "exit status 0" {
		t.Errorf("stop returned %q, want %q", got, "exit status 0")
	}
}

func TestProcessStartFails(t *testing.T) {
	t.Parallel()
	if _, err := start([]string{"./no-such-server"}); err == nil {
		t.Error("start accepted a command that doesn't exist")
	}
}

func TestProcessRecvSkipsBlankLines(t *testing.T) {
	t.Parallel()
	p := startFake(t, "sends a blank line")
	mustSend(t, p, validRequest(firstID))
	if got := mustRecv(t, p); !strings.Contains(got, `"id":1`) {
		t.Errorf("got %q, want the response to request 1", got)
	}
}

func TestProcessRecvLongLine(t *testing.T) {
	t.Parallel()
	p := startFake(t, "long answers")
	mustSend(t, p, validRequest(firstID))
	if got := mustRecv(t, p); len(got) < 1<<20 {
		t.Errorf("got %d bytes, want the whole line of over %d", len(got), 1<<20)
	}
}

func TestProcessRecvTimesOut(t *testing.T) {
	t.Parallel()
	p := startFake(t, "never answers")
	within(t, patience, "recv", func() {
		if _, err := p.recv(time.Now().Add(50 * time.Millisecond)); !errors.Is(err, errTimeout) {
			t.Errorf("got error %v, want errTimeout", err)
		}
	})
}

func TestProcessRecvDrainsBeforeGone(t *testing.T) {
	t.Parallel()
	p := startFake(t, "prints then exits")
	mustSend(t, p, []byte("bad\n"))
	if got := mustRecv(t, p); got != "panic: oops" {
		t.Errorf("got %q, want the line written before the exit", got)
	}
	for range 2 {
		if _, err := p.recv(time.Now().Add(patience)); !errors.Is(err, errGone) {
			t.Errorf("got error %v, want errGone", err)
		}
	}
	if got := p.stop(); got != "exit status 3" {
		t.Errorf("stop returned %q, want %q", got, "exit status 3")
	}
}

func TestProcessSendTimesOut(t *testing.T) {
	t.Parallel()
	p := startFake(t, "never reads")
	within(t, patience, "send", func() {
		err := p.send(make([]byte, 5<<20), time.Now().Add(100*time.Millisecond))
		if !errors.Is(err, errTimeout) {
			t.Errorf("got error %v, want errTimeout", err)
		}
	})
	within(t, patience, "stop after a blocked send", func() { p.stop() })
}

func TestProcessSendToGoneServer(t *testing.T) {
	t.Parallel()
	p := startFake(t, "exits at once")
	if _, err := p.recv(time.Now().Add(patience)); !errors.Is(err, errGone) {
		t.Fatalf("recv: got error %v, want errGone", err)
	}
	// The output can end a moment before the input does.
	var err error
	for range 100 {
		if err = p.send(validRequest(firstID), time.Now().Add(patience)); err != nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if !errors.Is(err, errGone) {
		t.Errorf("send: got error %v, want errGone", err)
	}
}

func TestProcessStopKills(t *testing.T) {
	t.Parallel()
	p := startFake(t, "ignores end of input")
	mustSend(t, p, validRequest(firstID))
	line := mustRecv(t, p)
	var id, pid int
	if _, err := fmt.Sscanf(line, `{"jsonrpc":"2.0","id":%d,"result":{"pid":%d}}`, &id, &pid); err != nil {
		t.Fatalf("parsing %q: %v", line, err)
	}
	within(t, patience, "stop", func() { p.stop() })

	server, err := os.FindProcess(pid)
	if err != nil {
		return // no such process
	}
	if err := server.Signal(syscall.Signal(0)); err == nil {
		t.Errorf("process %d still exists after stop: kill it, then wait for it", pid)
	}
}

// Step 3.

func TestCheck(t *testing.T) {
	bad := Message{Name: "bad", Line: []byte("bad\n")}
	big := Message{Name: "big", Line: append(bytes.Repeat([]byte("x"), 5<<20), '\n')}

	tests := []struct {
		flaw   string
		msg    Message
		want   Verdict
		detail string
	}{
		{"none", bad, Answered, ""},
		{"none", big, Answered, ""},
		{"none", Message{Name: "valid", Line: validRequest(5)}, Answered, ""},
		{"answers with errors", bad, Answered, ""},
		{"long answers", bad, Answered, ""},
		{"logs a lot", bad, Answered, ""},
		{"ignores end of input", bad, Answered, ""},
		{"answers out of order", bad, Answered, ""},
		{"ignores", bad, Ignored, ""},
		{"notifies", bad, Ignored, ""},
		{"prints a banner", bad, Dirty, "Server started"},
		{"prints a log line", bad, Dirty, "cannot parse message"},
		{"prints a number", bad, Dirty, "42"},
		{"exits 0", bad, Died, "exit status 0"},
		{"exits 3", bad, Died, "exit status 3"},
		{"exits 3", big, Died, "exit status 3"},
		{"answers then exits", bad, Died, "exit status 3"},
		{"exits a little later", bad, Died, "exit status 3"},
		{"prints then exits", bad, Died, "exit status 3"},
		{"stops answering", bad, Stuck, ""},
		{"stops reading", bad, Stuck, ""},
		{"swallows the next line", bad, Stuck, ""},
		{"only notifies", bad, Stuck, ""},
		{"never answers", bad, Unusable, ""},
		{"exits at once", bad, Unusable, ""},
	}
	for _, tt := range tests {
		t.Run(tt.flaw+"/"+tt.msg.Name, func(t *testing.T) {
			t.Parallel()
			timeout := patience
			if tt.want == Stuck || tt.want == Unusable {
				timeout = impatience
			}
			var got Report
			within(t, 2*patience, "check", func() { got = check(fake(t, tt.flaw), tt.msg, timeout) })
			if got.Verdict != tt.want {
				t.Errorf("got %q (%s), want %q", got.Verdict, got.Detail, tt.want)
			}
			if !strings.Contains(got.Detail, tt.detail) {
				t.Errorf("got detail %q, want it to contain %q", got.Detail, tt.detail)
			}
			if got.Message.Name != tt.msg.Name {
				t.Errorf("report is for message %q, want %q", got.Message.Name, tt.msg.Name)
			}
		})
	}
}

func TestCheckCommandNotFound(t *testing.T) {
	t.Parallel()
	got := check([]string{"./no-such-server"}, messages()[0], patience)
	if got.Verdict != Unusable || got.Detail == "" {
		t.Errorf("got %q with detail %q, want %q and a reason", got.Verdict, got.Detail, Unusable)
	}
}

// Step 4.

func TestRun(t *testing.T) {
	server := func(flaw string, flags ...string) []string {
		return append(append(flags, "--"), fake(t, flaw)...)
	}
	tests := []struct {
		name string
		args []string
		want int
	}{
		{"survives", server("none"), exitOK},
		{"ignores", server("ignores"), exitOK},
		{"dies", server("exits 0"), exitFail},
		{"unusable", server("exits at once"), exitFail},
		{"no separator", fake(t, "none"), exitOK},
		{"timeout flag", server("stops answering", "-timeout", "1s", "-run", "^batch$"), exitFail},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			var stdout, stderr bytes.Buffer
			within(t, 3*patience, "run", func() {
				if got := run(tt.args, &stdout, &stderr); got != tt.want {
					t.Errorf("got exit code %d, want %d\n%s%s", got, tt.want, &stdout, &stderr)
				}
			})
		})
	}
}

func TestRunOutput(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	run(append([]string{"--"}, fake(t, "exits 3")...), &stdout, &stderr)
	lines := strings.Split(stdout.String(), "\n")
	for _, m := range messages() {
		found := false
		for _, l := range lines {
			if strings.Contains(l, m.Name) && strings.Contains(l, Died.String()) && strings.Contains(l, "exit status 3") {
				found = true
			}
		}
		if !found {
			t.Errorf("no line has %q, its verdict and its detail in:\n%s", m.Name, &stdout)
		}
	}
}

func TestRunFilter(t *testing.T) {
	t.Parallel()
	var stdout, stderr bytes.Buffer
	args := append([]string{"-run", "^id is", "--"}, fake(t, "none")...)
	if got := run(args, &stdout, &stderr); got != exitOK {
		t.Errorf("got exit code %d, want %d", got, exitOK)
	}
	for _, m := range messages() {
		want := strings.HasPrefix(m.Name, "id is")
		if got := strings.Contains(stdout.String(), m.Name); got != want {
			t.Errorf("message %q in the output: got %t, want %t", m.Name, got, want)
		}
	}
}

func TestRunUsageErrors(t *testing.T) {
	for name, args := range map[string][]string{
		"no command":        {},
		"only a separator":  {"--"},
		"unknown flag":      {"-nope", "--", "./server"},
		"bad regexp":        {"-run", "(", "--", "./server"},
		"nothing selected":  {"-run", "no such message", "--", "./server"},
		"timeout not above": {"-timeout", "0s", "--", "./server"},
	} {
		t.Run(name, func(t *testing.T) {
			var stdout, stderr bytes.Buffer
			if got := run(args, &stdout, &stderr); got != exitUsage {
				t.Errorf("got exit code %d, want %d", got, exitUsage)
			}
			if stderr.Len() == 0 {
				t.Error("nothing on stderr to explain the problem")
			}
			if stdout.Len() != 0 {
				t.Errorf("unexpected output: %s", &stdout)
			}
		})
	}
}
