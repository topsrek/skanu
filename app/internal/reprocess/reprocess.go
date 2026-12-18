// Package reprocess startet die Neu-Erfassung bereits abgelegter Belege
// und merkt sich den Zeitplan dafür.
package reprocess

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"skanu/app/internal/core"
	"skanu/app/internal/kbclient"
)

const (
	pageSize      = 200
	maxPages      = 500
	defaultLimit  = 20
	maxLimit      = 100
	scheduleBatch = 20
	settingKey    = core.SettingReprocessSchedule
)

// ScanFunc startet einen Lauf für eine Datei, die schon in der Zwischenablage liegt.
// Rückgabe ist die Lauf-ID.
// docID names the existing document; the run then updates it instead of filing a new one.
type ScanFunc func(ctx context.Context, docID, fileRef, mime, fileName, docType, abteilung, mitarbeiter string) (string, error)

// OriginalSource lädt eine Bildfassung aus der Wissensbasis.
type OriginalSource interface {
	GetRendition(ctx context.Context, docID, kind string) ([]byte, string, error)
}

// Options configures Register. Start is required for POST /api/reprocess/run.
type Options struct {
	Start  ScanFunc
	Images OriginalSource
	Now    func() time.Time
	Loc    *time.Location
}

// Schedule is the stored time plan. Cadence is aus, taeglich, woechentlich or monatlich.
type Schedule struct {
	Enabled      bool   `json:"enabled"`
	Cadence      string `json:"cadence"`
	Weekday      string `json:"weekday"`
	Hour         int    `json:"hour"`
	OnlyOutdated bool   `json:"onlyOutdated"`
	DocType      string `json:"docType"`
	LastRunAt    string `json:"lastRunAt"`
	NextRunAt    string `json:"nextRunAt"`
}

// Job is the most recent Neu-Erfassung.
type Job struct {
	StartedAt   string   `json:"startedAt"`
	Count       int      `json:"count"`
	StartedRuns []string `json:"startedRuns"`
}

// TypeStat counts documents of one type.
type TypeStat struct {
	Total    int `json:"total"`
	Outdated int `json:"outdated"`
}

// Status is the answer of GET /api/reprocess/status.
type Status struct {
	AppVersion    string              `json:"appVersion"`
	TotalDocs     int                 `json:"totalDocs"`
	WithOriginal  int                 `json:"withOriginal"`
	OutdatedCount int                 `json:"outdatedCount"`
	ByType        map[string]TypeStat `json:"byType"`
	Schedule      Schedule            `json:"schedule"`
	LastJob       Job                 `json:"lastJob"`
}

// RunResult is the answer of POST /api/reprocess/run.
type RunResult struct {
	Started        int      `json:"started"`
	RunIDs         []string `json:"runIds"`
	SkippedNoImage int      `json:"skippedNoImage"`
}

type settingWriter interface {
	Get(key string) string
	Set(key, value string) error
}

type persisted struct {
	Schedule Schedule `json:"schedule"`
	LastJob  Job      `json:"lastJob"`
}

// Service serves the Neu-Erfassung routes and the minute ticker.
type Service struct {
	deps   core.Deps
	start  ScanFunc
	images OriginalSource
	now    func() time.Time
	loc    *time.Location

	mu       sync.Mutex
	schedule Schedule
	lastJob  Job
	running  bool
}

// Register hängt die Routen ein, lädt den Zeitplan und startet die Prüfung
// im Minutentakt, bis ctx endet.
func Register(mux *http.ServeMux, deps core.Deps, opt Options, ctx context.Context) (*Service, error) {
	s := &Service{
		deps:     deps,
		start:    opt.Start,
		images:   opt.Images,
		now:      opt.Now,
		loc:      opt.Loc,
		schedule: defaultSchedule(),
	}
	if s.now == nil {
		s.now = time.Now
	}
	if s.loc == nil {
		if loc, err := time.LoadLocation("Europe/Berlin"); err == nil {
			s.loc = loc
		} else {
			s.loc = time.Local
		}
	}
	s.load()
	mux.HandleFunc("GET /api/reprocess/status", s.handleStatus)
	mux.HandleFunc("POST /api/reprocess/run", s.handleRun)
	mux.HandleFunc("PUT /api/reprocess/schedule", s.handleSchedule)
	if ctx != nil {
		go s.loop(ctx)
	}
	return s, nil
}

func (s *Service) loop(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.due(context.Background())
		}
	}
}

func defaultSchedule() Schedule {
	return Schedule{
		Enabled:      false,
		Cadence:      "woechentlich",
		Weekday:      "sonntag",
		Hour:         3,
		OnlyOutdated: true,
	}
}

func (s *Service) load() {
	raw := ""
	if s.deps.Settings != nil {
		raw = strings.TrimSpace(s.deps.Settings.Get(settingKey))
	}
	sch, job := decodePersisted(raw)
	s.schedule = sch
	s.lastJob = job
}

func decodePersisted(raw string) (Schedule, Job) {
	def := defaultSchedule()
	if raw == "" {
		return def, Job{}
	}
	var wrap persisted
	if json.Unmarshal([]byte(raw), &wrap) == nil && strings.TrimSpace(wrap.Schedule.Cadence) != "" {
		return normalizeStored(wrap.Schedule, def), wrap.LastJob
	}
	var flat Schedule
	if json.Unmarshal([]byte(raw), &flat) == nil && strings.TrimSpace(flat.Cadence) != "" {
		return normalizeStored(flat, def), Job{}
	}
	return def, Job{}
}

func normalizeStored(in, def Schedule) Schedule {
	if in.Cadence == "" {
		in.Cadence = def.Cadence
	}
	if in.Weekday == "" {
		in.Weekday = def.Weekday
	}
	if in.Hour < 0 || in.Hour > 23 {
		in.Hour = def.Hour
	}
	return in
}

func (s *Service) persistLocked() error {
	body, err := json.Marshal(persisted{Schedule: s.schedule, LastJob: s.lastJob})
	if err != nil {
		return err
	}
	w, ok := s.deps.Settings.(settingWriter)
	if !ok || s.deps.Settings == nil {
		return errors.New("Einstellungen lassen sich nicht schreiben.")
	}
	return w.Set(settingKey, string(body))
}

func (s *Service) handleStatus(w http.ResponseWriter, r *http.Request) {
	st, err := s.status(r.Context())
	if err != nil {
		writeErr(w, http.StatusBadGateway, "kb_unavailable", "Die Wissensbasis ist nicht erreichbar.")
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Service) status(ctx context.Context) (Status, error) {
	docs, schemas, err := s.inventory(ctx, "")
	if err != nil {
		return Status{}, err
	}
	s.mu.Lock()
	sch, job := s.schedule, s.lastJob
	s.mu.Unlock()
	return summarize(docs, schemas, sch, job), nil
}

// schemaIndex is what decides whether a document is outdated.
type schemaIndex struct {
	versions map[string]int
	// newestCustom is when the youngest type outside the four start types
	// was created (zero if there is none).
	newestCustom time.Time
}

var startTypes = map[string]bool{"rechnung": true, "kassenbon": true, "brief": true, "sonstiges": true}

func (s *Service) inventory(ctx context.Context, docType string) ([]core.KBDocument, schemaIndex, error) {
	idx := schemaIndex{versions: map[string]int{}}
	if s.deps.KB == nil {
		return nil, idx, errors.New("keine Wissensbasis")
	}
	docs, err := listAll(ctx, s.deps.KB, docType)
	if err != nil {
		return nil, idx, err
	}
	types, err := s.deps.KB.ListTypes(ctx)
	if err != nil {
		return nil, idx, err
	}
	for _, t := range types {
		idx.versions[t.ID] = t.CurrentSchema
		if startTypes[t.ID] {
			continue
		}
		if at, ok := parseTime(t.CreatedAt); ok && at.After(idx.newestCustom) {
			idx.newestCustom = at
		}
	}
	return docs, idx, nil
}

// outdated: older app or schema, or a „sonstiges“ document whose fields are
// older than a type the Schema-Kurator created since – it may now fit there.
func (idx schemaIndex) outdated(doc core.KBDocument, app string) bool {
	if documentOutdated(doc, app, idx.versions) {
		return true
	}
	if idx.newestCustom.IsZero() || typeOf(doc) != "sonstiges" || doc.Fields == nil {
		return false
	}
	at, ok := parseTime(doc.Fields.CreatedAt)
	return ok && at.Before(idx.newestCustom)
}

func parseTime(s string) (time.Time, bool) {
	t, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(s))
	return t, err == nil
}

func listAll(ctx context.Context, kb core.KB, docType string) ([]core.KBDocument, error) {
	var out []core.KBDocument
	seen := map[string]struct{}{}
	offset := 0
	for page := 0; page < maxPages; page++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		batch, err := kb.ListDocuments(ctx, docType, pageSize, offset)
		if err != nil {
			return nil, err
		}
		if len(batch) == 0 {
			break
		}
		fresh := 0
		for _, d := range batch {
			if _, ok := seen[d.ID]; ok {
				continue
			}
			seen[d.ID] = struct{}{}
			fresh++
			out = append(out, d)
		}
		if fresh == 0 {
			break
		}
		offset += len(batch)
		if len(batch) < pageSize {
			break
		}
	}
	return out, nil
}

func summarize(docs []core.KBDocument, schemas schemaIndex, sch Schedule, job Job) Status {
	app := core.AppVersion()
	st := Status{
		AppVersion: app,
		ByType:     map[string]TypeStat{},
		Schedule:   sch,
		LastJob:    job.public(),
	}
	for _, d := range docs {
		st.TotalDocs++
		orig := hasOriginal(d)
		if orig {
			st.WithOriginal++
		}
		old := schemas.outdated(d, app)
		if old {
			st.OutdatedCount++
		}
		key := typeOf(d)
		if key == "" {
			key = "ohne_typ"
		}
		row := st.ByType[key]
		row.Total++
		if old {
			row.Outdated++
		}
		st.ByType[key] = row
	}
	return st
}

func (j Job) public() Job {
	if j.StartedRuns == nil {
		j.StartedRuns = []string{}
	}
	return j
}

type runOpt struct {
	DocType      string
	OnlyOutdated bool
	Limit        int
	Actor        string
	Automatic    bool
}

func (s *Service) handleRun(w http.ResponseWriter, r *http.Request) {
	var body struct {
		DocType      string `json:"docType"`
		OnlyOutdated *bool  `json:"onlyOutdated"`
		Limit        *int   `json:"limit"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Die Anfrage ist kein gültiges JSON.")
		return
	}
	limit := defaultLimit
	if body.Limit != nil {
		limit = *body.Limit
		if limit < 1 || limit > maxLimit {
			writeErr(w, http.StatusBadRequest, "bad_request", "Die Höchstzahl muss zwischen 1 und 100 liegen.")
			return
		}
	}
	only := true
	if body.OnlyOutdated != nil {
		only = *body.OnlyOutdated
	}
	res, err := s.execute(r.Context(), runOpt{
		DocType:      strings.TrimSpace(body.DocType),
		OnlyOutdated: only,
		Limit:        limit,
		Actor:        actorOf(r, s.deps.InternalSecret),
	})
	if errors.Is(err, errBusy) {
		writeErr(w, http.StatusConflict, "conflict", "Eine Neu-Erfassung läuft bereits.")
		return
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, "reprocess_failed", err.Error())
		return
	}
	writeJSON(w, http.StatusAccepted, res)
}

var errBusy = errors.New("läuft bereits")

func (s *Service) execute(ctx context.Context, opt runOpt) (RunResult, error) {
	s.mu.Lock()
	if s.running {
		s.mu.Unlock()
		return RunResult{}, errBusy
	}
	s.running = true
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.running = false
		s.mu.Unlock()
	}()

	res, err := s.scan(ctx, opt)
	if err != nil {
		return RunResult{}, err
	}
	now := s.now().UTC().Format(time.RFC3339)
	s.mu.Lock()
	s.lastJob = Job{StartedAt: now, Count: res.Started, StartedRuns: append([]string{}, res.RunIDs...)}
	if opt.Automatic {
		s.schedule.LastRunAt = now
		if t, ok := nextRun(s.now().In(s.loc), s.schedule.Cadence, s.schedule.Weekday, s.schedule.Hour, s.loc); ok {
			s.schedule.NextRunAt = t.UTC().Format(time.RFC3339)
		}
	}
	_ = s.persistLocked()
	s.mu.Unlock()
	s.audit(ctx, opt, res)
	return res, nil
}

func (s *Service) scan(ctx context.Context, opt runOpt) (RunResult, error) {
	if s.start == nil {
		return RunResult{}, errors.New("Die Workflow-Engine fehlt.")
	}
	src, err := s.originals()
	if err != nil {
		return RunResult{}, err
	}
	if s.deps.Blobs == nil {
		return RunResult{}, errors.New("Die Zwischenablage fehlt.")
	}
	docs, schemas, err := s.inventory(ctx, opt.DocType)
	if err != nil {
		return RunResult{}, errors.New("Die Wissensbasis ist nicht erreichbar.")
	}
	app := core.AppVersion()
	res := RunResult{RunIDs: []string{}}
	reason := Reason()
	for _, d := range docs {
		if res.Started >= opt.Limit {
			break
		}
		if opt.DocType != "" && typeOf(d) != opt.DocType {
			continue
		}
		if opt.OnlyOutdated && !schemas.outdated(d, app) {
			continue
		}
		if !hasOriginal(d) {
			res.SkippedNoImage++
			continue
		}
		// Eine hochgeladene PDF liegt weiter im Speicher der App: Sie hat alle
		// Seiten, die Bildfassung „original“ nur die erste.
		data, mime, err := sourceFile(ctx, s.deps.Blobs, d)
		if err != nil || data == nil {
			data, mime, err = src.GetRendition(ctx, d.ID, "original")
		}
		if err != nil {
			if imageMissing(err) {
				res.SkippedNoImage++
				continue
			}
			if res.Started == 0 {
				return RunResult{}, errors.New("Ein Originalbild ließ sich nicht laden.")
			}
			break
		}
		if mime == "" {
			mime = http.DetectContentType(data)
		}
		ref, err := s.deps.Blobs.Put(ctx, data, mime)
		if err != nil {
			if res.Started == 0 {
				return RunResult{}, errors.New("Das Bild ließ sich nicht in die Zwischenablage legen.")
			}
			break
		}
		runCtx := core.WithReason(core.WithActor(ctx, opt.Actor), reason)
		// Belege im Sammeltyp „sonstiges“ bestimmt das Modell neu: Inzwischen
		// kann es dafür einen eigenen Typ geben.
		given := typeOf(d)
		if given == "sonstiges" {
			given = ""
		}
		id, err := s.start(runCtx, d.ID, ref, mime, fileNameOf(d), given, "", "")
		if err != nil {
			if res.Started == 0 {
				return RunResult{}, errors.New("Der Lauf ließ sich nicht starten.")
			}
			break
		}
		res.RunIDs = append(res.RunIDs, id)
		res.Started++
	}
	return res, nil
}

func (s *Service) originals() (OriginalSource, error) {
	if s.images != nil {
		return s.images, nil
	}
	if src, ok := s.deps.KB.(OriginalSource); ok {
		return src, nil
	}
	return nil, errors.New("Originalbilder lassen sich über die Wissensbasis nicht laden.")
}

func (s *Service) audit(ctx context.Context, opt runOpt, res RunResult) {
	if s.deps.Log == nil {
		return
	}
	actor := opt.Actor
	if actor == "" {
		actor = "system"
	}
	data, _ := json.Marshal(map[string]any{
		"started":        res.Started,
		"runIds":         res.RunIDs,
		"skippedNoImage": res.SkippedNoImage,
		"docType":        opt.DocType,
		"onlyOutdated":   opt.OnlyOutdated,
		"automatic":      opt.Automatic,
	})
	_, _ = s.deps.Log.Log(core.WithActor(ctx, actor), core.LogEntry{
		Actor:      actor,
		Action:     "reprocess.run",
		EntityType: "reprocess",
		EntityID:   "run",
		Reason:     Reason(),
		Data:       data,
	})
}

// Reason is the audit sentence for a Neu-Erfassung.
func Reason() string {
	return fmt.Sprintf("Neu-Erfassung (App v%s / aktuelles Schema)", core.AppVersion())
}

func (s *Service) handleSchedule(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Enabled      bool   `json:"enabled"`
		Cadence      string `json:"cadence"`
		Weekday      string `json:"weekday"`
		Hour         *int   `json:"hour"`
		OnlyOutdated *bool  `json:"onlyOutdated"`
		DocType      string `json:"docType"`
	}
	if err := decodeBody(r, &body); err != nil {
		writeErr(w, http.StatusBadRequest, "bad_request", "Die Anfrage ist kein gültiges JSON.")
		return
	}
	cadence := canonicalCadence(body.Cadence)
	if cadence == "" {
		writeErr(w, http.StatusBadRequest, "bad_request", "Der Rhythmus muss aus, täglich, wöchentlich oder monatlich sein.")
		return
	}
	if body.Enabled && cadence == "aus" {
		writeErr(w, http.StatusBadRequest, "bad_request", "Ein aktiver Zeitplan braucht einen Rhythmus.")
		return
	}
	hour := 3
	if body.Hour != nil {
		hour = *body.Hour
	}
	if hour < 0 || hour > 23 {
		writeErr(w, http.StatusBadRequest, "bad_request", "Die Stunde muss zwischen 0 und 23 liegen.")
		return
	}
	weekday := canonicalWeekday(body.Weekday)
	if body.Enabled && cadence == "woechentlich" {
		if weekday == "" {
			writeErr(w, http.StatusBadRequest, "bad_request", "Der Wochentag muss Montag bis Sonntag sein.")
			return
		}
	}
	if weekday == "" {
		weekday = "sonntag"
	}
	only := true
	if body.OnlyOutdated != nil {
		only = *body.OnlyOutdated
	}
	s.mu.Lock()
	prev := s.schedule
	next := Schedule{
		Enabled:      body.Enabled && cadence != "aus",
		Cadence:      cadence,
		Weekday:      weekday,
		Hour:         hour,
		OnlyOutdated: only,
		DocType:      strings.TrimSpace(body.DocType),
		LastRunAt:    prev.LastRunAt,
	}
	if next.Enabled {
		if t, ok := nextRun(s.now().In(s.loc), next.Cadence, next.Weekday, next.Hour, s.loc); ok {
			next.NextRunAt = t.UTC().Format(time.RFC3339)
		}
	}
	s.schedule = next
	err := s.persistLocked()
	if err != nil {
		s.schedule = prev
	}
	sch := s.schedule
	job := s.lastJob
	s.mu.Unlock()
	if err != nil {
		writeErr(w, http.StatusInternalServerError, "internal", "Der Zeitplan ließ sich nicht speichern.")
		return
	}
	s.auditSchedule(r, prev, sch)
	docs, schemas, invErr := s.inventory(r.Context(), "")
	if invErr != nil {
		writeJSON(w, http.StatusOK, Status{
			AppVersion: core.AppVersion(),
			ByType:     map[string]TypeStat{},
			Schedule:   sch,
			LastJob:    job.public(),
		})
		return
	}
	writeJSON(w, http.StatusOK, summarize(docs, schemas, sch, job))
}

func (s *Service) auditSchedule(r *http.Request, before, after Schedule) {
	if s.deps.Log == nil {
		return
	}
	actor := actorOf(r, s.deps.InternalSecret)
	b, _ := json.Marshal(before)
	a, _ := json.Marshal(after)
	_, _ = s.deps.Log.Log(core.WithActor(r.Context(), actor), core.LogEntry{
		Actor:      actor,
		Action:     "reprocess.schedule_update",
		EntityType: "reprocess",
		EntityID:   "schedule",
		Reason:     "Zeitplan für die Neu-Erfassung gespeichert",
		Before:     b,
		After:      a,
	})
}

// due starts the planned job when nextRunAt has been reached.
func (s *Service) due(ctx context.Context) {
	s.mu.Lock()
	sch := s.schedule
	running := s.running
	s.mu.Unlock()
	if running || !sch.Enabled || sch.Cadence == "" || sch.Cadence == "aus" || sch.NextRunAt == "" {
		return
	}
	next, err := time.Parse(time.RFC3339, sch.NextRunAt)
	if err != nil || s.now().Before(next) {
		return
	}
	_, _ = s.execute(ctx, runOpt{
		DocType:      sch.DocType,
		OnlyOutdated: sch.OnlyOutdated,
		Limit:        scheduleBatch,
		Actor:        "system",
		Automatic:    true,
	})
}

func canonicalCadence(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "", "aus", "off":
		return "aus"
	case "taeglich", "täglich", "daily":
		return "taeglich"
	case "woechentlich", "wöchentlich", "weekly":
		return "woechentlich"
	case "monatlich", "monthly":
		return "monatlich"
	default:
		return ""
	}
}

func canonicalWeekday(raw string) string {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "montag", "monday", "mo":
		return "montag"
	case "dienstag", "tuesday", "di":
		return "dienstag"
	case "mittwoch", "wednesday", "mi":
		return "mittwoch"
	case "donnerstag", "thursday", "do":
		return "donnerstag"
	case "freitag", "friday", "fr":
		return "freitag"
	case "samstag", "saturday", "sa":
		return "samstag"
	case "sonntag", "sunday", "so":
		return "sonntag"
	default:
		return ""
	}
}

func weekdayOf(name string) (time.Weekday, bool) {
	switch canonicalWeekday(name) {
	case "sonntag":
		return time.Sunday, true
	case "montag":
		return time.Monday, true
	case "dienstag":
		return time.Tuesday, true
	case "mittwoch":
		return time.Wednesday, true
	case "donnerstag":
		return time.Thursday, true
	case "freitag":
		return time.Friday, true
	case "samstag":
		return time.Saturday, true
	default:
		return 0, false
	}
}

// nextRun returns the next slot strictly after now, in loc, for the cadence.
// Hour is the local hour (0–23), minute stays 0.
func nextRun(now time.Time, cadence, weekday string, hour int, loc *time.Location) (time.Time, bool) {
	if loc == nil {
		loc = time.Local
	}
	now = now.In(loc)
	if hour < 0 || hour > 23 {
		return time.Time{}, false
	}
	switch canonicalCadence(cadence) {
	case "taeglich":
		slot := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, loc)
		if !now.Before(slot) {
			slot = slot.AddDate(0, 0, 1)
		}
		return slot, true
	case "woechentlich":
		wd, ok := weekdayOf(weekday)
		if !ok {
			return time.Time{}, false
		}
		slot := time.Date(now.Year(), now.Month(), now.Day(), hour, 0, 0, 0, loc)
		delta := (int(wd) - int(now.Weekday()) + 7) % 7
		slot = slot.AddDate(0, 0, delta)
		if !now.Before(slot) {
			slot = slot.AddDate(0, 0, 7)
		}
		return slot, true
	case "monatlich":
		slot := time.Date(now.Year(), now.Month(), 1, hour, 0, 0, 0, loc)
		if !now.Before(slot) {
			slot = slot.AddDate(0, 1, 0)
		}
		return slot, true
	default:
		return time.Time{}, false
	}
}

func documentOutdated(doc core.KBDocument, app string, schemas map[string]int) bool {
	if versionOlder(appVersionOf(doc), app) {
		return true
	}
	cur, ok := schemas[typeOf(doc)]
	if !ok || cur <= 0 {
		return false
	}
	have := 0
	if doc.Fields != nil {
		have = doc.Fields.SchemaVersion
	}
	return have < cur
}

func versionOlder(have, current string) bool {
	have, current = strings.TrimSpace(have), strings.TrimSpace(current)
	if current == "" {
		return false
	}
	if have == "" {
		return true
	}
	have = strings.TrimPrefix(strings.TrimPrefix(have, "v"), "V")
	current = strings.TrimPrefix(strings.TrimPrefix(current, "v"), "V")
	if have == current {
		return false
	}
	hp, hok := splitVersion(have)
	cp, cok := splitVersion(current)
	if !hok || !cok {
		return true
	}
	n := len(hp)
	if len(cp) > n {
		n = len(cp)
	}
	for i := 0; i < n; i++ {
		hv, cv := 0, 0
		if i < len(hp) {
			hv = hp[i]
		}
		if i < len(cp) {
			cv = cp[i]
		}
		if hv < cv {
			return true
		}
		if hv > cv {
			return false
		}
	}
	return false
}

func splitVersion(v string) ([]int, bool) {
	parts := strings.Split(v, ".")
	if len(parts) == 0 {
		return nil, false
	}
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		if p == "" {
			return nil, false
		}
		n, err := strconv.Atoi(p)
		if err != nil || n < 0 {
			return nil, false
		}
		out = append(out, n)
	}
	return out, true
}

func appVersionOf(doc core.KBDocument) string {
	if doc.Fields == nil || len(doc.Fields.Details) == 0 {
		return ""
	}
	var m map[string]any
	if json.Unmarshal(doc.Fields.Details, &m) != nil {
		return ""
	}
	s, _ := m["_app_version"].(string)
	return strings.TrimSpace(s)
}

// sourceFile returns the uploaded PDF named by details._dateihash, if the app
// still holds it. Images come from the knowledge base instead.
func sourceFile(ctx context.Context, blobs core.Blobs, doc core.KBDocument) ([]byte, string, error) {
	if blobs == nil || doc.Fields == nil || len(doc.Fields.Details) == 0 {
		return nil, "", nil
	}
	var m map[string]any
	if json.Unmarshal(doc.Fields.Details, &m) != nil {
		return nil, "", nil
	}
	hash, _ := m["_dateihash"].(string)
	hash = strings.TrimPrefix(strings.TrimSpace(hash), "blob:")
	if hash == "" {
		return nil, "", nil
	}
	data, mime, err := blobs.Get(ctx, "blob:"+hash)
	if err != nil || !strings.HasPrefix(mime, "application/pdf") {
		return nil, "", nil
	}
	return data, "application/pdf", nil
}

func typeOf(doc core.KBDocument) string {
	if doc.Type == nil {
		return ""
	}
	return strings.TrimSpace(*doc.Type)
}

func hasOriginal(doc core.KBDocument) bool {
	return len(doc.Renditions["original"]) > 0
}

func fileNameOf(doc core.KBDocument) string {
	if name := strings.TrimSpace(doc.SourceName); name != "" {
		return name
	}
	if name := strings.TrimSpace(doc.Title); name != "" {
		return name
	}
	return doc.ID + ".jpg"
}

func imageMissing(err error) bool {
	var ke *kbclient.Error
	return errors.As(err, &ke) && (ke.Status == http.StatusNotFound || ke.Status == http.StatusGone)
}

func actorOf(r *http.Request, secret string) string {
	if r == nil {
		return "system"
	}
	if secret != "" && subtle.ConstantTimeCompare([]byte(r.Header.Get(core.HeaderInternal)), []byte(secret)) == 1 {
		if a := strings.TrimSpace(r.Header.Get(core.HeaderActor)); a != "" {
			return a
		}
	}
	if u, ok := core.HeaderUser(r.Header.Get(core.HeaderActor)); ok {
		return u
	}
	return core.UserActor
}

func decodeBody(r *http.Request, dest any) error {
	if r.Body == nil {
		return errors.New("leer")
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 1<<20))
	if err := dec.Decode(dest); err != nil {
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]any{"error": map[string]string{"code": code, "message": message}})
}
