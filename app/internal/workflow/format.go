package workflow

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"regexp"
	"sort"
	"strings"
	"time"

	"skanu/app/internal/blocks"
)

type Node struct {
	ID     string         `json:"id"`
	Type   string         `json:"type"`
	Group  string         `json:"group,omitempty"`
	Params map[string]any `json:"params"`
}

// NodeGroup is a declarative supernode: several nodes share an id so the
// surface can collapse them (for example the post-processing chain).
type NodeGroup struct {
	ID        string `json:"id"`
	Label     string `json:"label"`
	Collapsed bool   `json:"collapsed,omitempty"`
}

type Edge struct {
	From string `json:"from"` // "knoten.ausgang"
	To   string `json:"to"`   // "knoten.eingang"
}

func (e Edge) Key() string { return e.From + "->" + e.To }

type Workflow struct {
	ID      string      `json:"id"`
	DocType string      `json:"docType"`
	Name    string      `json:"name"`
	Version int         `json:"version"`
	Nodes   []Node      `json:"nodes"`
	Edges   []Edge      `json:"edges"`
	Groups  []NodeGroup `json:"groups,omitempty"`
}

func (w *Workflow) node(id string) *Node {
	for i := range w.Nodes {
		if w.Nodes[i].ID == id {
			return &w.Nodes[i]
		}
	}
	return nil
}

func (w Workflow) clone() Workflow {
	b, _ := json.Marshal(w)
	var c Workflow
	_ = json.Unmarshal(b, &c)
	if c.Nodes == nil {
		c.Nodes = []Node{}
	}
	if c.Edges == nil {
		c.Edges = []Edge{}
	}
	for i := range c.Nodes {
		if c.Nodes[i].Params == nil {
			c.Nodes[i].Params = map[string]any{}
		}
	}
	return c
}

// Op is one change command.
type Op struct {
	Op     string         `json:"op"`
	Node   *Node          `json:"node,omitempty"`
	ID     string         `json:"id,omitempty"`
	Params map[string]any `json:"params,omitempty"`
	From   string         `json:"from,omitempty"`
	To     string         `json:"to,omitempty"`
	In     string         `json:"in,omitempty"`
	Out    string         `json:"out,omitempty"`
}

type ParamChange struct {
	Node   string `json:"node"`
	Param  string `json:"param"`
	Before any    `json:"before"`
	After  any    `json:"after"`
}

type Diff struct {
	AddedNodes    []string      `json:"addedNodes"`
	RemovedNodes  []string      `json:"removedNodes"`
	AddedEdges    []string      `json:"addedEdges"`
	RemovedEdges  []string      `json:"removedEdges"`
	ChangedParams []ParamChange `json:"changedParams"`
}

// Revision is one immutable version of a workflow.
type Revision struct {
	WorkflowID  string    `json:"workflowId"`
	Version     int       `json:"version"`
	Parent      int       `json:"parent"`
	Author      string    `json:"author"`
	ConfirmedBy string    `json:"confirmedBy,omitempty"`
	Reason      string    `json:"reason"`
	Ops         []Op      `json:"ops"`
	Diff        Diff      `json:"diff"`
	Graph       Workflow  `json:"graph"`
	CreatedAt   time.Time `json:"createdAt"`
	LogEntryID  string    `json:"logEntryId"`
}

type Violation struct {
	Code    string `json:"code"`
	Op      *int   `json:"op,omitempty"`
	Node    string `json:"node,omitempty"`
	Port    string `json:"port,omitempty"`
	Param   string `json:"param,omitempty"`
	Message string `json:"message"`
}

var idPattern = regexp.MustCompile(`^[a-z][a-z0-9_]*$`)

const maxNodes = 50

func splitPort(s string) (node, port string, ok bool) {
	i := strings.IndexByte(s, '.')
	if i <= 0 || i == len(s)-1 || strings.Count(s, ".") != 1 {
		return "", "", false
	}
	return s[:i], s[i+1:], true
}

// isEntryBlock reports workflow entry blocks. eingang is the required upload;
// the other two are passive triggers that may fan into the same downstream input.
func isEntryBlock(t string) bool {
	switch t {
	case "eingang", "eingang_kamera", "eingang_ordner":
		return true
	}
	return false
}

func isPassiveTrigger(t string) bool {
	return t == "eingang_kamera" || t == "eingang_ordner"
}

// origin remembers which op last touched a node or edge, so that a violation
// found on the finished graph can name the op that caused it.
type origin struct {
	node map[string]int
	edge map[string]int
}

func (o *origin) nodeOp(id string) *int {
	if o == nil {
		return nil
	}
	if i, ok := o.node[id]; ok {
		return &i
	}
	return nil
}

func (o *origin) edgeOp(key string) *int {
	if o == nil {
		return nil
	}
	if i, ok := o.edge[key]; ok {
		return &i
	}
	return nil
}

// applyOps applies the commands in order to a copy of base. Commands that
// cannot be applied become violations; the rest is still applied so that all
// problems are reported at once.
func applyOps(base Workflow, ops []Op) (Workflow, *origin, []Violation) {
	w := base.clone()
	org := &origin{node: map[string]int{}, edge: map[string]int{}}
	var vs []Violation
	bad := func(i int, code, node, msg string) {
		idx := i
		vs = append(vs, Violation{Code: code, Op: &idx, Node: node, Message: msg})
	}
	hasEdge := func(e Edge) int {
		for i, x := range w.Edges {
			if x == e {
				return i
			}
		}
		return -1
	}
	addNode := func(i int, n *Node) bool {
		if n == nil || n.ID == "" {
			bad(i, "invalid_op", "", "Der Befehl braucht das Feld node mit id und type.")
			return false
		}
		if w.node(n.ID) != nil {
			bad(i, "duplicate_id", n.ID, fmt.Sprintf("Einen Knoten %q gibt es schon.", n.ID))
			return false
		}
		c := Node{ID: n.ID, Type: n.Type, Group: n.Group, Params: map[string]any{}}
		for k, v := range n.Params {
			c.Params[k] = v
		}
		w.Nodes = append(w.Nodes, c)
		org.node[n.ID] = i
		return true
	}
	for i, op := range ops {
		switch op.Op {
		case "add_node":
			addNode(i, op.Node)
		case "remove_node":
			if w.node(op.ID) == nil {
				bad(i, "unknown_node", op.ID, fmt.Sprintf("Knoten %q gibt es nicht.", op.ID))
				continue
			}
			nodes := w.Nodes[:0]
			for _, n := range w.Nodes {
				if n.ID != op.ID {
					nodes = append(nodes, n)
				}
			}
			w.Nodes = nodes
			edges := []Edge{}
			for _, e := range w.Edges {
				fn, _, _ := splitPort(e.From)
				tn, _, _ := splitPort(e.To)
				if fn != op.ID && tn != op.ID {
					edges = append(edges, e)
				}
			}
			w.Edges = edges
		case "set_params":
			n := w.node(op.ID)
			if n == nil {
				bad(i, "unknown_node", op.ID, fmt.Sprintf("Knoten %q gibt es nicht.", op.ID))
				continue
			}
			if n.Params == nil {
				n.Params = map[string]any{}
			}
			for k, v := range op.Params {
				if v == nil {
					delete(n.Params, k)
				} else {
					n.Params[k] = v
				}
			}
			org.node[op.ID] = i
		case "connect":
			e := Edge{From: op.From, To: op.To}
			if op.From == "" || op.To == "" {
				bad(i, "invalid_op", "", "connect braucht from und to.")
				continue
			}
			if hasEdge(e) >= 0 {
				bad(i, "duplicate_edge", "", fmt.Sprintf("Die Kante %s gibt es schon.", e.Key()))
				continue
			}
			w.Edges = append(w.Edges, e)
			org.edge[e.Key()] = i
		case "disconnect":
			e := Edge{From: op.From, To: op.To}
			j := hasEdge(e)
			if j < 0 {
				bad(i, "unknown_edge", "", fmt.Sprintf("Die Kante %s gibt es nicht.", e.Key()))
				continue
			}
			w.Edges = append(w.Edges[:j], w.Edges[j+1:]...)
		case "insert_between":
			e := Edge{From: op.From, To: op.To}
			j := hasEdge(e)
			if j < 0 {
				bad(i, "unknown_edge", "", fmt.Sprintf("Die Kante %s gibt es nicht.", e.Key()))
				continue
			}
			if op.In == "" || op.Out == "" {
				bad(i, "invalid_op", "", "insert_between braucht in und out (Eingang und Ausgang des neuen Knotens).")
				continue
			}
			if !addNode(i, op.Node) {
				continue
			}
			a := Edge{From: op.From, To: op.Node.ID + "." + op.In}
			b := Edge{From: op.Node.ID + "." + op.Out, To: op.To}
			rest := append([]Edge{}, w.Edges[:j]...)
			rest = append(rest, a, b)
			rest = append(rest, w.Edges[j+1:]...)
			w.Edges = rest
			org.edge[a.Key()] = i
			org.edge[b.Key()] = i
		default:
			bad(i, "unknown_op", "", fmt.Sprintf("Befehl %q gibt es nicht. Erlaubt: add_node, remove_node, set_params, connect, disconnect, insert_between.", op.Op))
		}
	}
	return w, org, vs
}

// Validate checks a whole graph against the block registry (R3 section 5,
// rules 3 to 8). It reports all violations at once.
func Validate(w Workflow, reg blocks.Registry, org *origin) []Violation {
	var vs []Violation
	add := func(v Violation) { vs = append(vs, v) }

	if len(w.Nodes) > maxNodes {
		add(Violation{Code: "too_many_nodes", Message: fmt.Sprintf("Ein Workflow hat höchstens %d Knoten, dieser hätte %d.", maxNodes, len(w.Nodes))})
	}
	specs := map[string]blocks.BlockSpec{}
	seen := map[string]bool{}
	entries := 0
	for _, n := range w.Nodes {
		op := org.nodeOp(n.ID)
		if !idPattern.MatchString(n.ID) {
			add(Violation{Code: "invalid_id", Op: op, Node: n.ID, Message: fmt.Sprintf("Die Knoten-ID %q passt nicht zum Muster: Kleinbuchstabe, dann Kleinbuchstaben, Ziffern oder Unterstrich.", n.ID)})
		}
		if seen[n.ID] {
			add(Violation{Code: "duplicate_id", Op: op, Node: n.ID, Message: fmt.Sprintf("Die Knoten-ID %q kommt mehrfach vor.", n.ID)})
			continue
		}
		seen[n.ID] = true
		b, ok := reg[n.Type]
		if !ok {
			add(Violation{Code: "unknown_block", Op: op, Node: n.ID, Message: fmt.Sprintf("Den Baustein %q gibt es nicht. Das Verzeichnis steht unter GET /api/blocks.", n.Type)})
			continue
		}
		spec := b.Spec()
		specs[n.ID] = spec
		if n.Type == "eingang" {
			entries++
		}
		keys := make([]string, 0, len(n.Params))
		for k := range n.Params {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			ps := spec.Param(k)
			if ps == nil {
				add(Violation{Code: "unknown_param", Op: op, Node: n.ID, Param: k, Message: fmt.Sprintf("Der Baustein %s kennt keinen Parameter %q.", n.Type, k)})
				continue
			}
			if msg := checkParam(*ps, n.Params[k]); msg != "" {
				add(Violation{Code: "invalid_param", Op: op, Node: n.ID, Param: k, Message: msg})
			}
		}
		for _, ps := range spec.Params {
			if _, ok := n.Params[ps.Name]; ps.Required && !ok {
				add(Violation{Code: "missing_param", Op: op, Node: n.ID, Param: ps.Name, Message: fmt.Sprintf("Der Pflichtparameter %q fehlt am Knoten %s.", ps.Name, n.ID)})
			}
		}
	}

	// Kanten
	fed := map[string]bool{}      // "knoten.eingang" hat eine Kante
	next := map[string][]string{} // Knoten -> Nachfolger
	indeg := map[string]int{}     // für Kahn
	edgeSeen := map[string]bool{}
	for _, e := range w.Edges {
		op := org.edgeOp(e.Key())
		if edgeSeen[e.Key()] {
			add(Violation{Code: "duplicate_edge", Op: op, Message: fmt.Sprintf("Die Kante %s kommt mehrfach vor.", e.Key())})
			continue
		}
		edgeSeen[e.Key()] = true
		fn, fp, ok1 := splitPort(e.From)
		tn, tp, ok2 := splitPort(e.To)
		if !ok1 || !ok2 {
			add(Violation{Code: "unknown_port", Op: op, Message: fmt.Sprintf("Die Kante %s braucht beide Enden in der Form knoten.port.", e.Key())})
			continue
		}
		okEdge := true
		if !seen[fn] {
			add(Violation{Code: "unknown_node", Op: op, Node: fn, Message: fmt.Sprintf("Die Kante %s beginnt an einem Knoten %q, den es nicht gibt.", e.Key(), fn)})
			okEdge = false
		}
		if !seen[tn] {
			add(Violation{Code: "unknown_node", Op: op, Node: tn, Message: fmt.Sprintf("Die Kante %s endet an einem Knoten %q, den es nicht gibt.", e.Key(), tn)})
			okEdge = false
		}
		if !okEdge {
			continue
		}
		fs, okf := specs[fn]
		ts, okt := specs[tn]
		if !okf || !okt {
			continue // unknown_block ist schon gemeldet
		}
		out := fs.Output(fp)
		in := ts.Input(tp)
		if out == nil {
			msg := fmt.Sprintf("%s hat keinen Ausgang %q. Ausgänge: %s.", fn, fp, portNames(fs.Outputs))
			if fs.Input(fp) != nil {
				msg = fmt.Sprintf("%s.%s ist ein Eingang, eine Kante muss an einem Ausgang beginnen. Ausgänge: %s.", fn, fp, portNames(fs.Outputs))
			}
			add(Violation{Code: "unknown_port", Op: op, Node: fn, Port: fp, Message: msg})
		}
		if in == nil {
			msg := fmt.Sprintf("%s hat keinen Eingang %q. Eingänge: %s.", tn, tp, portNames(ts.Inputs))
			if ts.Output(tp) != nil {
				msg = fmt.Sprintf("%s.%s ist ein Ausgang, eine Kante muss an einem Eingang enden. Eingänge: %s.", tn, tp, portNames(ts.Inputs))
			}
			add(Violation{Code: "unknown_port", Op: op, Node: tn, Port: tp, Message: msg})
		}
		if out == nil || in == nil {
			continue
		}
		if out.Type != in.Type {
			add(Violation{Code: "port_type_mismatch", Op: op, Node: tn, Port: tp, Message: fmt.Sprintf("%s (Typ %s) passt nicht auf %s (Typ %s).", e.From, out.Type, e.To, in.Type)})
			continue
		}
		// Mehrere Kanten auf denselben Eingang sind erlaubt (Fan-in).
		// Eingang, Kamera und Ordner dürfen gemeinsam auf segmentieren.bild zeigen;
		// dort nimmt der Lauf den ersten gelieferten Wert.
		// ablegen.hinweise sammelt die ok-Ausgänge der Prüf-Äste: alle
		// gelieferten warnings werden zusammengeführt.
		fed[e.To] = true
		next[fn] = append(next[fn], tn)
		indeg[tn]++
	}

	for _, n := range w.Nodes {
		spec, ok := specs[n.ID]
		if !ok {
			continue
		}
		for _, p := range spec.Inputs {
			if p.Required && !fed[n.ID+"."+p.Name] {
				add(Violation{Code: "missing_input", Op: org.nodeOp(n.ID), Node: n.ID, Port: p.Name, Message: fmt.Sprintf("Der Pflichteingang %s.%s (Typ %s) hat keine Kante.", n.ID, p.Name, p.Type)})
			}
		}
	}

	// Einstieg und Erreichbarkeit. Mindestens ein Datei-Eingang (eingang),
	// damit ein Upload immer einen Start hat. Kamera und Ordner sind weitere
	// Wurzeln und gelten damit als erreichbar, auch ohne Kante vom Upload.
	if entries < 1 {
		add(Violation{Code: "no_entry", Message: fmt.Sprintf("Ein Workflow braucht mindestens einen Knoten vom Typ eingang, gefunden: %d.", entries)})
	} else {
		reach := map[string]bool{}
		var stack []string
		for _, n := range w.Nodes {
			if isEntryBlock(n.Type) {
				stack = append(stack, n.ID)
				reach[n.ID] = true
			}
		}
		for len(stack) > 0 {
			id := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			for _, m := range next[id] {
				if !reach[m] {
					reach[m] = true
					stack = append(stack, m)
				}
			}
		}
		for _, n := range w.Nodes {
			if seen[n.ID] && !reach[n.ID] {
				add(Violation{Code: "unreachable_node", Op: org.nodeOp(n.ID), Node: n.ID, Message: fmt.Sprintf("Der Knoten %s ist vom Eingang aus nicht erreichbar.", n.ID)})
			}
		}
	}

	// Kreisfreiheit (Kahn)
	if _, ok := topoOrder(w); !ok {
		add(Violation{Code: "cycle", Message: "Der Graph enthält einen Kreis. Schleifen gibt es nicht."})
	}
	return vs
}

// topoOrder sorts the nodes so that every node comes after its predecessors,
// keeping the order of w.Nodes where possible. ok is false if there is a cycle.
func topoOrder(w Workflow) ([]string, bool) {
	indeg := map[string]int{}
	next := map[string][]string{}
	for _, n := range w.Nodes {
		indeg[n.ID] = 0
	}
	for _, e := range w.Edges {
		fn, _, ok1 := splitPort(e.From)
		tn, _, ok2 := splitPort(e.To)
		if !ok1 || !ok2 {
			continue
		}
		if _, ok := indeg[fn]; !ok {
			continue
		}
		if _, ok := indeg[tn]; !ok {
			continue
		}
		next[fn] = append(next[fn], tn)
		indeg[tn]++
	}
	var order []string
	done := map[string]bool{}
	for len(order) < len(w.Nodes) {
		progressed := false
		for _, n := range w.Nodes {
			if done[n.ID] || indeg[n.ID] != 0 {
				continue
			}
			done[n.ID] = true
			order = append(order, n.ID)
			for _, m := range next[n.ID] {
				indeg[m]--
			}
			progressed = true
		}
		if !progressed {
			return order, false
		}
	}
	return order, true
}

func portNames(ps []blocks.Port) string {
	if len(ps) == 0 {
		return "keine"
	}
	names := make([]string, len(ps))
	for i, p := range ps {
		names[i] = fmt.Sprintf("%s (%s)", p.Name, p.Type)
	}
	return strings.Join(names, ", ")
}

func checkParam(ps blocks.ParamSpec, v any) string {
	switch ps.Kind {
	case "number":
		n, ok := toFloat(v)
		if !ok {
			return fmt.Sprintf("%s muss eine Zahl sein, erhalten %s.", ps.Name, show(v))
		}
		if ps.Min != nil && ps.Max != nil && (n < *ps.Min || n > *ps.Max) {
			return fmt.Sprintf("%s muss zwischen %s und %s liegen, erhalten %s.", ps.Name, num(*ps.Min), num(*ps.Max), num(n))
		}
		if ps.Min != nil && n < *ps.Min {
			return fmt.Sprintf("%s muss mindestens %s sein, erhalten %s.", ps.Name, num(*ps.Min), num(n))
		}
		if ps.Max != nil && n > *ps.Max {
			return fmt.Sprintf("%s darf höchstens %s sein, erhalten %s.", ps.Name, num(*ps.Max), num(n))
		}
	case "bool":
		if _, ok := v.(bool); !ok {
			return fmt.Sprintf("%s muss true oder false sein, erhalten %s.", ps.Name, show(v))
		}
	case "enum":
		s, ok := v.(string)
		if ok {
			for _, e := range ps.Enum {
				if e == s {
					return ""
				}
			}
		}
		return fmt.Sprintf("%s muss einer von %s sein, erhalten %s.", ps.Name, strings.Join(ps.Enum, ", "), show(v))
	default: // string
		s, ok := v.(string)
		if !ok {
			return fmt.Sprintf("%s muss ein Text sein, erhalten %s.", ps.Name, show(v))
		}
		return checkStringParam(ps.Name, s)
	}
	return ""
}

func toFloat(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, !math.IsNaN(x) && !math.IsInf(x, 0)
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	}
	return 0, false
}

func num(f float64) string {
	return strings.TrimSuffix(strings.TrimRight(fmt.Sprintf("%.4f", f), "0"), ".")
}

func show(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// MakeDiff compares two graphs.
func MakeDiff(before, after Workflow) Diff {
	d := Diff{AddedNodes: []string{}, RemovedNodes: []string{}, AddedEdges: []string{}, RemovedEdges: []string{}, ChangedParams: []ParamChange{}}
	bn := map[string]Node{}
	an := map[string]Node{}
	for _, n := range before.Nodes {
		bn[n.ID] = n
	}
	for _, n := range after.Nodes {
		an[n.ID] = n
		old, ok := bn[n.ID]
		if !ok || old.Type != n.Type {
			d.AddedNodes = append(d.AddedNodes, n.ID)
			continue
		}
		keys := map[string]bool{}
		for k := range old.Params {
			keys[k] = true
		}
		for k := range n.Params {
			keys[k] = true
		}
		sorted := make([]string, 0, len(keys))
		for k := range keys {
			sorted = append(sorted, k)
		}
		sort.Strings(sorted)
		for _, k := range sorted {
			if !reflect.DeepEqual(norm(old.Params[k]), norm(n.Params[k])) {
				d.ChangedParams = append(d.ChangedParams, ParamChange{Node: n.ID, Param: k, Before: old.Params[k], After: n.Params[k]})
			}
		}
	}
	for _, n := range before.Nodes {
		if x, ok := an[n.ID]; !ok || x.Type != n.Type {
			d.RemovedNodes = append(d.RemovedNodes, n.ID)
		}
	}
	be := map[string]bool{}
	ae := map[string]bool{}
	for _, e := range before.Edges {
		be[e.Key()] = true
	}
	for _, e := range after.Edges {
		ae[e.Key()] = true
		if !be[e.Key()] {
			d.AddedEdges = append(d.AddedEdges, e.Key())
		}
	}
	for _, e := range before.Edges {
		if !ae[e.Key()] {
			d.RemovedEdges = append(d.RemovedEdges, e.Key())
		}
	}
	return d
}

func norm(v any) any {
	if f, ok := toFloat(v); ok {
		return f
	}
	return v
}

func (d Diff) Empty() bool {
	return len(d.AddedNodes)+len(d.RemovedNodes)+len(d.AddedEdges)+len(d.RemovedEdges)+len(d.ChangedParams) == 0
}
