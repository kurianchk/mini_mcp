package server

import (
	"context"
	"io"
	"minimcp/conn"
	"minimcp/wire"
)

var maxMessage = 4 << 20

type Stdio struct {
	*wire.Reader
	*wire.Writer
	in io.Closer
}

func NewStdio(in io.ReadCloser, out io.Writer) *Stdio {
	return &Stdio{Reader: wire.NewReader(in, maxMessage), Writer: wire.NewWriter(out), in: in}
}
func (s *Stdio) Close() error { return s.in.Close() }
func (s *Server) Run(ctx context.Context, stream conn.Stream) error {
	c := conn.New(stream, s.handle)
	select {
	case <-ctx.Done():
		c.Close()
		return ctx.Err()

	case <-c.Done():
		// client left

		return nil

	}
}
