package yuilines

import (
	"strings"
	"unicode/utf8"
)

// ---------- flows (spec/FLOWS.md) ----------
// A flow is a Mermaid flowchart between `flow` and `end`. Each node can carry
// one step (a YL line), in a `%% node: <line>` comment or as its label; edge
// labels are conditions on earlier answers. Any Mermaid line outside the
// subset read here is kept in `source` and otherwise ignored.

// FlowSteps are the presets a flow step can be.
var FlowSteps = []string{"page", "ask", "choose", "pick", "slide", "form", "mic", "camera"}

type object = map[string]interface{}

var flowHeaderRe = rx(`^(flowchart|graph)(\s|$)`)
var flowSkipRe = rx(`^(classDef|class|style|linkStyle|click|direction|accTitle|accDescr)(\s|:|$)`)

// The reference looks ahead for the space; here it is matched and only the
// word (group 1) is used.
var stepLineRe = rx(`^(` + strings.Join(FlowSteps, "|") + `)(?:\s|$)`)
var stepHeadRe = rx(`^([a-z]+)(?:\s|$)`)
var stepCommentRe = rx(`^%%\s*(\w+)\s*:\s*(.*)$`)
var nodeIDRe = rx(`^\w+`)
var classMarkRe = rx(`^:::\w+`)
var ampRe = rx(`^\s*&\s*`)
var blockEndRe = rx(`^end\s*;?$`)

// Node shapes, longest opener first: the opener, its closers, and the shape's
// name in a diagram (a plain [box] is the default and has none).
var mermaidShapes = []struct {
	open    string
	closers []string
	name    string
}{
	{"(((", []string{")))"}, "double"}, {"([", []string{"])"}, "stadium"}, {"[[", []string{"]]"}, "subroutine"},
	{"[(", []string{")]"}, "cylinder"}, {"((", []string{"))"}, "circle"}, {"{{", []string{"}}"}, "hexagon"},
	{"[/", []string{"/]", "\\]"}, "slant"}, {"[\\", []string{"\\]", "/]"}, "slant"}, {"[", []string{"]"}, ""},
	{"(", []string{")"}, "round"}, {"{", []string{"}"}, "diamond"}, {">", []string{"]"}, "flag"},
}

// Links: `-- text -->` first, then plain arrows with an optional |label|.
// TEXT_LINK in the reference has two lookaheads. The one after the opener is
// checked by hand in textLink; the last one is group 2 here, given back.
var textLinkOpenRe = rx(`^\s*<?(?:--|==|-\.)`)
var textLinkRestRe = rx(`^\s*(.*?)\s*(?:-{2,}>|={2,}>|\.-+>|-{3,}|={3,}|\.-+)([\s\w])`)
var linkRe = rx(`^\s*(<?)(-{2,}>|-{3,}|={2,}>|={3,}|-\.+->|-\.+-|--[ox]|==[ox]|~{3,})`)
var pipeRe = rx(`^\s*\|([^|]*)\|`)
var lastRunRe = rx(`\S+$`)

// textLink reads `-- text -->` at the start of s: the text, the whole match.
func textLink(s string) (label, match string, ok bool) {
	open := textLinkOpenRe.FindString(s)
	if open == "" || (len(open) < len(s) && strings.IndexByte("->=.", s[len(open)]) >= 0) {
		return "", "", false
	}
	rest := s[len(open):]
	m := textLinkRestRe.FindStringSubmatchIndex(rest)
	if m == nil {
		return "", "", false
	}
	return rest[m[2]:m[3]], s[:len(open)+m[4]], true
}

type mermaidGroup struct {
	id, label, in string
	nodes         []interface{}
}

func (g *mermaidGroup) object() object {
	o := object{"id": g.id, "nodes": append([]interface{}{}, g.nodes...)}
	if g.label != "" {
		o["label"] = g.label
	}
	if g.in != "" {
		o["in"] = g.in
	}
	return o
}

func groupObjects(groups []*mermaidGroup) []interface{} {
	var out []interface{}
	for _, g := range groups {
		out = append(out, g.object())
	}
	return out
}

// graph is the nodes and edges being read, for a flow and for a diagram.
// Nodes keep the order they were first written in.
type graph struct {
	nodes  []object
	at     map[string]object
	edges  []interface{}
	groups []*mermaidGroup
	stack  []*mermaidGroup
}

func newGraph() graph { return graph{at: map[string]object{}} }

func (g *graph) node(id string) object {
	if n := g.at[id]; n != nil {
		return n
	}
	n := object{"id": id}
	g.at[id] = n
	g.nodes = append(g.nodes, n)
	return n
}

// place puts a node in the innermost open group, the first time it is written.
func (g *graph) place(id string) {
	if len(g.stack) == 0 {
		return
	}
	for _, gr := range g.groups {
		for _, n := range gr.nodes {
			if n == id {
				return
			}
		}
	}
	top := g.stack[len(g.stack)-1]
	top.nodes = append(top.nodes, id)
}

func (g *graph) openGroup(gr *mermaidGroup) {
	if len(g.stack) > 0 {
		gr.in = g.stack[len(g.stack)-1].id
	}
	g.groups = append(g.groups, gr)
	g.stack = append(g.stack, gr)
}

func (g *graph) closeGroup() {
	if len(g.stack) > 0 {
		g.stack = g.stack[:len(g.stack)-1]
	}
}

func (g *graph) nodeList() []interface{} {
	out := make([]interface{}, len(g.nodes))
	for i, n := range g.nodes {
		out[i] = n
	}
	return out
}

type flowStep struct {
	preset string
	props  object
}

// flowState is an open flow, a flow variant, or a diagram's flowchart (drawn).
type flowState struct {
	graph
	id, screen string
	src        []string
	depth      int
	dir        string
	steps      map[string]*flowStep
	drawn      bool
	variant    bool
	changes    []interface{}
}

var spacesRe = rx(`\s+`)

// chartDir is the direction word of a Mermaid header, TD when it has none.
func chartDir(header string) string {
	if w := spacesRe.Split(trim(header), -1); len(w) > 1 && w[1] != "" {
		return w[1]
	}
	return "TD"
}

func newFlow(h *flowHead, header string) *flowState {
	return &flowState{graph: newGraph(), id: h.id, screen: h.screen, src: append(h.pre, header), dir: strings.ToUpper(chartDir(header)), steps: map[string]*flowStep{}}
}

var brRe = rx(`<[bB][rR]\s*/?>`)
var entityRe = rx(`#(quot|amp|lt|gt|nbsp|35);`)
var charCodeRe = rx(`#(\d+);`)
var entities = map[string]string{"#quot;": `"`, "#amp;": "&", "#lt;": "<", "#gt;": ">", "#nbsp;": " ", "#35;": "#"}

// unlabel undoes Mermaid label text: quotes, markdown backticks, entity codes and <br>.
func unlabel(s string) string {
	t := trim(s)
	for _, q := range []string{`"`, "`"} {
		if len(t) >= 2 && strings.HasPrefix(t, q) && strings.HasSuffix(t, q) {
			t = t[1 : len(t)-1]
		}
	}
	t = brRe.ReplaceAllString(t, " ")
	t = entityRe.ReplaceAllStringFunc(t, func(m string) string { return entities[m] })
	t = charCodeRe.ReplaceAllStringFunc(t, func(m string) string {
		// String.fromCharCode keeps the low 16 bits.
		n := 0
		for _, d := range m[1 : len(m)-1] {
			n = (n*10 + int(d-'0')) & 0xffff
		}
		return string(rune(n))
	})
	return trim(t)
}

// stepOf reads a step from a YL line, nil when the line is not a flow step.
func stepOf(text string) *flowStep {
	m := stepLineRe.FindStringSubmatch(text)
	if m == nil {
		return nil
	}
	return &flowStep{preset: m[1], props: parseArgs(m[1], tokenize(text[len(m[1]):]))}
}

// notAStep gives the error for a line that starts with a preset no step can be.
func notAStep(text string) string {
	m := stepHeadRe.FindStringSubmatch(text)
	if m != nil && contains(PRESETS, m[1]) && !contains(FlowSteps, m[1]) {
		return "flow: a " + m[1] + " cannot be a step (" + strings.Join(FlowSteps, ", ") + ")"
	}
	return ""
}

// statements splits a Mermaid line on ";" outside quotes and brackets.
func statements(line string) []string {
	var out []string
	cur, q, depth := "", false, 0
	push := func() {
		if t := trim(cur); t != "" {
			out = append(out, t)
		}
		cur = ""
	}
	for _, c := range line {
		switch {
		case c == '"':
			q = !q
		case !q && strings.ContainsRune("[({", c):
			depth++
		case !q && strings.ContainsRune("])}", c) && depth > 0:
			depth--
		}
		if c == ';' && !q && depth == 0 {
			push()
		} else {
			cur += string(c)
		}
	}
	push()
	return out
}

type mermaidNode struct {
	id       string
	label    string
	hasLabel bool
	shape    string
}

// readNode reads one node at the start of s: id, then an optional shape with a label.
func readNode(s string) (mermaidNode, string, bool) {
	id := nodeIDRe.FindString(s)
	if id == "" {
		return mermaidNode{}, s, false
	}
	n := mermaidNode{id: id}
	rest := s[len(id):]
	for _, sh := range mermaidShapes {
		if !strings.HasPrefix(rest, sh.open) {
			continue
		}
		n.shape = sh.name
		body := rest[len(sh.open):]
		// A quoted label may hold a closer: look for it after the quotes.
		from := 0
		if strings.HasPrefix(trimStart(body), `"`) {
			q := strings.IndexByte(body, '"')
			if e := strings.IndexByte(body[q+1:], '"'); e >= 0 {
				from = q + 1 + e + 1
			}
		}
		end, size := -1, 0
		for _, c := range sh.closers {
			if i := strings.Index(body[from:], c); i >= 0 && (end < 0 || from+i < end) {
				end, size = from+i, len(c)
			}
		}
		if end < 0 {
			return mermaidNode{}, s, false
		}
		n.label, n.hasLabel = unlabel(body[:end]), true
		rest = body[end+size:]
		break
	}
	return n, rest[len(classMarkRe.FindString(rest)):], true
}

// readNodes reads a node, or several joined with "&".
func readNodes(s string) ([]mermaidNode, string, bool) {
	var out []mermaidNode
	rest := trimStart(s)
	for {
		n, after, ok := readNode(rest)
		if !ok {
			return out, rest, len(out) > 0
		}
		out = append(out, n)
		rest = after
		amp := ampRe.FindString(rest)
		if amp == "" {
			return out, rest, true
		}
		rest = rest[len(amp):]
	}
}

func (f *flowState) addNodes(nodes []mermaidNode) {
	for _, n := range nodes {
		had := f.node(n.id)
		if n.hasLabel {
			had["label"] = n.label
		}
		if f.drawn && n.shape != "" {
			had["shape"] = n.shape
		}
		f.place(n.id)
	}
}

var subgraphRe = rx(`^subgraph(\s|$)`)
var subgraphIDRe = rx(`^subgraph\s+(\w+)\s*(?:\[(.*)\])?\s*$`)
var subgraphTextRe = rx(`^subgraph\s+(.+?)\s*$`)
var wordRe = rx(`^\w+$`)

func (f *flowState) subgraph(t string) {
	f.depth++
	if !f.drawn {
		return
	}
	name, ok := group(subgraphIDRe, t, 1)
	label := name
	if ok {
		if l, has := group(subgraphIDRe, t, 2); has {
			label = l
		}
	} else {
		name, _ = group(subgraphTextRe, t, 1)
		label = name
	}
	g := &mermaidGroup{id: name, label: unlabel(label)}
	if !wordRe.MatchString(name) {
		g.id = "g" + itoa(len(f.groups)+1)
	}
	f.openGroup(g)
}

// statement reads one Mermaid line of an open flow. Returns an error message or "".
func (f *flowState) statement(t string) string {
	if t == "" {
		return ""
	}
	if strings.HasPrefix(t, "%%") {
		if strings.HasPrefix(t, "%%{") { // a directive
			return ""
		}
		m := stepCommentRe.FindStringSubmatch(t)
		if m == nil {
			return ""
		}
		if err := notAStep(m[2]); err != "" {
			return err
		}
		if step := stepOf(m[2]); step != nil {
			f.steps[m[1]] = step
		}
		return ""
	}
	if subgraphRe.MatchString(t) {
		f.subgraph(t)
		return ""
	}
	if flowSkipRe.MatchString(t) || flowHeaderRe.MatchString(t) {
		return ""
	}
	for _, st := range statements(t) {
		from, rest, ok := readNodes(st)
		if !ok {
			continue
		}
		f.addNodes(from)
		for {
			label, how, hidden, both := "", "", false, false
			if text, match, ok := textLink(rest); ok {
				label = text
				arrow := trim(match)
				both = strings.HasPrefix(arrow, "<")
				arrow = strings.TrimPrefix(arrow, "<")
				how = arrow[:2] + lastRunRe.FindString(arrow)
				rest = rest[len(match):]
			} else {
				l := linkRe.FindStringSubmatch(rest)
				if l == nil {
					break
				}
				how, both, hidden = l[2], l[1] == "<", strings.HasPrefix(l[2], "~")
				rest = rest[len(l[0]):]
				if p := pipeRe.FindStringSubmatch(rest); p != nil {
					label = p[1]
					rest = rest[len(p[0]):]
				}
			}
			to, after, ok := readNodes(rest)
			if !ok {
				break
			}
			f.addNodes(to)
			if !hidden {
				f.link(from, to, unlabel(label), how, both)
			}
			from, rest = to, after
		}
	}
	return ""
}

func (f *flowState) link(from, to []mermaidNode, label, how string, both bool) {
	for _, a := range from {
		for _, b := range to {
			e := object{"from": a.id, "to": b.id}
			if label != "" {
				e["label"] = label
			}
			if f.drawn {
				if strings.Contains(how, "=") {
					e["line"] = "thick"
				} else if strings.Contains(how, ".") {
					e["line"] = "dash"
				}
				if !strings.HasSuffix(how, ">") {
					e["plain"] = true
				}
				if both {
					e["both"] = true
				}
			}
			f.edges = append(f.edges, e)
		}
	}
}

var orRe = rx(`^\s+[oO][rR]\s+`)
var andRe = rx(`^\s+[aA][nN][dD]\s+`)

// splitWord splits on a word (" or ") outside double quotes.
func splitWord(t string, word interface{ FindString(string) string }) []string {
	var out []string
	cur, q := "", false
	for i := 0; i < len(t); {
		c, size := utf8.DecodeRuneInString(t[i:])
		if c == '"' {
			q = !q
		}
		if !q && isSpace(c) {
			if m := word.FindString(t[i:]); m != "" {
				out = append(out, cur)
				cur = ""
				i += len(m)
				continue
			}
		}
		cur += t[i : i+size]
		i += size
	}
	return append(out, cur)
}

var flowClauseRe = rx(`^([A-Za-z_]\w*(?:\.[\w-]+)*)\s*(>=|<=|!=|=|>|<|~)\s*(.*)$`)
var elseRe = rx(`^([eE][lL][sS][eE]|[dD][eE][fF][aA][uU][lL][tT]|[oO][tT][hH][eE][rR][wW][iI][sS][eE])$`)
var wholeQuoteRe = rx(`^".*"$`)

// FlowWhen turns an edge label into a condition: a list of alternatives
// ("or"), each a list of clauses that must all hold ("and"). nil for a
// default edge. `from` is the question the edge leaves, "" for none.
func FlowWhen(label, from string) []interface{} {
	t := trim(label)
	if t == "" || elseRe.MatchString(t) {
		return nil
	}
	var out []interface{}
	for _, alt := range splitWord(t, orRe) {
		var all []interface{}
		for _, c := range splitWord(alt, andRe) {
			m := flowClauseRe.FindStringSubmatch(trim(c))
			raw := trim(c)
			if m != nil {
				raw = trim(m[3])
			}
			var v interface{} = raw
			if wholeQuoteRe.MatchString(raw) {
				v = raw[1 : len(raw)-1]
			} else if numPattern.MatchString(raw) {
				v = parseNum(raw)
			}
			clause := object{"op": "=", "value": v}
			if m != nil {
				clause["path"], clause["op"] = m[1], m[2]
			} else if from != "" {
				// A bare label ("Shop", "yes") is the answer of the step it leaves.
				clause["path"] = from
			}
			all = append(all, clause)
		}
		out = append(out, all)
	}
	return out
}

// props is the graph a flow's end patches onto it.
func (f *flowState) props() object {
	source := strings.Join(f.src, "\n")
	if f.variant {
		return clean(object{"changes": f.changes, "source": source})
	}
	isStep := map[string]bool{}
	for _, n := range f.nodes {
		id := n["id"].(string)
		step := f.steps[id]
		if label, ok := n["label"].(string); step == nil && ok {
			if step = stepOf(label); step != nil {
				// A label that is the step's own line is not kept twice.
				delete(n, "label")
			}
		}
		if step != nil {
			n["preset"], n["props"] = step.preset, step.props
			isStep[id] = true
		}
	}
	into := map[string]bool{}
	for _, e := range f.edges {
		e := e.(object)
		from := e["from"].(string)
		into[e["to"].(string)] = true
		if !isStep[from] {
			from = ""
		}
		label, _ := e["label"].(string)
		if when := FlowWhen(label, from); when != nil {
			e["when"] = when
		}
	}
	o := object{"dir": f.dir, "nodes": f.nodeList(), "edges": f.edges, "source": source}
	for i, n := range f.nodes {
		if id := n["id"].(string); i == 0 || !into[id] {
			o["start"] = id
			if !into[id] {
				break
			}
		}
	}
	return clean(o)
}

// ---------- flow variants (spec/FLOWS.md, section 9) ----------
// `flow <base> as=<name>` makes a variant of a saved flow: the lines up to
// `end` say only what changes. `drop a b` takes steps out, `%% id: <step>`
// rewords one, `add new after id: <step>` puts a step in after another. The
// parser keeps them in order; FlowVariant applies them to the base's graph.
const variantBad = "flow: a variant line is drop, add or a %% step"

var variantDropRe = rx(`^drop((?:\s+\w+)+)\s*$`)
var variantAddRe = rx(`^add\s+(\w+)\s+after\s+(\w+)\s*:\s*(.*)$`)

func newVariant(id, screen string) *flowState {
	return &flowState{graph: newGraph(), id: id, screen: screen, variant: true}
}

// variantStatement reads one line of an open variant. Returns an error message or "".
func (f *flowState) variantStatement(t string) string {
	if t == "" || blankOrCommentRe.MatchString(t) {
		return ""
	}
	if strings.HasPrefix(t, "%%") {
		m := stepCommentRe.FindStringSubmatch(t)
		if m == nil {
			return ""
		}
		if err := notAStep(m[2]); err != "" {
			return err
		}
		if s := stepOf(m[2]); s != nil {
			f.changes = append(f.changes, object{"op": "step", "id": m[1], "preset": s.preset, "props": s.props})
		}
		return ""
	}
	if m := variantDropRe.FindStringSubmatch(t); m != nil {
		for _, id := range spacesRe.Split(trim(m[1]), -1) {
			f.changes = append(f.changes, object{"op": "drop", "id": id})
		}
		return ""
	}
	if m := variantAddRe.FindStringSubmatch(t); m != nil {
		if err := notAStep(m[3]); err != "" {
			return err
		}
		if s := stepOf(m[3]); s != nil {
			f.changes = append(f.changes, object{"op": "add", "id": m[1], "after": m[2], "preset": s.preset, "props": s.props})
			return ""
		}
	}
	return variantBad
}

func objects(v interface{}) []object {
	list, _ := v.([]interface{})
	var out []object
	for _, e := range list {
		if o, ok := e.(object); ok {
			out = append(out, o)
		}
	}
	return out
}

func with(o object, more object) object {
	out := object{}
	for k, v := range o {
		out[k] = v
	}
	for k, v := range more {
		out[k] = v
	}
	return out
}

func findNode(nodes []object, id interface{}) int {
	for i, n := range nodes {
		if n["id"] == id {
			return i
		}
	}
	return -1
}

// FlowVariant is a base flow's graph with a variant's changes applied, in
// order. A change that names a step the base does not have (or adds one it
// already has) is skipped, so a variant survives its base being edited. The
// base is not changed.
func FlowVariant(base object, changes []interface{}) object {
	nodes, edges := objects(base["nodes"]), objects(base["edges"])
	start := base["start"]
	for _, c := range objects(changes) {
		id := c["id"]
		at := findNode(nodes, id)
		switch {
		case c["op"] == "drop" && at >= 0:
			// Edges into the step go where it went: its default edge, else its first.
			var on interface{}
			found := false
			for _, e := range edges {
				if e["from"] == id && (on == nil || (!found && e["when"] == nil)) {
					on = e["to"]
					found = e["when"] == nil
				}
			}
			var kept []object
			for _, e := range edges {
				switch {
				case e["from"] == id:
				case e["to"] != id:
					kept = append(kept, e)
				case on != nil && on != e["from"]:
					kept = append(kept, with(e, object{"to": on}))
				}
			}
			edges = kept
			nodes = append(append([]object{}, nodes[:at]...), nodes[at+1:]...)
			if start == id {
				start = nil
				if on != nil && findNode(nodes, on) >= 0 {
					start = on
				} else if len(nodes) > 0 {
					start = nodes[0]["id"]
				}
			}
		case c["op"] == "step" && at >= 0:
			nodes = append([]object{}, nodes...)
			nodes[at] = with(nodes[at], object{"preset": c["preset"], "props": c["props"]})
		case c["op"] == "add" && at < 0:
			// The new step takes over the edges out of `after`, and `after` goes to it.
			after := findNode(nodes, c["after"])
			if after < 0 || !truthy(nodes[after]["preset"]) {
				continue
			}
			var moved []object
			for _, e := range edges {
				if e["from"] == c["after"] {
					e = with(e, object{"from": id})
				}
				moved = append(moved, e)
			}
			edges = append(moved, object{"from": c["after"], "to": id})
			added := append([]object{}, nodes[:after+1]...)
			added = append(added, object{"id": id, "preset": c["preset"], "props": c["props"]})
			nodes = append(added, nodes[after+1:]...)
		}
	}
	list := func(in []object) []interface{} {
		var out []interface{}
		for _, o := range in {
			out = append(out, o)
		}
		return out
	}
	return clean(object{"dir": base["dir"], "start": start, "nodes": list(nodes), "edges": list(edges)})
}

// ---------- flow runtime ----------
// Pure helpers the renderers share: where Next goes, the path taken, and what
// goes in the event. `g` is a flow's props (Resolve("flow", props)).

func nodeOf(g object, id string) object {
	for _, n := range objects(g["nodes"]) {
		if n["id"] == id {
			return n
		}
	}
	return nil
}

func isQuestion(n object) bool { return n != nil && truthy(n["preset"]) && n["preset"] != "page" }

func low(v interface{}) string {
	if b, ok := v.(bool); ok {
		if b {
			return "yes"
		}
		return "no"
	}
	return strings.ToLower(trim(toStr(v)))
}

func answerNum(v interface{}) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case string:
		if numPattern.MatchString(trim(x)) {
			return parseNum(trim(x)), true
		}
	}
	return 0, false
}

// clauseHolds tests one clause against the answers. `last` is the question
// answered before a step-less node, for bare labels on its edges.
func clauseHolds(c object, answers object, last string) bool {
	op, _ := c["op"].(string)
	parts := []string{last}
	if path, _ := c["path"].(string); path != "" {
		parts = strings.Split(path, ".")
	}
	v := answers[parts[0]]
	for _, k := range parts[1:] {
		switch x := v.(type) {
		case object:
			v = x[k]
		case []interface{}:
			v = nil
			for i, e := range x {
				if itoa(i) == k {
					v = e
				}
			}
			if k == "length" {
				v = float64(len(x))
			}
		default:
			v = nil
		}
	}
	if v == nil || parts[0] == "" {
		return op == "!="
	}
	want := c["value"]
	if list, ok := v.([]interface{}); ok {
		has := false
		for _, x := range list {
			has = has || low(x) == low(want)
		}
		switch op {
		case "=", "~":
			return has
		case "!=":
			return !has
		}
		v = float64(len(list))
	}
	a, okA := answerNum(v)
	b, okB := answerNum(want)
	both := okA && okB
	same := low(v) == low(want)
	if both {
		same = a == b
	}
	switch op {
	case "=":
		return same
	case "!=":
		return !same
	case "~":
		return strings.Contains(low(v), low(want))
	case ">":
		return both && a > b
	case ">=":
		return both && a >= b
	case "<":
		return both && a < b
	}
	return both && a <= b
}

// FlowTest says whether an edge's condition holds for these answers.
func FlowTest(when []interface{}, answers object, last string) bool {
	if when == nil {
		return true
	}
	for _, alt := range when {
		all := true
		clauses, _ := alt.([]interface{})
		for _, c := range objects(clauses) {
			all = all && clauseHolds(c, answers, last)
		}
		if all {
			return true
		}
	}
	return false
}

// edgeOut is where the edge taken out of `from` goes: the first labelled edge
// that holds, else the first default edge. With `guess`, a question with no
// answer yet still takes a labelled edge that earlier answers already decide,
// else the default (or its first edge), to estimate what is left.
func edgeOut(g, answers object, from, last string, guess bool) (string, bool) {
	var out, plain object
	for _, e := range objects(g["edges"]) {
		if e["from"] != from {
			continue
		}
		if out == nil {
			out = e
		}
		if when, ok := e["when"].([]interface{}); !ok {
			if plain == nil {
				plain = e
			}
		} else if FlowTest(when, answers, last) {
			to, _ := e["to"].(string)
			return to, true
		}
	}
	_, answered := answers[from]
	if plain == nil && guess && !answered && isQuestion(nodeOf(g, from)) {
		plain = out
	}
	if plain == nil {
		return "", false
	}
	to, _ := plain["to"].(string)
	return to, true
}

// FlowNext is the next step after `from`, passing through nodes with no step.
// "" means the flow ends (the review comes next).
func FlowNext(g, answers object, from string, guess bool) string {
	seen := map[string]bool{from: true}
	last := ""
	if isQuestion(nodeOf(g, from)) {
		last = from
	}
	at := from
	for {
		to, ok := edgeOut(g, answers, at, last, guess)
		n := nodeOf(g, to)
		if !ok || seen[to] || n == nil {
			return ""
		}
		if truthy(n["preset"]) {
			return to
		}
		seen[to] = true
		at = to
	}
}

// FlowFirst is the start node, or the first step after it.
func FlowFirst(g object) string {
	id, _ := g["start"].(string)
	s := nodeOf(g, id)
	if s == nil {
		return ""
	}
	if truthy(s["preset"]) {
		return id
	}
	return FlowNext(g, object{}, id, false)
}

// FlowPath is the path the answers take from the start: step ids in order. It
// stops at the first question with no answer (`open`, not in the path) or at
// the end (`open` ""). A step already on the path ends it: flows do not loop.
func FlowPath(g, answers object) (path []string, open string) {
	path = []string{}
	for at := FlowFirst(g); at != "" && !contains(path, at); at = FlowNext(g, answers, at, false) {
		if _, answered := answers[at]; !answered && isQuestion(nodeOf(g, at)) {
			return path, at
		}
		path = append(path, at)
	}
	return path, ""
}

// FlowAhead is the steps still ahead of `from` (not counting it), guessing at
// branches not answered yet. For the progress bar.
func FlowAhead(g, answers object, from string) []string {
	out := []string{}
	if from == "" {
		return out
	}
	for at := FlowNext(g, answers, from, true); at != "" && at != from && !contains(out, at); at = FlowNext(g, answers, at, true) {
		out = append(out, at)
	}
	return out
}

// FlowEvent is what a flow sends at submit: the answers of the questions on
// the path, keyed by step id, and the path itself (pages included).
func FlowEvent(g, answers object) (flow object, path []string) {
	path, _ = FlowPath(g, answers)
	flow = object{}
	for _, id := range path {
		if v, ok := answers[id]; ok && isQuestion(nodeOf(g, id)) {
			flow[id] = v
		}
	}
	return flow, path
}
