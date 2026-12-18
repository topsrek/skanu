package workflow

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strconv"
	"strings"

	"skanu/app/internal/blocks"
	"skanu/app/internal/core"
)

func (e *engine) mount(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/scans", e.handleScan)
	mux.HandleFunc("POST /api/runs", e.handleRunStart)
	mux.HandleFunc("GET /api/runs", e.handleRunList)
	mux.HandleFunc("GET /api/runs/stats", e.handleStats)
	mux.HandleFunc("GET /api/runs/{id}", e.handleRunGet)
	mux.HandleFunc("GET /api/runs/{id}/events", e.handleRunEvents)
	mux.HandleFunc("POST /api/runs/{id}/answers", e.handleAnswer)
	mux.HandleFunc("GET /api/questions", e.handleQuestions)
}

const maxUpload = 40 << 20

func (e *engine) handleScan(w http.ResponseWriter, r *http.Request) {
	if e.s.deps.Blobs == nil {
		writeErr(w, fail(http.StatusInternalServerError, "internal", "Die Zwischenablage fehlt."))
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 200<<20)
	if err := r.ParseMultipartForm(32 << 20); err != nil {
		writeErr(w, fail(http.StatusBadRequest, "bad_upload", "Erwartet wird multipart/form-data mit dem Feld files."))
		return
	}
	files := r.MultipartForm.File["files"]
	if len(files) == 0 {
		files = r.MultipartForm.File["file"]
	}
	if len(files) == 0 {
		writeErr(w, fail(http.StatusBadRequest, "no_files", "Es wurde keine Datei im Feld files geschickt."))
		return
	}
	docType := strings.TrimSpace(r.FormValue("docType"))
	type item struct {
		ID       string `json:"id"`
		FileName string `json:"fileName"`
		Status   string `json:"status"`
		Error    string `json:"error,omitempty"`
	}
	out := []item{}
	for _, fh := range files {
		f, err := fh.Open()
		if err != nil {
			out = append(out, item{FileName: fh.Filename, Status: RFehler, Error: "Datei ließ sich nicht lesen."})
			continue
		}
		data, err := io.ReadAll(io.LimitReader(f, maxUpload+1))
		f.Close()
		if err != nil || len(data) == 0 || len(data) > maxUpload {
			out = append(out, item{FileName: fh.Filename, Status: RFehler, Error: "Datei ist leer oder größer als 40 MB."})
			continue
		}
		mime := guessMime(fh.Filename, fh.Header.Get("Content-Type"))
		ref, err := e.s.deps.Blobs.Put(r.Context(), data, mime)
		if err != nil {
			out = append(out, item{FileName: fh.Filename, Status: RFehler, Error: "Datei ließ sich nicht ablegen: " + err.Error()})
			continue
		}
		run, err := e.start(r.Context(), ref, mime, fh.Filename, docType)
		if err != nil {
			out = append(out, item{FileName: fh.Filename, Status: RFehler, Error: err.Error()})
			continue
		}
		out = append(out, item{ID: run.ID, FileName: run.FileName, Status: run.Status})
	}
	writeJSON(w, http.StatusCreated, map[string]any{"runs": out})
}

// handleRunStart starts a run for a file that already lies in the blob store.
func (e *engine) handleRunStart(w http.ResponseWriter, r *http.Request) {
	var req struct {
		FileRef  string `json:"fileRef"`
		DocType  string `json:"docType"`
		FileName string `json:"fileName"`
	}
	if er := readJSON(r, &req); er != nil {
		writeErr(w, er)
		return
	}
	if !strings.HasPrefix(req.FileRef, "blob:") {
		writeErr(w, fail(http.StatusBadRequest, "bad_request", "fileRef braucht die Form blob:<sha256>."))
		return
	}
	_, mime, err := e.s.deps.Blobs.Get(r.Context(), req.FileRef)
	if err != nil {
		writeErr(w, fail(http.StatusNotFound, "not_found", "Die Datei zu fileRef gibt es nicht."))
		return
	}
	if req.FileName == "" {
		req.FileName = "datei"
	}
	run, err := e.start(r.Context(), req.FileRef, mime, req.FileName, req.DocType)
	if err != nil {
		writeErr(w, fail(http.StatusInternalServerError, "internal", err.Error()))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": run.ID, "fileName": run.FileName, "status": run.Status})
}

func limitOf(r *http.Request, name string, def, max int) int {
	n, err := strconv.Atoi(r.URL.Query().Get(name))
	if err != nil || n < 1 {
		return def
	}
	if n > max {
		return max
	}
	return n
}

func (e *engine) handleRunList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sqlText := `SELECT id, file_name, doc_type, workflow_id, version, status, started_at, ended_at, doc_id, confidence FROM wf_runs WHERE 1=1`
	var args []any
	if v := q.Get("docType"); v != "" {
		sqlText += ` AND doc_type = ?`
		args = append(args, v)
	}
	if v := q.Get("status"); v != "" {
		sqlText += ` AND status = ?`
		args = append(args, v)
	}
	sqlText += ` ORDER BY started_at DESC, id DESC LIMIT ?`
	args = append(args, limitOf(r, "limit", 50, 500))
	rows, err := e.s.st.db.QueryContext(r.Context(), sqlText, args...)
	if err != nil {
		writeErr(w, fail(http.StatusInternalServerError, "internal", err.Error()))
		return
	}
	defer rows.Close()
	type item struct {
		ID         string   `json:"id"`
		FileName   string   `json:"fileName"`
		DocType    string   `json:"docType"`
		WorkflowID string   `json:"workflowId"`
		Version    int      `json:"version"`
		Status     string   `json:"status"`
		StartedAt  string   `json:"startedAt"`
		EndedAt    *string  `json:"endedAt"`
		DocID      string   `json:"docId"`
		Confidence *float64 `json:"confidence"`
	}
	out := []item{}
	for rows.Next() {
		var it item
		var ended string
		var conf *float64
		if err := rows.Scan(&it.ID, &it.FileName, &it.DocType, &it.WorkflowID, &it.Version, &it.Status, &it.StartedAt, &ended, &it.DocID, &conf); err != nil {
			continue
		}
		if ended != "" {
			it.EndedAt = &ended
		}
		it.Confidence = conf
		out = append(out, it)
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": out})
}

func (e *engine) handleRunGet(w http.ResponseWriter, r *http.Request) {
	run, err := e.load(r.Context(), r.PathValue("id"))
	if err != nil {
		writeErr(w, fail(http.StatusNotFound, "not_found", "Den Lauf gibt es nicht."))
		return
	}
	type view struct {
		*Run
		Workflow *Workflow `json:"workflow"`
	}
	v := view{Run: run}
	if run.WorkflowID != "" {
		if rev, err := e.s.st.revision(r.Context(), run.WorkflowID, run.Version); err == nil {
			v.Workflow = &rev.Graph
		}
	}
	writeJSON(w, http.StatusOK, v)
}

func (e *engine) handleRunEvents(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	fl, ok := w.(http.Flusher)
	if !ok || e.s.deps.Bus == nil {
		writeErr(w, fail(http.StatusInternalServerError, "internal", "Live-Ereignisse sind hier nicht möglich."))
		return
	}
	if _, err := e.load(r.Context(), id); err != nil {
		writeErr(w, fail(http.StatusNotFound, "not_found", "Den Lauf gibt es nicht."))
		return
	}
	ch := e.s.deps.Bus.Subscribe(r.Context())
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	fmt.Fprint(w, ": verbunden\n\n")
	fl.Flush()
	for {
		select {
		case <-r.Context().Done():
			return
		case ev, ok := <-ch:
			if !ok {
				return
			}
			if ev.RunID != id {
				continue
			}
			b, err := json.Marshal(ev)
			if err != nil {
				continue
			}
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", ev.Type, b)
			fl.Flush()
		}
	}
}

func (e *engine) handleAnswer(w http.ResponseWriter, r *http.Request) {
	var req struct {
		NodeID string          `json:"nodeId"`
		Answer json.RawMessage `json:"answer"`
		Author string          `json:"author"`
	}
	if er := readJSON(r, &req); er != nil {
		writeErr(w, er)
		return
	}
	if req.Author == "" {
		req.Author = core.UserActor
	}
	id := r.PathValue("id")
	if req.NodeID == "" {
		// Ohne nodeId: der eine Knoten, der gerade fragt.
		if run, err := e.load(r.Context(), id); err == nil {
			for nid, st := range run.Nodes {
				if st.Status == NRueckfrage {
					req.NodeID = nid
				}
			}
		}
	}
	if er := e.answer(r.Context(), id, req.NodeID, req.Author, req.Answer); er != nil {
		writeErr(w, er)
		return
	}
	run, err := e.load(r.Context(), id)
	if err != nil {
		writeErr(w, fail(http.StatusInternalServerError, "internal", err.Error()))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": run.ID, "status": run.Status, "nodeId": req.NodeID})
}

func (e *engine) handleQuestions(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	sqlText := `SELECT run_id, node_id, doc_type, file_name, text, image, fields, reason, created_at, answer, answered_at FROM wf_questions WHERE 1=1`
	var args []any
	switch q.Get("status") {
	case "offen":
		sqlText += ` AND answered_at = ''`
	case "beantwortet":
		sqlText += ` AND answered_at <> ''`
	}
	if v := q.Get("docType"); v != "" {
		sqlText += ` AND doc_type = ?`
		args = append(args, v)
	}
	sqlText += ` ORDER BY created_at DESC LIMIT ?`
	args = append(args, limitOf(r, "limit", 100, 500))
	rows, err := e.s.st.db.QueryContext(r.Context(), sqlText, args...)
	if err != nil {
		writeErr(w, fail(http.StatusInternalServerError, "internal", err.Error()))
		return
	}
	defer rows.Close()
	type item struct {
		RunID      string          `json:"runId"`
		NodeID     string          `json:"nodeId"`
		DocType    string          `json:"docType"`
		FileName   string          `json:"fileName"`
		Text       string          `json:"text"`
		Image      string          `json:"image"`
		Fields     json.RawMessage `json:"fields"`
		Reason     string          `json:"reason"`
		CreatedAt  string          `json:"createdAt"`
		Answer     json.RawMessage `json:"answer"`
		AnsweredAt *string         `json:"answeredAt"`
		Status     string          `json:"status"`
	}
	out := []item{}
	for rows.Next() {
		var it item
		var fields, answer, answered string
		if err := rows.Scan(&it.RunID, &it.NodeID, &it.DocType, &it.FileName, &it.Text, &it.Image, &fields, &it.Reason, &it.CreatedAt, &answer, &answered); err != nil {
			continue
		}
		it.Fields, it.Answer = json.RawMessage("null"), json.RawMessage("null")
		if fields != "" {
			it.Fields = json.RawMessage(fields)
		}
		it.Status = "offen"
		if answered != "" {
			it.AnsweredAt = &answered
			it.Status = "beantwortet"
			if answer != "" {
				it.Answer = json.RawMessage(answer)
			}
		}
		out = append(out, it)
	}
	writeJSON(w, http.StatusOK, map[string]any{"questions": out})
}

// handleStats summarizes the last runs per node: duration, error rate,
// questions, low confidences and corrections. The workflow analyst reads it.
func (e *engine) handleStats(w http.ResponseWriter, r *http.Request) {
	docType := r.URL.Query().Get("docType")
	last := limitOf(r, "last", 50, 500)
	sqlText := `SELECT state FROM wf_runs`
	var args []any
	if docType != "" {
		sqlText += ` WHERE doc_type = ?`
		args = append(args, docType)
	}
	sqlText += ` ORDER BY started_at DESC LIMIT ?`
	args = append(args, last)
	rows, err := e.s.st.db.QueryContext(r.Context(), sqlText, args...)
	if err != nil {
		writeErr(w, fail(http.StatusInternalServerError, "internal", err.Error()))
		return
	}
	defer rows.Close()

	type nodeStat struct {
		NodeID    string  `json:"nodeId"`
		Type      string  `json:"type"`
		Runs      int     `json:"runs"`
		AvgMs     int64   `json:"avgDurationMs"`
		MaxMs     int64   `json:"maxDurationMs"`
		Failed    int     `json:"failed"`
		ErrorRate float64 `json:"errorRate"`
		Skipped   int     `json:"skipped"`
		Questions int     `json:"questions"`
		sumMs     int64
		timed     int
	}
	nodes := map[string]*nodeStat{}
	status := map[string]int{}
	byWorkflow := map[string]int{}
	lowFields := map[string]int{}
	corrected := map[string]int{}
	missing := map[string]int{}
	reasons := map[string]int{}
	total, withQuestion := 0, 0
	var confSum float64
	confN := 0
	for rows.Next() {
		var state string
		if rows.Scan(&state) != nil {
			continue
		}
		var run Run
		if json.Unmarshal([]byte(state), &run) != nil {
			continue
		}
		total++
		status[run.Status]++
		if run.WorkflowID != "" {
			byWorkflow[fmt.Sprintf("%s@%d", run.WorkflowID, run.Version)]++
		}
		if run.Confidence != nil && run.Status == RFertig {
			confSum += *run.Confidence
			confN++
		}
		asked := false
		for id, st := range run.Nodes {
			key := run.WorkflowID + "/" + id
			ns := nodes[key]
			if ns == nil {
				ns = &nodeStat{NodeID: id, Type: st.Type}
				nodes[key] = ns
			}
			switch st.Status {
			case NWartet:
				continue
			case NUebersprungen:
				ns.Skipped++
				continue
			case NFehler:
				ns.Failed++
			}
			ns.Runs++
			if st.DurationMs > 0 || st.Status == NFertig {
				ns.sumMs += st.DurationMs
				ns.timed++
				if st.DurationMs > ns.MaxMs {
					ns.MaxMs = st.DurationMs
				}
			}
			if st.Question != nil {
				ns.Questions++
				asked = true
				reasons[st.Question.Reason]++
			}
			for _, v := range st.Outputs {
				if v.Type != blocks.TFelder {
					continue
				}
				var f blocks.Fields
				if json.Unmarshal(v.Data, &f) != nil {
					continue
				}
				switch st.Type {
				case "felder_auslesen":
					for k, fv := range f.Fields {
						if fv.Confidence < 0.8 {
							lowFields[k]++
						}
					}
				case "rueckfrage":
					for _, k := range f.Corrected {
						corrected[k]++
					}
				case "schema_pruefen":
					for _, k := range f.Missing {
						missing[k]++
					}
				}
			}
		}
		if asked {
			withQuestion++
		}
	}
	list := make([]*nodeStat, 0, len(nodes))
	for _, ns := range nodes {
		if ns.timed > 0 {
			ns.AvgMs = ns.sumMs / int64(ns.timed)
		}
		if ns.Runs > 0 {
			ns.ErrorRate = float64(ns.Failed) / float64(ns.Runs)
		}
		list = append(list, ns)
	}
	pos := map[string]int{}
	for i, t := range blocks.Order {
		pos[t] = i
	}
	sort.Slice(list, func(i, j int) bool {
		if pos[list[i].Type] != pos[list[j].Type] {
			return pos[list[i].Type] < pos[list[j].Type]
		}
		return list[i].NodeID < list[j].NodeID
	})
	out := map[string]any{
		"docType": docType, "last": last, "runs": total, "status": status, "workflows": byWorkflow,
		"runsWithQuestion": withQuestion, "questionReasons": reasons, "nodes": list,
		"lowConfidenceFields": lowFields, "correctedFields": corrected, "missingFields": missing,
	}
	if total > 0 {
		out["questionRate"] = float64(withQuestion) / float64(total)
	}
	if confN > 0 {
		out["avgConfidence"] = confSum / float64(confN)
	}
	writeJSON(w, http.StatusOK, out)
}
