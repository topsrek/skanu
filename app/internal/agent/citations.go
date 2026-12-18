package agent

import (
	"regexp"
	"strings"
)

// Citation is one checked reference in an answer.
type Citation struct {
	Nr    int    `json:"nr"`
	DocID string `json:"docId"`
	Field string `json:"field,omitempty"`
	Title string `json:"title,omitempty"`
	Value string `json:"value,omitempty"`
}

var markerRe = regexp.MustCompile(`\[\[doc:([^\]#\s]+)(?:#([^\]\s]+))?\]\]`)

// checkCitations checks every marker [[doc:ID]] or [[doc:ID#feld]] against
// the documents and fields that tools delivered in this run. Markers for
// unknown documents are removed. A known document with an unknown field
// keeps the reference to the document only. Both cases are returned as
// rejected so that they end up in the log; the model cannot invent a source.
func checkCitations(text string, seen map[string]*seenDoc) (clean string, cites []Citation, rejected []string) {
	index := map[string]int{}
	clean = markerRe.ReplaceAllStringFunc(text, func(m string) string {
		sub := markerRe.FindStringSubmatch(m)
		docID, field := sub[1], sub[2]
		d := seen[docID]
		if d == nil {
			rejected = append(rejected, m)
			return ""
		}
		value := ""
		if field != "" {
			v, ok := d.Fields[field]
			if !ok {
				rejected = append(rejected, m)
				field = ""
			} else {
				value = v
			}
		}
		marker := "[[doc:" + docID + "]]"
		if field != "" {
			marker = "[[doc:" + docID + "#" + field + "]]"
		}
		if _, ok := index[marker]; !ok {
			index[marker] = len(cites) + 1
			cites = append(cites, Citation{Nr: len(cites) + 1, DocID: docID, Field: field, Title: d.Title, Value: value})
		}
		return marker
	})
	if len(rejected) > 0 {
		// Lücken schließen, die ein entfernter Marker hinterlässt.
		clean = regexp.MustCompile(`[ \t]+([.,;:!?])`).ReplaceAllString(clean, "$1")
		clean = regexp.MustCompile(`[ \t]{2,}`).ReplaceAllString(clean, " ")
		clean = strings.TrimSpace(clean)
	}
	return clean, cites, rejected
}
