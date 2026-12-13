package handler

import (
	"context"
	"strconv"

	"github.com/w89588/dbx-plugin-wsl/internal/execx"
	"github.com/w89588/dbx-plugin-wsl/internal/wslc"
)

// Pin the executor for a single workbench call or resource lease. Jobs keep
// this executor even when the user switches sessions in another window.
type sessionExecutor struct {
	execx.Executor
	id int
}

func (ex sessionExecutor) scope(r execx.Request) execx.Request {
	if r.Tool == execx.ToolWSLc {
		r.Args = append([]string{"--session", strconv.Itoa(ex.id)}, r.Args...)
	}
	return r
}
func (ex sessionExecutor) Run(ctx context.Context, r execx.Request) (execx.Result, error) {
	return ex.Executor.Run(ctx, ex.scope(r))
}
func (ex sessionExecutor) Stream(ctx context.Context, r execx.Request, line execx.LineFunc) (execx.StreamResult, error) {
	return ex.Executor.Stream(ctx, ex.scope(r), line)
}
func (h *Handler) inSession(id int) *Handler {
	if id == 0 {
		return h
	}
	ex := sessionExecutor{Executor: h.Ex, id: id}
	service := wslc.New(ex, h.Jobs)
	service.SessionID = id
	return &Handler{WSL: h.WSL, WSLC: service, Jobs: h.Jobs, Ex: ex}
}
