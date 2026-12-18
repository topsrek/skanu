package agent

import (
	"strings"
	"testing"
)

func TestUnescapeLiteralUnicode(t *testing.T) {
	if got := unescapeLiteralUnicode(`H\u00e4ndler`); got != "Händler" {
		t.Fatalf("literal %q", got)
	}
	if got := unescapeLiteralUnicode("Händler"); got != "Händler" {
		t.Fatalf("klartext %q", got)
	}
	raw := `{"name":"H\\u00e4ndler"}`
	got := unescapeLiteralUnicode(raw)
	if !strings.Contains(got, "Händler") || !strings.Contains(got, `"name"`) {
		t.Fatalf("json %q", got)
	}
	if got := unescapeLiteralUnicode(`\uD83D\uDE00`); got != "😀" {
		t.Fatalf("surrogat %q", got)
	}
	if got := unescapeLiteralUnicode(`C:\users`); got != `C:\users` {
		t.Fatalf("pfad %q", got)
	}
	if !strings.Contains(promptAnalyst, "ohne API-Kosten") || !strings.Contains(promptAnalyst, "regel_weiche") {
		t.Fatal("promptAnalyst nennt die Prüf-Bausteine nicht")
	}
}
