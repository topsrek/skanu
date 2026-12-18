package kb

import (
	"context"
	"encoding/json"
	"net/http"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type searchIn struct {
	Query string `json:"query" jsonschema:"Suchwörter, mit UND verknüpft, Präfixsuche"`
	Type  string `json:"type,omitempty" jsonschema:"Dokumenttyp, z. B. rechnung"`
	Limit int    `json:"limit,omitempty" jsonschema:"Höchstzahl der Treffer"`
}

type idIn struct {
	ID string `json:"id" jsonschema:"Kennung des Dokuments, z. B. doc_9f2c41d07ab35e18"`
}

type listIn struct {
	Type   string `json:"type,omitempty" jsonschema:"Dokumenttyp, z. B. rechnung"`
	Limit  int    `json:"limit,omitempty" jsonschema:"Höchstzahl, Vorgabe 50"`
	Offset int    `json:"offset,omitempty" jsonschema:"Überspringt so viele Dokumente"`
}

type noIn struct{}

type schemaIn struct {
	Type    string `json:"type" jsonschema:"Dokumenttyp, z. B. rechnung"`
	Version int    `json:"version,omitempty" jsonschema:"Schemafassung, ohne Angabe die aktuelle"`
}

type auditIn struct {
	EntityID string `json:"entity_id,omitempty" jsonschema:"Kennung des Dokuments oder Typs"`
	Limit    int    `json:"limit,omitempty" jsonschema:"Höchstzahl, Vorgabe 100"`
}

// toolResult packt einen Wert als JSON-Text in das Ergebnis eines Werkzeugs.
func toolResult(v any, err error) (*mcp.CallToolResult, any, error) {
	if err != nil {
		return nil, nil, err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil, nil, err
	}
	return &mcp.CallToolResult{Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
}

// mcpServer baut den MCP-Server mit den sechs lesenden Werkzeugen.
func (s *Server) mcpServer() *mcp.Server {
	st := s.Store
	srv := mcp.NewServer(&mcp.Implementation{Name: "skanu-kb", Version: "0.1.0"}, nil)

	mcp.AddTool(srv, &mcp.Tool{Name: "search_documents", Description: "Volltextsuche über Titel, Feldwerte und erkannten Text der Dokumente."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in searchIn) (*mcp.CallToolResult, any, error) {
			hits, err := st.Search(in.Query, in.Type, in.Limit)
			return toolResult(map[string]any{"hits": hits}, err)
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "get_document", Description: "Ein Dokument mit Bildfassungen, aktuellen Feldern und Fassungsliste."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in idIn) (*mcp.CallToolResult, any, error) {
			return toolResult(st.GetDocument(in.ID))
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "list_documents", Description: "Kurzliste der Dokumente, neueste zuerst."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in listIn) (*mcp.CallToolResult, any, error) {
			docs, total, err := st.ListDocuments(in.Type, in.Limit, in.Offset)
			if err != nil {
				return nil, nil, err
			}
			short := make([]map[string]any, 0, len(docs))
			for _, d := range docs {
				item := map[string]any{"id": d.ID, "type": d.Type, "title": d.Title, "source_name": d.SourceName,
					"created_at": d.CreatedAt, "updated_at": d.UpdatedAt}
				if d.Fields != nil {
					item["fields"] = d.Fields.Data
				}
				short = append(short, item)
			}
			return toolResult(map[string]any{"documents": short, "total": total}, nil)
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "list_document_types", Description: "Alle Dokumenttypen mit aktueller Schemafassung und Zahl der Dokumente."},
		func(ctx context.Context, _ *mcp.CallToolRequest, _ noIn) (*mcp.CallToolResult, any, error) {
			types, err := st.ListTypes()
			return toolResult(map[string]any{"types": types}, err)
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "get_schema", Description: "Feldliste eines Dokumenttyps in einer Schemafassung."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in schemaIn) (*mcp.CallToolResult, any, error) {
			return toolResult(st.GetSchema(in.Type, in.Version))
		})

	mcp.AddTool(srv, &mcp.Tool{Name: "get_audit_log", Description: "Protokolleinträge, neueste zuerst, wahlweise zu einem Dokument oder Typ."},
		func(ctx context.Context, _ *mcp.CallToolRequest, in auditIn) (*mcp.CallToolResult, any, error) {
			entries, err := st.AuditList(AuditFilter{EntityID: in.EntityID, Limit: in.Limit})
			return toolResult(map[string]any{"entries": entries}, err)
		})

	return srv
}

func (s *Server) mcpHandler() http.Handler {
	srv := s.mcpServer()
	return mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return srv }, &mcp.StreamableHTTPOptions{
		Stateless:    true,
		JSONResponse: true,
		// Der Zugang ist durch den Token geschützt und wird über die App
		// durchgereicht, deren Host-Kopfzeile hier ankommt.
		DisableLocalhostProtection: true,
	})
}
