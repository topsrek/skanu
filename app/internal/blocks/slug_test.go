package blocks

import (
	"strings"
	"testing"
)

func TestMakeSlug(t *testing.T) {
	got := makeSlug("2026-11-12", "Wienfluss Spedition OG", "RE-2026-0412")
	if got != "2026-11-12_wienfluss-spedition_re-2026-0412" {
		t.Fatalf("slug %q", got)
	}
	folded := makeSlug("", "Händler Müller", "Straße")
	if folded != "haendler-mueller_strasse" {
		t.Fatalf("umlaute %q", folded)
	}
	long := makeSlug("2026-01-01", strings.Repeat("äöüß ", 30), "RE-1")
	if len(long) > 64 {
		t.Fatalf("länge %d %q", len(long), long)
	}
	for _, r := range long {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') && r != '_' && r != '-' {
			t.Fatalf("zeichen %q in %q", r, long)
		}
	}
	if title(Fields{DocType: "kassenbon", Fields: map[string]Field{
		"haendler": {Value: "Bistro Naschmarkt"},
		"datum":    {Value: "2026-11-12"},
		"brutto":   {Value: "19.10"},
		"waehrung": {Value: "EUR"},
	}}, "fallback") != "Bistro Naschmarkt · 12.11.2026 (19,10 €)" {
		t.Fatal("kassenbon-titel")
	}
	if title(Fields{DocType: "brief", Fields: map[string]Field{
		"absender": {Value: "Finanzamt Wien"},
		"betreff":  {Value: "Einkommensteuerbescheid"},
	}}, "fallback") != "Finanzamt Wien · Einkommensteuerbescheid" {
		t.Fatal("brief-titel")
	}
}
