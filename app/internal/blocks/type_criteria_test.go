package blocks

import (
	"context"
	"strings"
	"testing"

	"skanu/app/internal/core"
)

// Ein vom Schema-Kurator angelegter Typ bekommt Label und Felder als Kriterium,
// und „sonstiges“ beansprucht diese Dokumentart nicht mehr für sich.
func TestTypeCriteriaCustomType(t *testing.T) {
	kb := &stubKB{schemas: map[string]core.KBSchema{
		"vertrag": {TypeID: "vertrag", Version: 1, Fields: []core.KBSchemaField{
			{Key: "vertragsnummer", Label: "Vertragsnummer"}, {Key: "laufzeit", Label: "Laufzeit"},
		}},
	}}
	env := &Env{Deps: core.Deps{KB: kb}}
	types := []core.KBType{{ID: "rechnung", Label: "Rechnung"}, {ID: "sonstiges", Label: "Sonstiges"}, {ID: "vertrag", Label: "Vertrag"}}
	c := typeCriteria(context.Background(), env, types)
	if !strings.Contains(c["vertrag"], "Vertrag") || !strings.Contains(c["vertrag"], "Vertragsnummer") || !strings.Contains(c["vertrag"], "Laufzeit") {
		t.Fatalf("Kriterium des neuen Typs ohne Label oder Felder: %q", c["vertrag"])
	}
	so := c["sonstiges"]
	if strings.Contains(so, "Vertrag,") || strings.Contains(so, " Vertrag ") {
		t.Fatalf("sonstiges beansprucht weiter Verträge: %q", so)
	}
	if !strings.Contains(so, "Lieferschein") || !strings.Contains(so, "keiner der eigenen Dokumenttypen") {
		t.Fatalf("sonstiges verliert andere Begriffe oder den Vorrang-Hinweis: %q", so)
	}
	if c["rechnung"] != typeHints["rechnung"] {
		t.Fatalf("Starttyp verändert: %q", c["rechnung"])
	}
}

func TestTypeCriteriaOnlyStartTypes(t *testing.T) {
	env := &Env{Deps: core.Deps{KB: &stubKB{}}}
	types := []core.KBType{{ID: "rechnung"}, {ID: "kassenbon"}, {ID: "brief"}, {ID: "sonstiges"}}
	c := typeCriteria(context.Background(), env, types)
	for _, ty := range types {
		if c[ty.ID] != typeHints[ty.ID] {
			t.Fatalf("%s: %q statt %q", ty.ID, c[ty.ID], typeHints[ty.ID])
		}
	}
}
