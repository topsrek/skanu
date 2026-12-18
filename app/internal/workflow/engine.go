package workflow

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"net/http"
	"runtime/debug"
	"sort"
	"strings"
	"sync"
	"time"

	"skanu/app/internal/blocks"
	"skanu/app/internal/core"
	"skanu/app/internal/imaging"
)

type NodeStatus string

const (
	NWartet        NodeStatus = "wartet"
	NLaeuft        NodeStatus = "laeuft"
	NFertig        NodeStatus = "fertig"
	NUebersprungen NodeStatus = "uebersprungen"
	NRueckfrage    NodeStatus = "rueckfrage"
	NFehler        NodeStatus = "fehler"
)

// passiveTriggerNote is the log line for camera and folder inputs during an upload run.
const passiveTriggerNote = "Passiver Trigger-Eingang"

const (
	RLaeuft      = "laeuft"
	RWartet      = "wartet_auf_antwort"
	RFertig      = "fertig"
	RFehler      = "fehler"
	RAbgebrochen = "abgebrochen"
)

// defaultRunLimit bounds one run so a stuck decode or model call cannot leave it on "laeuft".
const defaultRunLimit = 3 * time.Minute

const runTimeoutMsg = "Der Lauf hat das Zeitlimit überschritten."

// preNode is the node id of the type pre-stage (contract section 8).
const preNode = "vorstufe"

type NodeState struct {
	Status     NodeStatus              `json:"status"`
	Type       string                  `json:"type"`
	Outputs    map[string]blocks.Value `json:"outputs,omitempty"`
	Question   *blocks.Question        `json:"question,omitempty"`
	Answer     json.RawMessage         `json:"answer,omitempty"`
	Error      string                  `json:"error,omitempty"`
	Note       string                  `json:"note,omitempty"`
	Warnings   []blocks.Warning        `json:"warnings,omitempty"`
	Started    *time.Time              `json:"started,omitempty"`
	Ended      *time.Time              `json:"ended,omitempty"`
	DurationMs int64                   `json:"durationMs,omitempty"`
}

// Run is the stored state of one document going through one pinned workflow
// version. Nothing waits in memory: a paused run is just this record.
type Run struct {
	ID             string                `json:"id"`
	WorkflowID     string                `json:"workflowId"`
	Version        int                   `json:"version"`
	Status         string                `json:"status"`
	Nodes          map[string]*NodeState `json:"nodes"`
	DocType        string                `json:"docType"`
	FileName       string                `json:"fileName"`
	FileRef        string                `json:"fileRef"`
	FileMime       string                `json:"fileMime,omitempty"`
	PreviewRef     string                `json:"previewRef,omitempty"`
	DocID          string                `json:"docId"`
	Confidence     *float64              `json:"confidence"`
	StartedAt      time.Time             `json:"startedAt"`
	EndedAt        *time.Time            `json:"endedAt"`
	Error          string                `json:"error,omitempty"`
	TypeGiven      bool                  `json:"typeGiven"` // the uploader named the type
	Warnings       []blocks.Warning      `json:"warnings,omitempty"`
	Abteilung      string                `json:"abteilung,omitempty"`
	Mitarbeiter    string                `json:"mitarbeiter,omitempty"`
	Quelle         string                `json:"quelle,omitempty"`
	OriginalPfad   string                `json:"originalPfad,omitempty"`
	GeraetOS       string                `json:"geraetOs,omitempty"`
	DateiGeaendert string                `json:"dateiGeaendert,omitempty"`
}

func (r *Run) meta() blocks.RunMeta {
	return blocks.RunMeta{RunID: r.ID, WorkflowID: r.WorkflowID, Version: r.Version, DocType: r.DocType,
		FileName: r.FileName, FileRef: r.FileRef, FileMime: r.FileMime, DocID: r.DocID, Warnings: r.Warnings,
		Abteilung: r.Abteilung, Mitarbeiter: r.Mitarbeiter,
		Quelle: r.Quelle, OriginalPfad: r.OriginalPfad, GeraetOS: r.GeraetOS, DateiGeaendert: r.DateiGeaendert}
}

func (e *engine) metaFor(r *Run) blocks.RunMeta {
	m := r.meta()
	m.SaveDocID = func(ctx context.Context, docID string) error {
		r.DocID = docID
		return e.save(ctx, r)
	}
	return m
}

type engine struct {
	s        *Service
	mu       sync.Mutex
	locks    map[string]*sync.Mutex
	wg       sync.WaitGroup
	runLimit time.Duration // tests set a short limit; zero means defaultRunLimit
}

func newEngine(s *Service) *engine { return &engine{s: s, locks: map[string]*sync.Mutex{}} }

func (e *engine) lock(id string) *sync.Mutex {
	e.mu.Lock()
	defer e.mu.Unlock()
	m, ok := e.locks[id]
	if !ok {
		m = &sync.Mutex{}
		e.locks[id] = m
	}
	return m
}

func newID(prefix string) string {
	var b [6]byte
	_, _ = rand.Read(b[:])
	return prefix + hex.EncodeToString(b[:])
}

// ---------------------------------------------------------------------------
// Ablage der Läufe
// ---------------------------------------------------------------------------

func (e *engine) save(ctx context.Context, r *Run) error {
	if ctx == nil {
		ctx = context.Background()
	}
	// A cancelled run context must still be able to store its final status.
	ctx = context.WithoutCancel(ctx)
	state, err := json.Marshal(r)
	if err != nil {
		return err
	}
	ended := ""
	if r.EndedAt != nil {
		ended = ts(*r.EndedAt)
	}
	var conf any
	if r.Confidence != nil {
		conf = *r.Confidence
	}
	st := e.s.st
	st.mu.Lock()
	defer st.mu.Unlock()
	_, err = st.db.ExecContext(ctx, `
INSERT INTO wf_runs (id, workflow_id, version, doc_type, file_name, status, started_at, ended_at, doc_id, confidence, state)
VALUES (?,?,?,?,?,?,?,?,?,?,?)
ON CONFLICT(id) DO UPDATE SET workflow_id=excluded.workflow_id, version=excluded.version, doc_type=excluded.doc_type,
  status=excluded.status, ended_at=excluded.ended_at, doc_id=excluded.doc_id, confidence=excluded.confidence, state=excluded.state`,
		r.ID, r.WorkflowID, r.Version, r.DocType, r.FileName, r.Status, ts(r.StartedAt), ended, r.DocID, conf, string(state))
	return err
}

func (e *engine) load(ctx context.Context, id string) (*Run, error) {
	var state string
	err := e.s.st.db.QueryRowContext(ctx, `SELECT state FROM wf_runs WHERE id = ?`, id).Scan(&state)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, errNotFound
	}
	if err != nil {
		return nil, err
	}
	var r Run
	if err := json.Unmarshal([]byte(state), &r); err != nil {
		return nil, err
	}
	if r.Nodes == nil {
		r.Nodes = map[string]*NodeState{}
	}
	return &r, nil
}

// ---------------------------------------------------------------------------
// Start
// ---------------------------------------------------------------------------

// StartScan stores a run for a file already in the blob store and works on it
// in the background, the same way POST /api/scans does after the upload.
func (s *Service) StartScan(ctx context.Context, fileRef, mime, fileName, docType, abteilung, mitarbeiter string) (*Run, error) {
	if s == nil || s.eng == nil {
		return nil, errors.New("Die Workflow-Engine fehlt.")
	}
	return s.eng.start(ctx, fileRef, mime, fileName, docType, abteilung, mitarbeiter, scanOrigin{})
}

// StartRescan works on the original of an existing document again. ablegen
// then updates that document (fields, images, type) instead of filing a copy.
func (s *Service) StartRescan(ctx context.Context, docID, fileRef, mime, fileName, docType, abteilung, mitarbeiter string) (*Run, error) {
	if s == nil || s.eng == nil {
		return nil, errors.New("Die Workflow-Engine fehlt.")
	}
	return s.eng.start(ctx, fileRef, mime, fileName, docType, abteilung, mitarbeiter, scanOrigin{DocID: docID})
}

// scanOrigin carries optional upload metadata from the browser or a folder drop.
type scanOrigin struct {
	Quelle, OriginalPfad, GeraetOS, DateiGeaendert string
	DocID                                          string
}

// start creates the run record and works on it in the background.
func (e *engine) start(ctx context.Context, fileRef, mime, fileName, docType, abteilung, mitarbeiter string, origin scanOrigin) (*Run, error) {
	r := &Run{ID: newID("run_"), Status: RLaeuft, Nodes: map[string]*NodeState{}, DocType: docType, TypeGiven: docType != "",
		FileName: fileName, FileRef: fileRef, FileMime: mime, StartedAt: time.Now().UTC(),
		Abteilung: strings.TrimSpace(abteilung), Mitarbeiter: strings.TrimSpace(mitarbeiter),
		Quelle: strings.TrimSpace(origin.Quelle), OriginalPfad: strings.TrimSpace(origin.OriginalPfad),
		GeraetOS: strings.TrimSpace(origin.GeraetOS), DateiGeaendert: strings.TrimSpace(origin.DateiGeaendert),
		DocID: strings.TrimSpace(origin.DocID)}
	if err := e.save(ctx, r); err != nil {
		return nil, err
	}
	e.background(r.ID, func(ctx context.Context) { e.begin(ctx, r.ID) })
	return r, nil
}

func (e *engine) limit() time.Duration {
	if e.runLimit > 0 {
		return e.runLimit
	}
	return defaultRunLimit
}

func (e *engine) background(runID string, fn func(ctx context.Context)) {
	e.wg.Add(1)
	go func() {
		defer e.wg.Done()
		l := e.lock(runID)
		l.Lock()
		defer l.Unlock()
		ctx, cancel := context.WithTimeout(context.Background(), e.limit())
		defer cancel()
		defer func() {
			if p := recover(); p != nil {
				e.crash(runID, fmt.Sprintf("interner Fehler: %v", p), string(debug.Stack()))
			}
		}()
		defer e.abandon(runID, ctx)
		fn(ctx)
	}()
}

// abandon closes a run that is still "laeuft" after the worker returned:
// a missed save or a deadline must not leave it running forever.
func (e *engine) abandon(runID string, ctx context.Context) {
	bg := context.Background()
	r, err := e.load(bg, runID)
	if err != nil || r.Status != RLaeuft {
		return
	}
	msg := "Der Lauf wurde unterbrochen, bevor er einen Endzustand erreicht hat."
	if ctx.Err() != nil {
		msg = runTimeoutMsg
	}
	e.finish(bg, r, RFehler, msg)
}

// decodeWithin stops waiting when the run context ends. A render that ignores
// cancellation may continue in the background; the run itself does not.
func decodeWithin(ctx context.Context, data []byte, mime string) (image.Image, error) {
	type result struct {
		img image.Image
		err error
	}
	ch := make(chan result, 1)
	go func() {
		img, err := imaging.Decode(data, mime)
		ch <- result{img, err}
	}()
	select {
	case <-ctx.Done():
		return nil, errors.New("das Lesen der Datei hat das Zeitlimit überschritten")
	case r := <-ch:
		return r.img, r.err
	}
}

func (e *engine) crash(runID, msg, stack string) {
	ctx := context.Background()
	r, err := e.load(ctx, runID)
	if err != nil {
		return
	}
	for id, n := range r.Nodes {
		if n.Status == NLaeuft {
			n.Status, n.Error = NFehler, msg
			e.s.publish(core.Event{Type: "node.failed", RunID: r.ID, NodeID: id, Status: string(NFehler), Data: map[string]any{"error": msg}})
		}
	}
	e.finish(ctx, r, RFehler, msg)
	_ = stack
}

// normalizeUpload decodes the uploaded file once in the pre-stage so corrupt
// files fail immediately and the type question shows a browser-ready JPEG.
func (e *engine) normalizeUpload(ctx context.Context, r *Run) error {
	if r.PreviewRef != "" {
		return nil
	}
	if e.s.deps.Blobs == nil {
		return errors.New("Die Zwischenablage fehlt.")
	}
	data, mime, err := e.s.deps.Blobs.Get(ctx, r.FileRef)
	if err != nil {
		return fmt.Errorf("Die hochgeladene Datei ließ sich nicht laden: %w", err)
	}
	img, err := decodeWithin(ctx, data, mime)
	if err != nil {
		return fmt.Errorf("Die Datei %s ließ sich nicht als Bild lesen (%v). Bitte als JPEG, PNG oder PDF hochladen.", r.FileName, err)
	}
	jpg, err := imaging.EncodeJPEG(imaging.Resize(img, 2000), 88)
	if err != nil {
		return err
	}
	ref, err := e.s.deps.Blobs.Put(ctx, jpg, "image/jpeg")
	if err != nil {
		return err
	}
	r.PreviewRef = ref
	return e.save(ctx, r)
}

// resolveDocType verifies a document type against the knowledge base (or local
// workflows if KB is nil) and falls back to "sonstiges" for unknown types.
func (e *engine) resolveDocType(ctx context.Context, docType string) (string, string) {
	dt := strings.TrimSpace(docType)
	if dt == "" {
		return blocks.FallbackType, ""
	}
	if e.s.deps.KB != nil {
		if _, err := e.s.deps.KB.GetSchema(ctx, dt, 0); err == nil {
			return dt, ""
		}
		if dt != blocks.FallbackType {
			return blocks.FallbackType, fmt.Sprintf(" Dokumententyp %q ist unbekannt, es wird auf „%s“ zurückgefallen.", dt, blocks.FallbackType)
		}
		return dt, ""
	}
	if _, err := e.s.st.workflowForDocType(ctx, dt); err == nil {
		return dt, ""
	}
	if dt != blocks.FallbackType {
		return blocks.FallbackType, fmt.Sprintf(" Dokumententyp %q ist unbekannt, es wird auf „%s“ zurückgefallen.", dt, blocks.FallbackType)
	}
	return dt, ""
}

// begin pins the workflow version for the run (after the type pre-stage) and
// advances it. Caller holds the run lock.
func (e *engine) begin(ctx context.Context, runID string) {
	r, err := e.load(ctx, runID)
	if err != nil {
		return
	}
	if r.WorkflowID == "" {
		if err := e.normalizeUpload(ctx, r); err != nil {
			msg := err.Error()
			if ctx.Err() != nil {
				msg = runTimeoutMsg
			}
			e.finish(ctx, r, RFehler, msg)
			return
		}
		var typ *blocks.TypeData
		var note string
		var rev Revision
		if std, ok := e.standardRevision(ctx); ok {
			// typ_weiche sits inside the central workflow, so there is no pre-stage.
			note = "Zentraler Workflow „Dokumenten-Pipeline“."
			if strings.TrimSpace(r.DocType) != "" {
				note = "Dokumententyp beim Hochladen angegeben."
				resolved, extra := e.resolveDocType(ctx, r.DocType)
				r.DocType = resolved
				note += extra
			}
			rev = std
		} else {
			note = "Dokumententyp beim Hochladen angegeben."
			if r.DocType == "" {
				typ, note = e.preStage(ctx, r)
				if ctx.Err() != nil {
					e.finish(ctx, r, RFehler, runTimeoutMsg)
					return
				}
				if typ == nil {
					e.askType(ctx, r, note)
					return
				}
				r.DocType = typ.DocType
				now := time.Now().UTC()
				r.Nodes[preNode] = &NodeState{Status: NFertig, Type: "typ_bestimmen", Note: note, Ended: &now,
					Outputs: map[string]blocks.Value{"typ": {Type: blocks.TTyp, Data: blocks.JSON(typ)}}}
			}
			resolved, fallbackNote := e.resolveDocType(ctx, r.DocType)
			r.DocType = resolved
			note += fallbackNote
			wfID, err := e.s.st.workflowForDocType(ctx, r.DocType)
			if err != nil {
				if r.DocType != "" {
					note += fmt.Sprintf(" Für den Typ %q gibt es keinen Workflow, es läuft „sonstiges“.", r.DocType)
				}
				wfID = blocks.FallbackType
			}
			rev, err = e.s.st.revision(ctx, wfID, 0)
			if err != nil {
				e.finish(ctx, r, RFehler, "Kein Workflow gefunden: "+err.Error())
				return
			}
		}
		r.WorkflowID, r.Version = rev.WorkflowID, rev.Version
		for _, n := range rev.Graph.Nodes {
			r.Nodes[n.ID] = &NodeState{Status: NWartet, Type: n.Type}
		}
		if err := e.save(ctx, r); err != nil {
			return
		}
		data := map[string]any{"fileName": r.FileName, "docType": r.DocType, "workflowId": r.WorkflowID, "version": r.Version, "note": note}
		if typ != nil {
			data["typ"] = typ
		}
		e.s.log(ctx, core.LogEntry{Actor: actorOf(r), Action: "run.start", EntityType: "run", EntityID: r.ID, RunID: r.ID,
			Reason: note, Data: blocks.JSON(map[string]any{"fileName": r.FileName, "fileRef": r.FileRef, "docType": r.DocType, "workflowId": r.WorkflowID, "version": r.Version, "typ": typ})})
		e.s.publish(core.Event{Type: "run.started", RunID: r.ID, Status: RLaeuft, Data: data})
	}
	e.advance(ctx, r)
}

// standardRevision returns the central workflow when it exists.
func (e *engine) standardRevision(ctx context.Context) (Revision, bool) {
	if rev, err := e.s.st.revision(ctx, "standard", 0); err == nil {
		return rev, true
	}
	id, err := e.s.st.workflowForDocType(ctx, "*")
	if err != nil || id == "" {
		return Revision{}, false
	}
	rev, err := e.s.st.revision(ctx, id, 0)
	if err != nil {
		return Revision{}, false
	}
	return rev, true
}

// askType pauses the run before any workflow is pinned: the user names the type.
func (e *engine) askType(ctx context.Context, r *Run, note string) {
	now := time.Now().UTC()
	imgRef := r.PreviewRef
	if imgRef == "" {
		imgRef = r.FileRef
	}
	form := map[string]any{"docType": "", "types": (&blocks.Env{Deps: e.s.deps}).TypeOptions(ctx), "fields": []any{}, "note": note}
	q := &blocks.Question{Text: "Welcher Dokumententyp ist das?", Image: imgRef, Fields: blocks.JSON(form), Reason: "typ_unbekannt"}
	r.Nodes[preNode] = &NodeState{Status: NRueckfrage, Type: "typ_bestimmen", Question: q, Note: note, Started: &now}
	r.Status = RWartet
	_ = e.saveQuestion(ctx, r, preNode, q)
	_ = e.save(ctx, r)
	e.s.log(ctx, core.LogEntry{Actor: "system", Action: "question.ask", EntityType: "question", EntityID: r.ID + "/" + preNode, RunID: r.ID,
		Reason: q.Reason, Data: blocks.JSON(map[string]any{"nodeId": preNode, "question": q, "note": note})})
	e.s.publish(core.Event{Type: "run.started", RunID: r.ID, Status: RWartet, Data: map[string]any{"fileName": r.FileName, "docType": "", "workflowId": "", "version": 0, "note": note}})
	e.s.publish(core.Event{Type: "node.waiting", RunID: r.ID, NodeID: preNode, Status: string(NRueckfrage), Data: map[string]any{"question": q, "type": "typ_bestimmen"}})
}

func actorOf(r *Run) string {
	if r.WorkflowID == "" {
		return "system"
	}
	return fmt.Sprintf("workflow:%s@%d", r.WorkflowID, r.Version)
}

// preStage runs the block typ_bestimmen on the normalized preview image.
// Without a model it returns nil and the pre-stage asks the user.
func (e *engine) preStage(ctx context.Context, r *Run) (*blocks.TypeData, string) {
	b, ok := e.s.reg["typ_bestimmen"]
	if !ok {
		return nil, "Baustein typ_bestimmen fehlt."
	}
	imgRef := r.PreviewRef
	if imgRef == "" {
		imgRef = r.FileRef
	}
	out, err := b.Run(core.WithActor(ctx, "system"), blocks.RunInput{Meta: e.metaFor(r), NodeID: preNode,
		Params: defaults(b.Spec(), nil), Inputs: map[string]blocks.Value{"bild": {Type: blocks.TBild, Ref: imgRef}}})
	if err != nil {
		return nil, "Typ nicht bestimmt (" + err.Error() + "), es läuft „sonstiges“."
	}
	v, ok := out.Outputs["typ"]
	if !ok {
		return nil, "Typ nicht bestimmt, es läuft „sonstiges“."
	}
	var td blocks.TypeData
	if json.Unmarshal(v.Data, &td) != nil || td.DocType == "" {
		note := out.Note
		if note == "" {
			note = "Typ nicht bestimmt, es läuft „sonstiges“."
		}
		return nil, note
	}
	return &td, fmt.Sprintf("Typ %s mit Sicherheit %.2f bestimmt.", td.DocType, td.Confidence)
}

// defaults merges the node's parameters over the block's defaults.
func defaults(spec blocks.BlockSpec, params map[string]any) map[string]any {
	out := map[string]any{}
	for _, p := range spec.Params {
		if p.Default != nil {
			out[p.Name] = p.Default
		}
	}
	for k, v := range params {
		out[k] = v
	}
	return out
}

// ---------------------------------------------------------------------------
// advance
// ---------------------------------------------------------------------------

// advance is the one function for start and continuation (R3 section 6): it
// runs one ready node after the other and stores the run after every step.
// It returns when the run waits for an answer, has failed or is finished.
func (e *engine) advance(ctx context.Context, r *Run) {
	rev, err := e.s.st.revision(ctx, r.WorkflowID, r.Version)
	if err != nil {
		e.finish(ctx, r, RFehler, "Die festgenagelte Fassung des Workflows fehlt: "+err.Error())
		return
	}
	g := rev.Graph
	e.skipPassiveUploads(ctx, r, g)
	order, _ := topoOrder(g)
	preds := map[string][]string{}
	for _, ed := range g.Edges {
		fn, _, _ := splitPort(ed.From)
		tn, _, _ := splitPort(ed.To)
		preds[tn] = append(preds[tn], fn)
	}
	r.Status = RLaeuft
	for {
		if ctx.Err() != nil {
			e.finish(ctx, r, RFehler, runTimeoutMsg)
			return
		}
		var ready *Node
		for _, id := range order {
			if nodeReady(r, g, id, preds) {
				ready = g.node(id)
				break
			}
		}
		if ready == nil {
			break
		}
		if !e.step(ctx, r, g, ready) {
			return
		}
	}
	for _, st := range r.Nodes {
		if st.Status == NRueckfrage {
			r.Status = RWartet
			_ = e.save(ctx, r)
			return
		}
	}
	e.finish(ctx, r, RFertig, "")
}

// skipPassiveUploads marks camera and folder inputs as skipped on a file
// upload. They must not run and must not block a downstream node once any
// incoming edge has delivered a value.
func (e *engine) skipPassiveUploads(ctx context.Context, r *Run, g Workflow) {
	if r.FileRef == "" {
		return
	}
	now := time.Now().UTC()
	var skipped []Node
	for i := range g.Nodes {
		n := g.Nodes[i]
		if !isPassiveTrigger(n.Type) {
			continue
		}
		st := r.Nodes[n.ID]
		if st == nil || st.Status != NWartet {
			continue
		}
		ended := now
		st.Status, st.Ended, st.Note = NUebersprungen, &ended, passiveTriggerNote
		skipped = append(skipped, n)
	}
	if len(skipped) == 0 {
		return
	}
	_ = e.save(ctx, r)
	for _, n := range skipped {
		e.s.publish(core.Event{Type: "node.skipped", RunID: r.ID, NodeID: n.ID, Status: string(NUebersprungen), Data: map[string]any{"note": passiveTriggerNote, "type": n.Type}})
	}
}

// nodeReady reports whether a waiting node may run. Finished and skipped
// predecessors never block. A still-waiting passive trigger also does not
// block once at least one incoming edge has already delivered a value.
func nodeReady(r *Run, g Workflow, id string, preds map[string][]string) bool {
	st := r.Nodes[id]
	if st == nil || st.Status != NWartet {
		return false
	}
	nt := st.Type
	if n := g.node(id); n != nil && n.Type != "" {
		nt = n.Type
	}
	if nt == "ablegen" && pruefungenOffen(r) {
		return false
	}
	delivered := len(inputsFor(r, g, id)) > 0
	for _, p := range preds[id] {
		ps := r.Nodes[p]
		if ps == nil {
			return false
		}
		if ps.Status == NFertig || ps.Status == NUebersprungen {
			continue
		}
		if isPassiveTrigger(ps.Type) && delivered {
			continue
		}
		return false
	}
	return true
}

// pruefungenOffen reports a check branch that has not finished yet. ablegen waits for those.
func pruefungenOffen(r *Run) bool {
	for _, st := range r.Nodes {
		if st == nil || !blocks.IsPruefung(st.Type) {
			continue
		}
		switch st.Status {
		case NWartet, NLaeuft, NRueckfrage:
			return true
		}
	}
	return false
}

func hasIncomingPort(g Workflow, id, port string) bool {
	for _, ed := range g.Edges {
		tn, tp, ok := splitPort(ed.To)
		if ok && tn == id && tp == port {
			return true
		}
	}
	return false
}

// skipForeignType is true when every predecessor is done but the typ port
// stayed empty, so this branch was not chosen.
func skipForeignType(g Workflow, id string, in map[string]blocks.Value) bool {
	if !hasIncomingPort(g, id, "typ") {
		return false
	}
	_, ok := in["typ"]
	return !ok
}

// inputsFor collects the values for a node's inputs: per input the first
// delivered value in edge order. Skipped passive triggers contribute nothing,
// so a later edge (the upload) can still fill the port.
func inputsFor(r *Run, g Workflow, id string) map[string]blocks.Value {
	in := map[string]blocks.Value{}
	for _, ed := range g.Edges {
		tn, tp, _ := splitPort(ed.To)
		if tn != id {
			continue
		}
		if _, ok := in[tp]; ok {
			continue
		}
		fn, fp, _ := splitPort(ed.From)
		if src := r.Nodes[fn]; src != nil && src.Status == NFertig {
			if v, ok := src.Outputs[fp]; ok {
				in[tp] = v
			}
		}
	}
	return in
}

// step runs one node. It returns false if the run must stop (question or error).
func (e *engine) step(ctx context.Context, r *Run, g Workflow, n *Node) bool {
	st := r.Nodes[n.ID]
	if r.FileRef != "" && isPassiveTrigger(n.Type) && st.Status == NWartet {
		now := time.Now().UTC()
		st.Status, st.Ended, st.Note = NUebersprungen, &now, passiveTriggerNote
		_ = e.save(ctx, r)
		e.s.publish(core.Event{Type: "node.skipped", RunID: r.ID, NodeID: n.ID, Status: string(NUebersprungen), Data: map[string]any{"note": st.Note, "type": n.Type}})
		return true
	}
	b, ok := e.s.reg[n.Type]
	if !ok {
		return e.nodeFailed(ctx, r, n.ID, st, fmt.Errorf("Baustein %q gibt es nicht", n.Type))
	}
	spec := b.Spec()
	in := inputsFor(r, g, n.ID)
	if skipForeignType(g, n.ID, in) {
		now := time.Now().UTC()
		st.Status, st.Ended = NUebersprungen, &now
		st.Note = "Anderer Dokumententyp gewählt."
		_ = e.save(ctx, r)
		e.s.publish(core.Event{Type: "node.skipped", RunID: r.ID, NodeID: n.ID, Status: string(NUebersprungen), Data: map[string]any{"note": st.Note, "type": n.Type}})
		return true
	}
	for _, p := range spec.Inputs {
		if _, ok := in[p.Name]; p.Required && !ok {
			now := time.Now().UTC()
			st.Status, st.Ended = NUebersprungen, &now
			st.Note = fmt.Sprintf("Kein Wert am Eingang %s.", p.Name)
			_ = e.save(ctx, r)
			e.s.publish(core.Event{Type: "node.skipped", RunID: r.ID, NodeID: n.ID, Status: string(NUebersprungen), Data: map[string]any{"note": st.Note, "type": n.Type}})
			return true
		}
	}
	now := time.Now().UTC()
	st.Status, st.Started = NLaeuft, &now
	_ = e.save(ctx, r)
	e.s.publish(core.Event{Type: "node.started", RunID: r.ID, NodeID: n.ID, Status: string(NLaeuft), Data: map[string]any{"type": n.Type}})

	out, err := e.call(ctx, r, b, blocks.RunInput{
		Meta:             e.metaFor(r),
		NodeID:           n.ID,
		Params:           defaults(spec, n.Params),
		Inputs:           in,
		Answer:           st.Answer,
		PreviousQuestion: st.Question,
	})
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
			err = errors.New(runTimeoutMsg)
		}
		return e.nodeFailed(ctx, r, n.ID, st, err)
	}
	return e.applyOutput(ctx, r, n.ID, st, out)
}

func (e *engine) call(ctx context.Context, r *Run, b blocks.Block, in blocks.RunInput) (out blocks.RunOutput, err error) {
	defer func() {
		if p := recover(); p != nil {
			err = fmt.Errorf("interner Fehler im Baustein: %v", p)
		}
	}()
	ctx = core.WithActor(ctx, actorOf(r))
	ctx = core.WithReason(ctx, fmt.Sprintf("Lauf %s, Knoten %s", r.ID, in.NodeID))
	return b.Run(ctx, in)
}

func (e *engine) nodeFailed(ctx context.Context, r *Run, id string, st *NodeState, err error) bool {
	now := time.Now().UTC()
	st.Status, st.Error, st.Ended = NFehler, err.Error(), &now
	if st.Started != nil {
		st.DurationMs = now.Sub(*st.Started).Milliseconds()
	}
	e.s.log(ctx, core.LogEntry{Actor: actorOf(r), Action: "run.node_failed", EntityType: "run", EntityID: r.ID, RunID: r.ID,
		Data: blocks.JSON(map[string]any{"nodeId": id, "type": st.Type, "error": st.Error, "durationMs": st.DurationMs})})
	e.s.publish(core.Event{Type: "node.failed", RunID: r.ID, NodeID: id, Status: string(NFehler), Data: map[string]any{"error": st.Error, "type": st.Type}})
	e.finish(ctx, r, RFehler, fmt.Sprintf("Knoten %s: %s", id, st.Error))
	return false
}

// applyOutput stores what a block returned. False = the run stops here.
func (e *engine) applyOutput(ctx context.Context, r *Run, id string, st *NodeState, out blocks.RunOutput) bool {
	now := time.Now().UTC()
	if out.DocType != "" {
		r.DocType = out.DocType
	}
	if out.DocID != "" {
		r.DocID = out.DocID
	}
	st.Note = out.Note
	if out.Abort {
		st.Status, st.Ended = NFertig, &now
		e.s.publish(core.Event{Type: "node.finished", RunID: r.ID, NodeID: id, Status: string(NFertig), Data: map[string]any{"type": st.Type, "note": out.Note}})
		e.finish(ctx, r, RAbgebrochen, "")
		return false
	}
	if out.Wait != nil {
		st.Status, st.Question, st.Answer = NRueckfrage, out.Wait, nil
		r.Status = RWartet
		_ = e.saveQuestion(ctx, r, id, out.Wait)
		_ = e.save(ctx, r)
		e.s.log(ctx, core.LogEntry{Actor: actorOf(r), Action: "question.ask", EntityType: "question", EntityID: r.ID + "/" + id, RunID: r.ID,
			Reason: out.Wait.Reason, Data: blocks.JSON(map[string]any{"nodeId": id, "question": out.Wait})})
		e.s.publish(core.Event{Type: "node.waiting", RunID: r.ID, NodeID: id, Status: string(NRueckfrage), Data: map[string]any{"question": out.Wait, "type": st.Type}})
		return false
	}
	st.Status, st.Outputs, st.Ended = NFertig, out.Outputs, &now
	attached := attachWarnings(r, id, st, out.Warnings)
	if st.Started != nil {
		st.DurationMs = now.Sub(*st.Started).Milliseconds()
	}
	for _, v := range out.Outputs {
		if v.Type == blocks.TFelder {
			var f blocks.Fields
			if json.Unmarshal(v.Data, &f) == nil {
				c := f.Confidence
				r.Confidence = &c
			}
		}
	}
	_ = e.save(ctx, r)
	logged := map[string]any{"nodeId": id, "type": st.Type, "durationMs": st.DurationMs, "outputs": brief(out.Outputs), "note": out.Note}
	if model := nodeModel(st.Type, out); model != "" {
		logged["model"] = model
	}
	e.s.log(ctx, core.LogEntry{Actor: actorOf(r), Action: "run.node", EntityType: "run", EntityID: r.ID, RunID: r.ID,
		Data: blocks.JSON(logged)})
	data := map[string]any{"outputs": brief(out.Outputs), "type": st.Type, "durationMs": st.DurationMs, "note": out.Note}
	if model, ok := logged["model"].(string); ok {
		data["model"] = model
	}
	if len(attached) > 0 {
		data["warnings"] = attached
	}
	e.s.publish(core.Event{Type: "node.finished", RunID: r.ID, NodeID: id, Status: string(NFertig), Data: data})
	return true
}

func attachWarnings(r *Run, id string, st *NodeState, ws []blocks.Warning) []blocks.Warning {
	if len(ws) == 0 {
		return nil
	}
	out := make([]blocks.Warning, len(ws))
	copy(out, ws)
	for i := range out {
		if out[i].NodeID == "" {
			out[i].NodeID = id
		}
		if out[i].Block == "" {
			out[i].Block = st.Type
		}
	}
	st.Warnings = append(st.Warnings, out...)
	r.Warnings = append(r.Warnings, out...)
	return out
}

// nodeModel names the model a finished block used, for the audit log.
func nodeModel(blockType string, out blocks.RunOutput) string {
	switch blockType {
	case "segmentieren":
		method := ""
		if raw := firstData(out, blocks.TUmriss); len(raw) > 0 {
			var o blocks.Outline
			if json.Unmarshal(raw, &o) == nil {
				method = o.Method
			}
		}
		if method == "klassisch" || method == "ganzes_bild" {
			return "klassisch"
		}
		return "d1.3-ultra"
	case "text_erkennen":
		if raw := firstData(out, blocks.TText); len(raw) > 0 {
			var t blocks.TextData
			if json.Unmarshal(raw, &t) == nil {
				switch t.Provider {
				case "liquid":
					return "lfm3-vl-2b"
				case "grok":
					return "grok-4.20-non-reasoning"
				case "pdf":
					return "pdf"
				}
			}
		}
		return ""
	case "typ_weiche", "typ_bestimmen":
		if raw := firstData(out, blocks.TTyp); len(raw) > 0 {
			var t blocks.TypeData
			if json.Unmarshal(raw, &t) == nil && t.Provider == "liquid" {
				return "d1.3-ultra"
			}
		}
		return ""
	case "felder_auslesen":
		return "d1.3-ultra"
	case "betrag_pruefen", "duplikat_pruefen", "seiten_pruefen", "aenderung_pruefen", "regel_weiche":
		return "deterministisch"
	default:
		return ""
	}
}

func firstData(out blocks.RunOutput, typ blocks.PortType) json.RawMessage {
	for _, v := range out.Outputs {
		if v.Type == typ && len(v.Data) > 0 {
			return v.Data
		}
	}
	return nil
}

// brief keeps references and short values and drops long data.
func brief(outs map[string]blocks.Value) map[string]any {
	m := map[string]any{}
	for k, v := range outs {
		item := map[string]any{"type": v.Type}
		if v.Ref != "" {
			item["ref"] = v.Ref
		}
		if len(v.Data) > 0 {
			if len(v.Data) <= 6000 {
				item["data"] = v.Data
			} else {
				item["data"] = json.RawMessage(fmt.Sprintf(`{"gekuerzt":true,"bytes":%d}`, len(v.Data)))
			}
		}
		m[k] = item
	}
	return m
}

func (e *engine) finish(ctx context.Context, r *Run, status, errMsg string) {
	now := time.Now().UTC()
	r.Status, r.EndedAt, r.Error = status, &now, errMsg
	_ = e.save(ctx, r)
	data := map[string]any{"fileName": r.FileName, "docType": r.DocType, "workflowId": r.WorkflowID, "version": r.Version,
		"status": status, "docId": r.DocID, "confidence": r.Confidence}
	if errMsg != "" {
		data["error"] = errMsg
	}
	if status == RFertig {
		data["gate"] = e.gatePayload(ctx, r)
	}
	e.s.log(ctx, core.LogEntry{Actor: actorOf(r), Action: "run.finish", EntityType: "run", EntityID: r.ID, RunID: r.ID, Data: blocks.JSON(data)})
	e.s.publish(core.Event{Type: "run.finished", RunID: r.ID, Status: status, Data: data})
}

// gatePayload is the compact summary the decision gate reads after a finished scan.
func (e *engine) gatePayload(ctx context.Context, r *Run) map[string]any {
	f, ocr, hadQuestion := briefFromRun(r)
	warns := make([]string, 0, len(r.Warnings))
	seen := map[string]bool{}
	for _, w := range r.Warnings {
		if w.Code == "" || seen[w.Code] {
			continue
		}
		seen[w.Code] = true
		warns = append(warns, w.Code)
	}
	sort.Strings(warns)
	missing := append([]string{}, f.Missing...)
	sort.Strings(missing)
	unknown := make([]string, 0, len(f.Unknown))
	for k := range f.Unknown {
		if k != "" {
			unknown = append(unknown, k)
		}
	}
	sort.Strings(unknown)
	n := 0
	if r.DocType != "" && e.s != nil && e.s.st != nil && e.s.st.db != nil {
		_ = e.s.st.db.QueryRowContext(ctx, `SELECT COUNT(*) FROM wf_runs WHERE doc_type = ? AND status = ?`, r.DocType, RFertig).Scan(&n)
	}
	return map[string]any{
		"runId": r.ID, "docType": r.DocType, "confidence": r.Confidence,
		"warnings": warns, "missing": missing, "unknown": unknown,
		"ocr": clipRunes(ocr, 400), "hadQuestion": hadQuestion, "ordinal": n,
	}
}

func briefFromRun(r *Run) (fields blocks.Fields, ocr string, hadQuestion bool) {
	have := false
	for _, st := range r.Nodes {
		if st == nil {
			continue
		}
		if st.Question != nil || len(st.Answer) > 0 {
			hadQuestion = true
		}
		for _, v := range st.Outputs {
			if v.Type == blocks.TText {
				var t blocks.TextData
				if json.Unmarshal(v.Data, &t) == nil && len(t.Text) > len(ocr) {
					ocr = t.Text
				}
			}
			if v.Type == blocks.TFelder {
				var f blocks.Fields
				if json.Unmarshal(v.Data, &f) != nil {
					continue
				}
				if !have || betterFields(fields, f) {
					fields = f
					have = true
				}
			}
		}
	}
	return fields, ocr, hadQuestion
}

func betterFields(cur, next blocks.Fields) bool {
	if next.SchemaVersion != cur.SchemaVersion {
		return next.SchemaVersion > cur.SchemaVersion
	}
	return len(next.Unknown)+len(next.Missing)+len(next.Fields) > len(cur.Unknown)+len(cur.Missing)+len(cur.Fields)
}

func clipRunes(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// ---------------------------------------------------------------------------
// Rückfragen
// ---------------------------------------------------------------------------

func (e *engine) saveQuestion(ctx context.Context, r *Run, nodeID string, q *blocks.Question) error {
	st := e.s.st
	st.mu.Lock()
	defer st.mu.Unlock()
	_, err := st.db.ExecContext(ctx, `
INSERT INTO wf_questions (run_id, node_id, doc_type, file_name, text, image, fields, reason, created_at)
VALUES (?,?,?,?,?,?,?,?,?)
ON CONFLICT(run_id, node_id) DO UPDATE SET text=excluded.text, image=excluded.image, fields=excluded.fields, reason=excluded.reason,
  doc_type=excluded.doc_type, created_at=excluded.created_at, answer='', answered_at=''`,
		r.ID, nodeID, r.DocType, r.FileName, q.Text, q.Image, string(q.Fields), q.Reason, ts(time.Now()))
	return err
}

// answer stores the answer in the node's state, calls the block again with it
// and continues the run in the background.
func (e *engine) answer(ctx context.Context, runID, nodeID, author string, answer json.RawMessage) *apiError {
	l := e.lock(runID)
	l.Lock()
	defer l.Unlock()
	r, err := e.load(ctx, runID)
	if err == errNotFound {
		return fail(http.StatusNotFound, "not_found", fmt.Sprintf("Den Lauf %q gibt es nicht.", runID))
	}
	if err != nil {
		return fail(http.StatusInternalServerError, "internal", err.Error())
	}
	st := r.Nodes[nodeID]
	if st == nil {
		return fail(http.StatusNotFound, "not_found", fmt.Sprintf("Der Lauf hat keinen Knoten %q.", nodeID))
	}
	if st.Status != NRueckfrage {
		return fail(http.StatusConflict, "not_waiting", fmt.Sprintf("Der Knoten %s wartet nicht auf eine Antwort (Zustand %s).", nodeID, st.Status))
	}
	if len(answer) == 0 || string(answer) == "null" {
		answer = json.RawMessage(`{}`)
	}
	var parsed blocks.Answer
	if err := json.Unmarshal(answer, &parsed); err != nil {
		return fail(http.StatusBadRequest, "bad_answer", "Die Antwort hat nicht die Form {fields, docType, action, note}: "+err.Error())
	}
	if parsed.Action != "" && parsed.Action != "weiter" && parsed.Action != "verwerfen" {
		return fail(http.StatusBadRequest, "bad_answer", "action ist „weiter“ oder „verwerfen“.")
	}
	if nodeID == preNode {
		return e.answerType(ctx, r, st, author, answer, parsed)
	}
	rev, err := e.s.st.revision(ctx, r.WorkflowID, r.Version)
	if err != nil {
		return fail(http.StatusInternalServerError, "internal", err.Error())
	}
	n := rev.Graph.node(nodeID)
	b := e.s.reg[st.Type]
	if n == nil || b == nil {
		return fail(http.StatusInternalServerError, "internal", "Knoten oder Baustein fehlt in der festgenagelten Fassung.")
	}
	st.Answer = answer
	now := time.Now()
	e.s.st.mu.Lock()
	_, _ = e.s.st.db.ExecContext(ctx, `UPDATE wf_questions SET answer = ?, answered_at = ? WHERE run_id = ? AND node_id = ?`, string(answer), ts(now), runID, nodeID)
	e.s.st.mu.Unlock()
	e.s.log(ctx, core.LogEntry{Actor: author, Action: "question.answer", EntityType: "question", EntityID: runID + "/" + nodeID, RunID: runID,
		Reason: parsed.Note, Before: blocks.JSON(st.Question), After: answer})
	e.s.publish(core.Event{Type: "question.answered", RunID: runID, NodeID: nodeID, Status: string(NLaeuft), Data: map[string]any{"nodeId": nodeID, "answer": answer}})

	// Atomar unter der Sperre des Laufs: der Knoten wartet ab jetzt nicht mehr.
	st.Status = NLaeuft
	r.Status = RLaeuft
	if err := e.save(ctx, r); err != nil {
		return fail(http.StatusInternalServerError, "internal", err.Error())
	}
	params, inputs := defaults(b.Spec(), n.Params), inputsFor(r, rev.Graph, nodeID)
	e.background(runID, func(ctx context.Context) {
		r, err := e.load(ctx, runID)
		if err != nil {
			return
		}
		st := r.Nodes[nodeID]
		out, err := e.call(ctx, r, b, blocks.RunInput{
			Meta:             e.metaFor(r),
			NodeID:           nodeID,
			Params:           params,
			Inputs:           inputs,
			Answer:           answer,
			PreviousQuestion: st.Question,
		})
		if err != nil {
			e.nodeFailed(ctx, r, nodeID, st, err)
			return
		}
		if !e.applyOutput(ctx, r, nodeID, st, out) {
			return // der Baustein fragt noch einmal oder der Lauf ist verworfen
		}
		e.advance(ctx, r)
	})
	return nil
}

// answerType settles the pre-stage question: the user names the type, then the
// workflow for it is pinned and the run starts.
func (e *engine) answerType(ctx context.Context, r *Run, st *NodeState, author string, answer json.RawMessage, a blocks.Answer) *apiError {
	if a.Action != "verwerfen" && strings.TrimSpace(a.DocType) == "" {
		return fail(http.StatusBadRequest, "bad_answer", "Für die Vorstufe fehlt answer.docType.")
	}
	now := time.Now().UTC()
	st.Answer, st.Ended = answer, &now
	e.s.st.mu.Lock()
	_, _ = e.s.st.db.ExecContext(ctx, `UPDATE wf_questions SET answer = ?, answered_at = ? WHERE run_id = ? AND node_id = ?`, string(answer), ts(now), r.ID, preNode)
	e.s.st.mu.Unlock()
	e.s.log(ctx, core.LogEntry{Actor: author, Action: "question.answer", EntityType: "question", EntityID: r.ID + "/" + preNode, RunID: r.ID,
		Reason: a.Note, Before: blocks.JSON(st.Question), After: answer})
	e.s.publish(core.Event{Type: "question.answered", RunID: r.ID, NodeID: preNode, Status: string(NFertig), Data: map[string]any{"nodeId": preNode, "answer": answer}})
	st.Status = NFertig
	if a.Action == "verwerfen" {
		st.Note = "Vom Nutzer verworfen."
		e.finish(ctx, r, RAbgebrochen, "")
		return nil
	}
	r.DocType, r.TypeGiven = strings.TrimSpace(a.DocType), true
	st.Note = "Typ vom Nutzer: " + r.DocType
	st.Outputs = map[string]blocks.Value{"typ": {Type: blocks.TTyp, Data: blocks.JSON(blocks.TypeData{DocType: r.DocType, Confidence: 1, Provider: "user"})}}
	r.Status = RLaeuft
	if err := e.save(ctx, r); err != nil {
		return fail(http.StatusInternalServerError, "internal", err.Error())
	}
	id := r.ID
	e.background(id, func(ctx context.Context) { e.begin(ctx, id) })
	return nil
}

// resume continues runs that were in flight when the app stopped. Runs that
// wait for an answer need nothing: they are just stored state.
func (e *engine) resume() {
	ctx := context.Background()
	rows, err := e.s.st.db.QueryContext(ctx, `SELECT id FROM wf_runs WHERE status = ?`, RLaeuft)
	if err != nil {
		return
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	for _, id := range ids {
		id := id
		e.background(id, func(ctx context.Context) {
			r, err := e.load(ctx, id)
			if err != nil {
				return
			}
			for _, n := range r.Nodes {
				if n.Status == NLaeuft {
					n.Status = NWartet
				}
			}
			_ = e.save(ctx, r)
			e.begin(ctx, id)
		})
	}
}

// watchCorrections subscribes to document.corrected events on the bus and
// stores them so /api/runs/stats counts post-storage corrections by the user.
func (e *engine) watchCorrections() {
	if e.s.deps.Bus == nil {
		return
	}
	ch := e.s.deps.Bus.Subscribe(context.Background())
	go func() {
		for ev := range ch {
			if ev.Type != "document.corrected" || ev.Data == nil {
				continue
			}
			raw, err := json.Marshal(ev.Data)
			if err != nil {
				continue
			}
			var payload struct {
				DocID   string `json:"docId"`
				DocType string `json:"docType"`
				Changed []struct {
					Field string `json:"field"`
				} `json:"changed"`
			}
			if json.Unmarshal(raw, &payload) != nil || len(payload.Changed) == 0 {
				continue
			}
			at := ev.At
			if at.IsZero() {
				at = time.Now().UTC()
			}
			for _, c := range payload.Changed {
				if c.Field == "" {
					continue
				}
				_ = e.s.st.recordCorrection(context.Background(), payload.DocID, payload.DocType, c.Field, at)
			}
		}
	}()
}

func guessMime(name, given string) string {
	if given != "" && given != "application/octet-stream" {
		return given
	}
	n := strings.ToLower(name)
	switch {
	case strings.HasSuffix(n, ".jpg"), strings.HasSuffix(n, ".jpeg"):
		return "image/jpeg"
	case strings.HasSuffix(n, ".png"):
		return "image/png"
	case strings.HasSuffix(n, ".webp"):
		return "image/webp"
	case strings.HasSuffix(n, ".pdf"):
		return "application/pdf"
	case strings.HasSuffix(n, ".heic"), strings.HasSuffix(n, ".heif"):
		return "image/heic"
	}
	return given
}
