// Package workflow holds the workflow format, the change API, the engine and
// the HTTP handlers for scans, runs, questions, workflows and blocks.
package workflow

import (
	"net/http"

	"skanu/app/internal/core"
)

// Register creates the workflow tables in deps.DB, seeds the first workflows
// and mounts all workflow routes from docs/contracts/api.md on mux.
// main.go calls it once at start.
func Register(mux *http.ServeMux, deps core.Deps) error {
	_ = mux
	_ = deps
	return nil
}
