// Package workflow holds the workflow format, the change API, the engine and
// the HTTP handlers for scans, runs, questions, workflows and blocks.
package workflow

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"

	"skanu/app/internal/blocks"
	"skanu/app/internal/core"
)

func bytesReader(b []byte) io.Reader { return bytes.NewReader(b) }

// Register creates the workflow tables in deps.DB, seeds the first workflows
// and mounts all workflow routes from docs/contracts/api.md on mux.
// main.go calls it once at start.
func Register(mux *http.ServeMux, deps core.Deps) error {
	_, err := New(mux, deps)
	return err
}

// New does the work of Register and returns the service.
func New(mux *http.ServeMux, deps core.Deps) (*Service, error) {
	if deps.DB == nil {
		return nil, errors.New("workflow: deps.DB fehlt")
	}
	st, err := newStore(deps.DB)
	if err != nil {
		return nil, err
	}
	s := &Service{deps: deps, st: st, reg: blocks.New(deps)}
	s.eng = newEngine(s)
	if err := s.seed(context.Background()); err != nil {
		return nil, err
	}

	mux.HandleFunc("GET /api/blocks", s.handleBlocks)
	mux.HandleFunc("GET /api/workflows", s.handleWorkflowList)
	mux.HandleFunc("POST /api/workflows", s.handleWorkflowCreate)
	mux.HandleFunc("GET /api/workflows/{id}", s.handleWorkflowGet)
	mux.HandleFunc("GET /api/workflows/{id}/versions", s.handleWorkflowVersions)
	mux.HandleFunc("POST /api/workflows/{id}/changes", s.handleWorkflowChange)
	mux.HandleFunc("POST /api/workflows/{id}/restore", s.handleWorkflowRestore)
	s.eng.mount(mux)
	s.eng.watchCorrections()
	s.eng.resume()
	return s, nil
}
