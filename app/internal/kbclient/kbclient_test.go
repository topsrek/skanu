package kbclient

import (
	"bytes"
	"context"
	"encoding/json"
	"image"
	"image/png"
	"net/url"
	"os"
	"testing"

	"skanu/app/internal/core"
)

// TestAgainstService runs the whole client against a running kb service.
// Set KB_TEST_URL (for example http://127.0.0.1:18091) to enable it.
func TestAgainstService(t *testing.T) {
	base := os.Getenv("KB_TEST_URL")
	if base == "" {
		t.Skip("KB_TEST_URL nicht gesetzt")
	}
	c := New(base, "dev-read", "dev-write")
	ctx := core.WithReason(core.WithActor(context.Background(), "workflow:rechnung@1"), "Prüflauf mit Umlauten: äöü")

	types, err := c.ListTypes(ctx)
	if err != nil || len(types) < 4 {
		t.Fatalf("ListTypes: %v %+v", err, types)
	}
	doc, err := c.CreateDocument(ctx, nil, "", "IMG_1.png")
	if err != nil || doc.ID == "" {
		t.Fatalf("CreateDocument: %v %+v", err, doc)
	}
	var buf bytes.Buffer
	png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 8, 6)))
	r, err := c.PutRendition(ctx, doc.ID, "original", buf.Bytes(), "image/png", map[string]any{"node": "eingang", "ort": "Büro"})
	if err != nil || r.SHA256 == "" || r.Width != 8 || r.Height != 6 || r.Version != 1 {
		t.Fatalf("PutRendition: %v %+v", err, r)
	}
	typ, title := "rechnung", "Rechnung Huber Bürobedarf"
	if err := c.PatchDocument(ctx, doc.ID, &title, &typ); err != nil {
		t.Fatalf("PatchDocument: %v", err)
	}
	schema, err := c.GetSchema(ctx, "rechnung", 0)
	if err != nil || schema.Version != 1 || len(schema.Fields) != 9 {
		t.Fatalf("GetSchema: %v %+v", err, schema)
	}
	v, err := c.PutFields(ctx, doc.ID, core.KBFieldsWrite{
		Data:    map[string]string{"lieferant": "Huber Bürobedarf GmbH", "datum": "2026-12-11", "brutto": "148.80"},
		Details: json.RawMessage(`{"brutto":{"confidence":0.93},"_unbekannt":{"kundennr":"K-77"}}`),
		OCRText: "Rechnung Nr. 2026-0412 Huber",
	})
	if err != nil || v != 1 {
		t.Fatalf("PutFields: %v %d", err, v)
	}
	if _, err := c.PutFields(ctx, doc.ID, core.KBFieldsWrite{Data: map[string]string{"gibtsnicht": "x"}}); err == nil {
		t.Fatal("Feld außerhalb des Schemas hätte abgelehnt werden müssen")
	} else if e, ok := err.(*Error); !ok || e.Status != 422 {
		t.Fatalf("erwartet 422, bekam %v", err)
	}
	got, err := c.GetDocument(ctx, doc.ID)
	if err != nil || got.Fields == nil || got.Fields.Data["brutto"] != "148.80" || got.Type == nil || *got.Type != "rechnung" || len(got.Renditions["original"]) != 1 {
		t.Fatalf("GetDocument: %v %+v", err, got)
	}
	list, err := c.ListDocuments(ctx, "rechnung", 10, 0)
	if err != nil || len(list) == 0 || list[0].Fields == nil {
		t.Fatalf("ListDocuments: %v %+v", err, list)
	}
	hits, err := c.Search(ctx, "Buro Hub", "", 5)
	if err != nil || len(hits) == 0 {
		t.Fatalf("Search: %v %+v", err, hits)
	}
	nv, err := c.PutSchema(ctx, "rechnung", core.KBSchemaChange{
		Fields:    append(schema.Fields, core.KBSchemaField{Key: "kundennr", Label: "Kundennummer", Datatype: "text"}),
		Migration: []json.RawMessage{json.RawMessage(`{"op":"add","key":"kundennr"}`)},
		Reason:    "Feld kam in Dokumenten vor",
	})
	if err != nil || nv != 2 {
		t.Fatalf("PutSchema: %v %d", err, nv)
	}
	if err := c.CreateType(ctx, "lieferschein", "Lieferschein", []core.KBSchemaField{{Key: "datum", Label: "Datum", Datatype: "datum"}}, "neuer Typ"); err != nil {
		t.Fatalf("CreateType: %v", err)
	}
	es, err := c.Audit(ctx, url.Values{"entity_id": {doc.ID}})
	if err != nil || len(es) < 4 {
		t.Fatalf("Audit: %v %d", err, len(es))
	}
	var sawReason bool
	for _, e := range es {
		if e.Actor != "workflow:rechnung@1" && e.Action != "fields.migrate" {
			t.Fatalf("Urheber falsch: %+v", e)
		}
		if e.Reason == "Prüflauf mit Umlauten: äöü" {
			sawReason = true
		}
	}
	if !sawReason {
		t.Fatalf("Begründung kam nicht an: %+v", es[0])
	}
	raw, err := c.AuditVerify(ctx)
	if err != nil || !bytes.Contains(raw, []byte(`"ok":true`)) {
		t.Fatalf("AuditVerify: %v %s", err, raw)
	}
}
