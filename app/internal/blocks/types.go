// Package blocks holds the fixed set of workflow building blocks: their
// description (ports, parameters) and their implementation. A workflow can
// only use blocks registered here; there is no freely executable code.
package blocks

import (
	"context"
	"encoding/json"
)

// PortType is the type of a value passed along an edge.
type PortType string

const (
	TBild   PortType = "bild"
	TUmriss PortType = "umriss"
	TText   PortType = "text"
	TTyp    PortType = "typ"
	TFelder PortType = "felder"
	TAblage PortType = "ablage"
	TExport PortType = "export"
)

type Port struct {
	Name     string   `json:"name"`
	Type     PortType `json:"type"`
	Required bool     `json:"required"`
	Label    string   `json:"label,omitempty"`
}

type ParamSpec struct {
	Name     string   `json:"name"`
	Label    string   `json:"label,omitempty"`
	Kind     string   `json:"kind"` // "string" | "number" | "bool" | "enum"
	Required bool     `json:"required"`
	Default  any      `json:"default,omitempty"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	Enum     []string `json:"enum,omitempty"`
}

type BlockSpec struct {
	Type        string      `json:"type"`
	Label       string      `json:"label"`
	Description string      `json:"description"`
	Category    string      `json:"category,omitempty"` // eingang | nachbearbeitung | analyse | pruefung | mensch | ablage
	Inputs      []Port      `json:"inputs"`
	Outputs     []Port      `json:"outputs"`
	Params      []ParamSpec `json:"params"`
}

func (s BlockSpec) Input(name string) *Port {
	for i := range s.Inputs {
		if s.Inputs[i].Name == name {
			return &s.Inputs[i]
		}
	}
	return nil
}

func (s BlockSpec) Output(name string) *Port {
	for i := range s.Outputs {
		if s.Outputs[i].Name == name {
			return &s.Outputs[i]
		}
	}
	return nil
}

func (s BlockSpec) Param(name string) *ParamSpec {
	for i := range s.Params {
		if s.Params[i].Name == name {
			return &s.Params[i]
		}
	}
	return nil
}

// Value is what travels along an edge. Images travel as a reference
// ("blob:<sha256>"), never as bytes.
type Value struct {
	Type PortType        `json:"type"`
	Ref  string          `json:"ref,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

// RunMeta tells a block which run it works for.
type RunMeta struct {
	RunID          string
	WorkflowID     string
	Version        int
	DocType        string // may be empty until the type is known
	FileName       string
	FileRef        string // the upload as "blob:<sha256>"
	FileMime       string
	DocID          string                                        // already created KB document id (for idempotent resume)
	SaveDocID      func(ctx context.Context, docID string) error // persists docID immediately after CreateDocument
	Warnings       []Warning                                     // hints collected earlier in this run
	Abteilung      string
	Mitarbeiter    string
	Quelle         string // form field quelle, empty means upload
	OriginalPfad   string
	GeraetOS       string // browser hint, EXIF software wins when present
	DateiGeaendert string
}

// Actor is the author string for everything the run writes.
func (m RunMeta) Actor() string {
	return "workflow:" + m.WorkflowID + "@" + itoa(m.Version)
}

type RunInput struct {
	Meta             RunMeta
	NodeID           string
	Params           map[string]any
	Inputs           map[string]Value
	Answer           json.RawMessage // only set on the second call after a question
	PreviousQuestion *Question       // set together with Answer, if the block asked before
}

type RunOutput struct {
	Outputs  map[string]Value // only delivered outputs; missing ones are dead
	Wait     *Question        // set = pause the run
	DocType  string           // set = the block decided the document type
	DocID    string           // set = the document was stored under this id
	Abort    bool             // set = the user discarded the document, the run ends as "abgebrochen"
	Note     string           // short German sentence for log and events
	Warnings []Warning        // hints collected by a check block
}

// Question is what a paused run asks the user.
type Question struct {
	Text   string          `json:"text"`
	Image  string          `json:"image,omitempty"`
	Fields json.RawMessage `json:"fields,omitempty"`
	Reason string          `json:"reason,omitempty"` // unscharf | abgeschnitten | kein_dokument | typ_unbekannt | feld_unsicher | feld_fehlt
}

// Answer is the body of an answer to a question (contract section 4).
type Answer struct {
	Fields  map[string]string `json:"fields,omitempty"`
	DocType string            `json:"docType,omitempty"`
	Action  string            `json:"action,omitempty"` // "weiter" | "verwerfen"
	Note    string            `json:"note,omitempty"`
}

type Block interface {
	Spec() BlockSpec
	Run(ctx context.Context, in RunInput) (RunOutput, error)
}

// Registry maps BlockSpec.Type to the block. It is fixed in code.
type Registry map[string]Block

// Specs returns all specs in a stable, pipeline-like order.
func (r Registry) Specs() []BlockSpec {
	out := make([]BlockSpec, 0, len(r))
	for _, t := range Order {
		if b, ok := r[t]; ok {
			out = append(out, b.Spec())
		}
	}
	return out
}

// Field is one extracted field with its confidence.
type Field struct {
	Value      string   `json:"value"`
	Confidence float64  `json:"confidence"`
	Box        *FracBox `json:"box,omitempty"` // position on the cleaned image, fractions
	Source     string   `json:"source,omitempty"`
}

type FracBox struct {
	Top    float64 `json:"top"`
	Bottom float64 `json:"bottom"`
	Left   float64 `json:"left"`
	Right  float64 `json:"right"`
}

// Fields is the data of a value of type "felder".
type Fields struct {
	Confidence    float64           `json:"confidence"`
	DocType       string            `json:"docType,omitempty"`
	Fields        map[string]Field  `json:"fields"`
	Reason        string            `json:"reason,omitempty"`
	Missing       []string          `json:"missing,omitempty"`
	Unknown       map[string]string `json:"unknown,omitempty"`
	NotPresent    map[string]bool   `json:"notPresent,omitempty"` // optionales Feld, Modell sicher: steht nicht auf dem Beleg
	SchemaVersion int               `json:"schemaVersion,omitempty"`
	Corrected     []string          `json:"corrected,omitempty"` // keys the user changed in an answer
	Note          string            `json:"note,omitempty"`
	Warnings      []Warning         `json:"warnings,omitempty"`
}

// Warning is one structured hint from a check branch. The run collects them
// and ablegen stores them under details._warnungen.
type Warning struct {
	NodeID   string `json:"nodeId,omitempty"`
	Block    string `json:"block,omitempty"`
	Severity string `json:"severity"` // "warnung" | "kritisch"
	Code     string `json:"code"`
	Title    string `json:"title"`
	Detail   string `json:"detail"`
	RefDocID string `json:"refDocId,omitempty"`
}

// IsPruefung reports blocks of category "pruefung". ablegen waits for them.
func IsPruefung(blockType string) bool {
	s, ok := Specs[blockType]
	return ok && s.Category == "pruefung"
}

// Outline is the data of a value of type "umriss". Quad is in pixels of the
// normalized input image: top-left, top-right, bottom-right, bottom-left.
type Outline struct {
	Quad       [4][2]float64 `json:"quad"`
	Width      int           `json:"width"`
	Height     int           `json:"height"`
	Found      bool          `json:"found"`
	Confidence float64       `json:"confidence"`
	Method     string        `json:"method"` // "liquid+klassisch" | "liquid" | "klassisch" | "ganzes_bild"
	IsDocument *float64      `json:"isDocument,omitempty"`
	Blurry     *float64      `json:"blurry,omitempty"`
	Complete   *float64      `json:"complete,omitempty"`
	Sharpness  float64       `json:"sharpness,omitempty"`
}

// TextData is the data of a value of type "text".
type TextData struct {
	Text     string `json:"text"`
	Provider string `json:"provider"` // "liquid" | "grok" | "pdf" | "keiner"
	Note     string `json:"note,omitempty"`
}

// TypeData is the data of a value of type "typ".
type TypeData struct {
	DocType       string             `json:"docType"`
	Confidence    float64            `json:"confidence"`
	Probabilities map[string]float64 `json:"probabilities,omitempty"`
	Provider      string             `json:"provider"`
	Guess         string             `json:"guess,omitempty"` // best candidate below the threshold
}

// StoredData is the data of a value of type "ablage".
type StoredData struct {
	DocID         string   `json:"docId"`
	DocType       string   `json:"docType"`
	Renditions    []string `json:"renditions"`
	FieldsVersion int      `json:"fieldsVersion"`
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// JSON marshals v and panics never: on error it returns null.
func JSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		return json.RawMessage("null")
	}
	return b
}
