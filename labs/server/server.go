package server

import (
	"context"
	"encoding/json"
	"fmt"
	"minimcp/tools"
	"minimcp/wire"
)

type Server struct {
	Tools *tools.Registry
}
type callParams struct {
	Name      string          `json:"name"`
	Arguments json.RawMessage `json:"arguments"`
}

func (s *Server) handle(ctx context.Context, req *wire.Request) (any, error) {
	switch req.Method {
	case "tools/list":
		type listResult struct {
			Tools []tools.Tool `json:"tools"`
		}
		return listResult{Tools: s.Tools.List()}, nil

	case "tools/call":

		var req_val callParams
		err := json.Unmarshal([]byte(req.Params), &req_val)
		if err != nil {
			return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: "invalid params: " + err.Error()}
		}
		return s.Tools.Call(ctx, req_val.Name, req_val.Arguments)
	default:
		return nil, &wire.Error{Code: wire.CodeMethodNotFound, Message: fmt.Sprintf("method not found: %s", req.Method)}

	}
}
