// Package core holds the types and interfaces shared between the workflow
// engine and the rest of the app. It is the Go side of docs/contracts/api.md
// and is changed only by the coordinator.
package core

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
	"time"
)

// ---------------------------------------------------------------------------
// Urheber und Begründung im Kontext
// ---------------------------------------------------------------------------

// UserActor is the default human user.
const UserActor = "user:peter"

// HeaderUser accepts a human with two initials from X-Skanu-Actor, for example
// "user:PM" or "user:ak". Anything else, including agent names, is refused.
func HeaderUser(raw string) (string, bool) {
	raw = strings.TrimSpace(raw)
	if len(raw) != len("user:PM") || !strings.EqualFold(raw[:5], "user:") {
		return "", false
	}
	initials := strings.ToUpper(raw[5:])
	if initials[0] < 'A' || initials[0] > 'Z' || initials[1] < 'A' || initials[1] > 'Z' {
		return "", false
	}
	return "user:" + initials, true
}

type ctxKey int

const (
	actorKey ctxKey = iota
	reasonKey
)

// WithActor marks who is acting, for example "agent:workflow-analyst" or
// "workflow:rechnung@3". The knowledge-base client forwards it as a header.
func WithActor(ctx context.Context, actor string) context.Context {
	return context.WithValue(ctx, actorKey, actor)
}

// ActorFrom returns the acting party, "system" if none was set.
func ActorFrom(ctx context.Context) string {
	if a, ok := ctx.Value(actorKey).(string); ok && a != "" {
		return a
	}
	return "system"
}

// WithReason attaches the reason for a change.
func WithReason(ctx context.Context, reason string) context.Context {
	return context.WithValue(ctx, reasonKey, reason)
}

// ReasonFrom returns the reason, empty if none was set.
func ReasonFrom(ctx context.Context) string {
	r, _ := ctx.Value(reasonKey).(string)
	return r
}

// ---------------------------------------------------------------------------
// Protokoll
// ---------------------------------------------------------------------------

// LogEntry is one line of the app's audit log. ID and At are set by the Logger.
type LogEntry struct {
	ID         string          `json:"id"`
	At         time.Time       `json:"at"`
	Actor      string          `json:"actor"`
	Action     string          `json:"action"`     // "workflow.change", "workflow.change_rejected", "run.start", "agent.tool_call" ...
	EntityType string          `json:"entityType"` // "workflow", "run", "question", "proposal", "agent_run", "export", "settings"
	EntityID   string          `json:"entityId"`
	Reason     string          `json:"reason,omitempty"`
	Before     json.RawMessage `json:"before,omitempty"`
	After      json.RawMessage `json:"after,omitempty"`
	Data       json.RawMessage `json:"data,omitempty"`
	RunID      string          `json:"runId,omitempty"`
}

// Logger appends to the audit log. Every change to workflows, runs and
// proposals and every tool call of an agent goes through it.
type Logger interface {
	Log(ctx context.Context, e LogEntry) (id string, err error)
}

// ---------------------------------------------------------------------------
// Ereignisse
// ---------------------------------------------------------------------------

// Event is the single envelope for everything sent over SSE.
type Event struct {
	Seq        int64     `json:"seq"`
	Type       string    `json:"type"`
	RunID      string    `json:"runId,omitempty"`
	AgentRunID string    `json:"agentRunId,omitempty"`
	NodeID     string    `json:"nodeId,omitempty"`
	Status     string    `json:"status,omitempty"`
	At         time.Time `json:"at"`
	Data       any       `json:"data,omitempty"`
}

// Bus distributes events inside the app and to SSE clients.
type Bus interface {
	// Publish sets Seq and At and delivers the event. It never blocks.
	Publish(e Event)
	// Subscribe delivers all events until ctx ends.
	Subscribe(ctx context.Context) <-chan Event
}

// ---------------------------------------------------------------------------
// Zwischenablage für Bilder und Dateien
// ---------------------------------------------------------------------------

// Blobs is the app's own content-addressed store for uploads and for images
// passed between workflow nodes. The reference has the form "blob:<sha256>".
// Only the "ablegen" block copies images into the knowledge base.
type Blobs interface {
	Put(ctx context.Context, data []byte, mime string) (ref string, err error)
	Get(ctx context.Context, ref string) (data []byte, mime string, err error)
}

// ---------------------------------------------------------------------------
// Einstellungen
// ---------------------------------------------------------------------------

// Setting keys. Values set in the app win over the environment.
const (
	SettingLiquidAPIKey  = "liquidApiKey"     // env LIQUID_API_KEY
	SettingLiquidBaseURL = "liquidBaseUrl"    // default https://api.liquid.ai
	SettingVisionModel   = "visionModel"      // default d1.2-ultra
	SettingOCRModel      = "ocrModel"         // default lfm3-vl-2b
	SettingLLMBaseURL    = "llmBaseUrl"       // env SKANU_LLM_BASE_URL, default https://api.x.ai/v1
	SettingLLMAPIKey     = "llmApiKey"        // env SKANU_LLM_API_KEY
	SettingLLMModel      = "llmModel"         // env SKANU_LLM_MODEL, a Grok model id taken from GET /v1/models
	SettingInvoiceRegion = "rechnungs_region" // default AT; allowed AT, DE, CH, EU, US
)

// Settings reads one setting, empty if unset.
type Settings interface {
	Get(key string) string
}

// ---------------------------------------------------------------------------
// Wissensbasis (Client für die REST-API von kb, siehe R4 Abschnitt 6)
// ---------------------------------------------------------------------------

type KBDocument struct {
	ID            string                   `json:"id"`
	Type          *string                  `json:"type"`
	Title         string                   `json:"title"`
	SourceName    string                   `json:"source_name"`
	CreatedAt     string                   `json:"created_at"`
	UpdatedAt     string                   `json:"updated_at"`
	Renditions    map[string][]KBRendition `json:"renditions,omitempty"`
	Fields        *KBFields                `json:"fields,omitempty"`
	FieldVersions []int                    `json:"field_versions,omitempty"`
}

type KBRendition struct {
	Version   int             `json:"version"`
	SHA256    string          `json:"sha256"`
	Mime      string          `json:"mime"`
	Size      int64           `json:"size"`
	Width     int             `json:"width"`
	Height    int             `json:"height"`
	URL       string          `json:"url"`
	CreatedBy string          `json:"created_by"`
	CreatedAt string          `json:"created_at"`
	Meta      json.RawMessage `json:"meta,omitempty"`
}

type KBFields struct {
	Version       int               `json:"version"`
	SchemaVersion int               `json:"schema_version"`
	CreatedBy     string            `json:"created_by"`
	CreatedAt     string            `json:"created_at"`
	Data          map[string]string `json:"data"`
	Details       json.RawMessage   `json:"details,omitempty"`
	OCRText       string            `json:"ocr_text,omitempty"`
}

// KBFieldsWrite is the body of PUT /v1/documents/{id}/fields. Fields that are
// not in the schema go into Details under "_unbekannt", not into Data.
type KBFieldsWrite struct {
	SchemaVersion int               `json:"schema_version"`
	Data          map[string]string `json:"data"`
	Details       json.RawMessage   `json:"details,omitempty"`
	OCRText       string            `json:"ocr_text"`
}

type KBSchemaField struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Datatype string `json:"datatype"` // "text" | "zahl" | "datum" | "betrag"
	Required bool   `json:"required"`
	Hint     string `json:"hint,omitempty"`
}

type KBSchema struct {
	TypeID    string          `json:"type_id"`
	Version   int             `json:"version"`
	Fields    []KBSchemaField `json:"fields"`
	Reason    string          `json:"reason"`
	CreatedBy string          `json:"created_by"`
	CreatedAt string          `json:"created_at"`
}

type KBType struct {
	ID            string `json:"id"`
	Label         string `json:"label"`
	CurrentSchema int    `json:"current_schema"`
	Count         int    `json:"count"`
	CreatedAt     string `json:"created_at"`
}

// KBSchemaChange is the body of POST /v1/types/{id}/schema.
type KBSchemaChange struct {
	Fields    []KBSchemaField   `json:"fields"`
	Migration []json.RawMessage `json:"migration"`
	Reason    string            `json:"reason"`
}

type KBSearchHit struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	Snippet string `json:"snippet"`
}

// KB is the only way the app reaches the knowledge base. The implementation
// sends actor and reason from the context as X-Skanu-Actor, X-Skanu-Actor-Kind
// and X-Skanu-Reason.
type KB interface {
	CreateDocument(ctx context.Context, typeID *string, title, sourceName string) (KBDocument, error)
	PatchDocument(ctx context.Context, id string, title *string, typeID *string) error
	PutRendition(ctx context.Context, docID, kind string, data []byte, mime string, meta any) (KBRendition, error)
	PutFields(ctx context.Context, docID string, in KBFieldsWrite) (version int, err error)
	GetDocument(ctx context.Context, id string) (KBDocument, error)
	ListDocuments(ctx context.Context, typeID string, limit, offset int) ([]KBDocument, error)
	ListTypes(ctx context.Context) ([]KBType, error)
	CreateType(ctx context.Context, id, label string, fields []KBSchemaField, reason string) error
	GetSchema(ctx context.Context, typeID string, version int) (KBSchema, error) // version 0 = aktuelle
	PutSchema(ctx context.Context, typeID string, change KBSchemaChange) (version int, err error)
	Search(ctx context.Context, q, typeID string, limit int) ([]KBSearchHit, error)
	BulkImportDocuments(ctx context.Context, items []KBBulkDocument) (KBBulkResult, error)
}

// KBBulkDocument is one already-read document for POST /v1/documents/bulk.
type KBBulkDocument struct {
	Type       string            `json:"type"`
	Title      string            `json:"title"`
	SourceName string            `json:"source_name"`
	CreatedAt  string            `json:"created_at,omitempty"`
	Data       map[string]string `json:"data"`
	Details    json.RawMessage   `json:"details,omitempty"`
	OCRText    string            `json:"ocr_text,omitempty"`
}

// KBBulkResult is the answer of a bulk import.
type KBBulkResult struct {
	Created int      `json:"created"`
	DocIDs  []string `json:"doc_ids"`
}

// ---------------------------------------------------------------------------
// Verdrahtung
// ---------------------------------------------------------------------------

// Deps is what main.go hands to workflow.Register and to the agents.
type Deps struct {
	DB       *sql.DB // app.db; each package creates its own tables
	Log      Logger
	Bus      Bus
	Blobs    Blobs
	KB       KB
	Settings Settings
	BaseURL  string // own address, for example http://127.0.0.1:8080; agent tools call the API through it

	// InternalSecret is a random value per start. Only requests carrying it in
	// the header X-Skanu-Internal may name an actor (X-Skanu-Actor) or a
	// confirmation (X-Skanu-Confirmed-By). Every other request is the user.
	InternalSecret string
}

// Header names for calls the app makes to its own API on behalf of an agent.
const (
	HeaderInternal    = "X-Skanu-Internal"
	HeaderActor       = "X-Skanu-Actor"
	HeaderConfirmedBy = "X-Skanu-Confirmed-By"
)
