// Command stdiocheck is lab 7: it sends bad messages to an MCP server on stdio
// and reports whether the server survives each one.
//
//	go run ./cmd/stdiocheck -- ./my-server --its-args
//
// Implement every function that panics with "TODO". Standard library only.
// Run: go test -race ./cmd/stdiocheck
package main

import (
	"io"
	"os"
)

func main() { os.Exit(run(os.Args[1:], os.Stdout, os.Stderr)) }

// Exit codes returned by run.
const (
	exitOK    = 0 // no report fails
	exitFail  = 1 // at least one report fails
	exitUsage = 2 // bad flags, no command, or no test message selected
)

// run is the whole command. args excludes the program name.
//
// Flags:
//
//	-timeout duration   how long to wait for each step, above zero (default 5s)
//	-run regexp         only send the test messages whose name matches
//
// Everything after the flags is the server command. "--" ends the flags.
//
// It prints one line per test message to stdout, with the name, the verdict and
// the detail. Usage errors go to stderr and nothing is started.
//
// Trap: flag.Parse exits the process on a bad flag. Use a flag.FlagSet with
// flag.ContinueOnError, or your tests will end early.
func run(args []string, stdout, stderr io.Writer) int {
	panic("TODO lab 7: run")
}
