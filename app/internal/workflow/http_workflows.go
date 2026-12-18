package workflow

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strconv"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, e *apiError) { writeJSON(w, e.Status, e.Body) }

func readJSON(r *http.Request, v any) *apiError {
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		return fail(http.StatusBadRequest, "bad_request", "Der Rumpf der Anfrage ließ sich nicht lesen.")
	}
	dec := json.NewDecoder(bytesReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return fail(http.StatusBadRequest, "bad_json", "Der Rumpf ist kein gültiges JSON für diesen Endpunkt: "+err.Error())
	}
	return nil
}

func (s *Service) handleBlocks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"blocks": s.reg.Specs()})
}

func (s *Service) handleWorkflowList(w http.ResponseWriter, r *http.Request) {
	list, err := s.st.listWorkflows(r.Context())
	if err != nil {
		writeErr(w, fail(http.StatusInternalServerError, "internal", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"workflows": list})
}

// workflowView is one version as the graph itself plus who made it.
type workflowView struct {
	Workflow
	LatestVersion int    `json:"latestVersion"`
	Parent        int    `json:"parent"`
	Author        string `json:"author"`
	ConfirmedBy   string `json:"confirmedBy,omitempty"`
	Reason        string `json:"reason"`
	CreatedAt     string `json:"createdAt"`
	LogEntryID    string `json:"logEntryId"`
}

func (s *Service) handleWorkflowGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	version := 0
	if v := r.URL.Query().Get("version"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 1 {
			writeErr(w, fail(http.StatusBadRequest, "invalid_version", "version muss eine positive ganze Zahl sein."))
			return
		}
		version = n
	}
	rev, err := s.st.revision(r.Context(), id, version)
	if err == errNotFound {
		writeErr(w, fail(http.StatusNotFound, "not_found", fmt.Sprintf("Den Workflow %q oder diese Fassung gibt es nicht.", id)))
		return
	}
	if err != nil {
		writeErr(w, fail(http.StatusInternalServerError, "internal", err.Error()))
		return
	}
	latest, _ := s.st.currentVersion(r.Context(), id)
	writeJSON(w, http.StatusOK, workflowView{Workflow: rev.Graph, LatestVersion: latest, Parent: rev.Parent, Author: rev.Author,
		ConfirmedBy: rev.ConfirmedBy, Reason: rev.Reason, CreatedAt: ts(rev.CreatedAt), LogEntryID: rev.LogEntryID})
}

func (s *Service) handleWorkflowVersions(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if _, err := s.st.currentVersion(r.Context(), id); err != nil {
		writeErr(w, fail(http.StatusNotFound, "not_found", fmt.Sprintf("Den Workflow %q gibt es nicht.", id)))
		return
	}
	revs, err := s.st.revisions(r.Context(), id)
	if err != nil {
		writeErr(w, fail(http.StatusInternalServerError, "internal", err.Error()))
		return
	}
	type item struct {
		Version     int    `json:"version"`
		Parent      int    `json:"parent"`
		Author      string `json:"author"`
		ConfirmedBy string `json:"confirmedBy"`
		Reason      string `json:"reason"`
		Ops         []Op   `json:"ops"`
		Diff        Diff   `json:"diff"`
		CreatedAt   string `json:"createdAt"`
		LogEntryID  string `json:"logEntryId"`
	}
	out := make([]item, 0, len(revs))
	for _, v := range revs {
		out = append(out, item{v.Version, v.Parent, v.Author, v.ConfirmedBy, v.Reason, v.Ops, v.Diff, ts(v.CreatedAt), v.LogEntryID})
	}
	writeJSON(w, http.StatusOK, map[string]any{"workflowId": id, "versions": out})
}

func (s *Service) handleWorkflowCreate(w http.ResponseWriter, r *http.Request) {
	var req createRequest
	if e := readJSON(r, &req); e != nil {
		writeErr(w, e)
		return
	}
	req.Author, req.ConfirmedBy = s.requestActor(r)
	res, e := s.Create(r.Context(), req)
	if e != nil {
		writeErr(w, e)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}

func (s *Service) handleWorkflowChange(w http.ResponseWriter, r *http.Request) {
	var req changeRequest
	if e := readJSON(r, &req); e != nil {
		writeErr(w, e)
		return
	}
	bodyAuthor := req.Author
	req.Author, req.ConfirmedBy = s.requestActor(r)
	req.Author = preferHuman(r, bodyAuthor, req.Author, true)
	res, e := s.Change(r.Context(), r.PathValue("id"), req)
	if e != nil {
		writeErr(w, e)
		return
	}
	status := http.StatusCreated
	if res.DryRun {
		status = http.StatusOK
	}
	writeJSON(w, status, res)
}

func (s *Service) handleWorkflowRestore(w http.ResponseWriter, r *http.Request) {
	var req restoreRequest
	if e := readJSON(r, &req); e != nil {
		writeErr(w, e)
		return
	}
	req.Author, req.ConfirmedBy = s.requestActor(r)
	req.Author = preferHuman(r, req.Author, req.Author, false)
	res, e := s.Restore(r.Context(), r.PathValue("id"), req)
	if e != nil {
		writeErr(w, e)
		return
	}
	writeJSON(w, http.StatusCreated, res)
}
