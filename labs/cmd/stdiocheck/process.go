package main

import (
	"bufio"
	"errors"
	"io"
	"os/exec"
	"time"
)

var (
	// errTimeout means the deadline passed. The server may still be running.
	errTimeout = errors.New("timed out")
	// errGone means the server closed its input or output, or exited.
	errGone = errors.New("server is gone")
)

// grace is how long stop waits for the server to exit after its input closes.
const grace = 500 * time.Millisecond

// process is a running server.
//
// You can't build it on conn.Conn. The point is to send bytes that wire.Encode
// refuses to write, and to see exactly what comes back.
type process struct {
	// Add your fields. Decide which goroutine owns stdout, and what tells you
	// that it has finished.
	cmd   *exec.Cmd
	stdin io.WriteCloser
	lines chan []byte
}

// start runs argv[0] with the remaining arguments. The server's stderr is
// discarded: the spec allows logging there, and it is no sign of failure.
//
// Trap: a server that logs a lot blocks if nobody drains its stderr.
func start(argv []string) (*process, error) {
	process := exec.Command(argv[0], argv[1:]...)

	stdin, err := process.StdinPipe()
	if err != nil {
		return nil, err
	}
	_ = stdin

	stdout, err := process.StdoutPipe()
	if err != nil {
		return nil, err
	}

	err = process.Start()
	if err != nil {
		return nil, err
	}
	p := process{cmd: &process, lines: make(chan []byte)}
	go func() {
		defer close(p.lines)
		r := bufio.NewReader(stdout)
		for {
			line, err := r.ReadBytes('\n')
			if err != nil {
				return
			}
			p.lines <- line
		}
	}()

	return &p, nil
}

// send writes line to the server's stdin, exactly as given. It returns
// errTimeout if the server hasn't taken all of it by the deadline, and errGone
// if the server no longer reads.
//
// Trap: a pipe holds only a few dozen kilobytes. Writing 5 MiB to a server that
// stopped reading blocks forever.
func (p *process) send(line []byte, deadline time.Time) error {
	panic("TODO lab 7: send")
}

// recv returns the server's next line of output without its newline, skipping
// blank lines. It returns errTimeout at the deadline. Once the output has ended
// it returns errGone, but only after returning every line that came before.
//
// Trap: a reply can be longer than bufio.Scanner's default limit.
func (p *process) recv(deadline time.Time) ([]byte, error) {
	select {
	case line, ok := <-p.lines:
		return errGone

	case <-time.After(time.Until(deadline)):
		return errTimeout
	}
}

// stop ends the server and returns its exit status, such as "exit status 0".
// It follows the shutdown order in the spec: close stdin, wait for the server
// to exit, and kill it if it is still there after the grace period.
//
// Afterwards the process is gone and has been waited for, so it leaves no
// zombie behind.
//
// Trap: read the documentation of exec.Cmd.StdoutPipe about when it is safe to
// call Wait.
func (p *process) stop() string {
	return ""
}
