package yuilines

import "strings"

// ---------- diagram (spec/YL.md, diagram) ----------
// A Mermaid block between `diagram` and `end`, drawn static. The first
// Mermaid line says which: a flowchart (read by the flow reader, plus node
// shapes, link styles and subgraphs), a sequenceDiagram or a stateDiagram.
// Any other Mermaid type keeps only its `source`. The end gives one patch:
// { type, ...the drawing, source }.
var dgmHeaderRe = rx(`^(flowchart|graph|sequenceDiagram|stateDiagram(?:-v2)?)(?:\s|;|$)`)
var dgmOtherRe = rx(`^(classDiagram(?:-v2)?|erDiagram|journey|gantt|pie|mindmap|timeline|gitGraph|quadrantChart|requirementDiagram|C4\w+|sankey-beta|xychart-beta|block-beta)(?:\s|$)`)

type diagramState struct {
	graph      // a state diagram's
	id, screen string
	src        []string
	kind       string // "" until the header, then flow, sequence, state or other
	dir        string
	flow       *flowState
	actors     []object
	steps      []interface{}
	open       int // open loop, alt, opt ... blocks
	numbered   bool
	note       bool // inside a state diagram's note block
}

// start sets the reader up once the header is known.
func (d *diagramState) start(header string) {
	m := dgmHeaderRe.FindStringSubmatch(header)
	if m == nil {
		d.kind = "other"
		return
	}
	d.dir = strings.ToUpper(strings.TrimSuffix(chartDir(header), ";"))
	switch m[1] {
	case "flowchart", "graph":
		d.kind = "flow"
		d.flow = &flowState{graph: newGraph(), steps: map[string]*flowStep{}, drawn: true}
	case "sequenceDiagram":
		d.kind = "sequence"
	default:
		d.kind = "state"
	}
}

var seqActorRe = rx(`^(participant|actor)\s+([\w.]+)(?:\s+as\s+(.+))?$`)
var seqNumberRe = rx(`^autonumber(\s|$)`)
var seqSkipRe = rx(`^(activate|deactivate|title|box|create|destroy|link|links|properties|details)(\s|$)`)
var seqNoteRe = rx(`^(?i:Note)\s+(?i:(right of|left of|over))\s+([\w.]+)(?:\s*,\s*([\w.]+))?\s*:\s*(.*)$`)
var seqBlockRe = rx(`^(loop|alt|opt|par|critical|break|rect)(?:\s+(.*))?$`)
var seqElseRe = rx(`^(else|and|option)(?:\s+(.*))?$`)
var seqMsgRe = rx(`^([\w.]+)\s*(<<-->>|<<->>|-->>|->>|--\)|-\)|--x|-x|-->|->)\s*([+-]?)\s*([\w.]+)\s*(?::\s*(.*))?$`)
var seqStemRe = rx(`^<*-+`)

// An arrow's head by what follows its stem; a full arrow is the default.
var seqHeads = map[string]string{">": "none", ")": "async", "x": "cross"}

func (d *diagramState) actor(id, label string, person bool) {
	var a object
	for _, x := range d.actors {
		if x["id"] == id {
			a = x
		}
	}
	if a == nil {
		a = object{"id": id}
		d.actors = append(d.actors, a)
	}
	if label != "" {
		a["label"] = label
	}
	if person {
		a["actor"] = true
	}
}

func (d *diagramState) sequenceLine(t string) {
	step := func(o object, text string) {
		if text != "" {
			o["text"] = unlabel(text)
		}
		d.steps = append(d.steps, o)
	}
	if m := seqActorRe.FindStringSubmatch(t); m != nil {
		d.actor(m[2], unlabel(m[3]), m[1] == "actor")
		return
	}
	if seqNumberRe.MatchString(t) {
		d.numbered = true
		return
	}
	if seqSkipRe.MatchString(t) {
		return
	}
	if m := seqNoteRe.FindStringSubmatch(t); m != nil {
		on := []interface{}{m[2]}
		d.actor(m[2], "", false)
		if m[3] != "" {
			on = append(on, m[3])
			d.actor(m[3], "", false)
		}
		side := strings.TrimSuffix(strings.ToLower(m[1]), " of")
		d.steps = append(d.steps, object{"type": "note", "side": side, "on": on, "text": unlabel(m[4])})
		return
	}
	if m := seqBlockRe.FindStringSubmatch(t); m != nil {
		d.open++
		step(object{"type": "open", "block": m[1]}, m[2])
		return
	}
	if m := seqElseRe.FindStringSubmatch(t); m != nil {
		step(object{"type": "else"}, m[2])
		return
	}
	if m := seqMsgRe.FindStringSubmatch(t); m != nil {
		d.actor(m[1], "", false)
		d.actor(m[4], "", false)
		e := object{"type": "msg", "from": m[1], "to": m[4], "text": unlabel(m[5])}
		if strings.HasPrefix(m[2], "--") || strings.HasPrefix(m[2], "<<--") {
			e["line"] = "dash"
		}
		if head := seqHeads[m[2][len(seqStemRe.FindString(m[2])):]]; head != "" {
			e["head"] = head
		}
		if strings.HasPrefix(m[2], "<<") {
			e["both"] = true
		}
		d.steps = append(d.steps, e)
	}
}

var stateNoteEndRe = rx(`^(?i:end)\s+(?i:note)$`)
var stateNoteRe = rx(`^(?i:note)\s`)
var stateSkipRe = rx(`^(direction|classDef|class|style|click|accTitle|accDescr|hide)(\s|$)`)
var stateDirRe = rx(`^direction\s+(\w+)`)
var stateDefRe = rx(`^state\s+(?:"([^"]*)"\s+as\s+(\w+)|(\w+))\s*(<<(?:choice|fork|join)>>)?\s*(\{)?$`)
var stateEdgeRe = rx(`^(\[\*\]|\w+)\s*(<?-->)\s*(\[\*\]|\w+)\s*(?::\s*(.*))?$`)
var stateTextRe = rx(`^(\w+)\s*:\s*(.+)$`)

func (d *diagramState) state(id, shape string) object {
	n := d.node(id)
	if shape != "" {
		n["shape"] = shape
	}
	d.place(id)
	return n
}

func (d *diagramState) stateLine(t string) {
	if d.note {
		d.note = !stateNoteEndRe.MatchString(t)
		return
	}
	if stateNoteRe.MatchString(t) {
		d.note = !strings.Contains(t, ":")
		return
	}
	if stateSkipRe.MatchString(t) {
		if m := stateDirRe.FindStringSubmatch(t); m != nil {
			d.dir = strings.ToUpper(m[1])
		}
		return
	}
	if t == "}" {
		d.closeGroup()
		return
	}
	if m := stateDefRe.FindStringSubmatch(t); m != nil {
		id := m[2] + m[3]
		n := d.state(id, strings.Trim(m[4], "<>"))
		if m[1] != "" {
			n["label"] = m[1]
		}
		if m[5] != "" {
			label, _ := n["label"].(string)
			d.openGroup(&mermaidGroup{id: id, label: label})
		}
		return
	}
	if m := stateEdgeRe.FindStringSubmatch(t); m != nil {
		// [*] is the start when a transition leaves it and the end when one
		// reaches it: _start and _end, with the composite state appended inside one.
		scope := ""
		if len(d.stack) > 0 {
			scope = "_" + d.stack[len(d.stack)-1].id
		}
		from, fromShape, to, toShape := m[1], "", m[3], ""
		if from == "[*]" {
			from, fromShape = "_start"+scope, "start"
		}
		if to == "[*]" {
			to, toShape = "_end"+scope, "end"
		}
		d.state(from, fromShape)
		d.state(to, toShape)
		e := object{"from": from, "to": to}
		if m[4] != "" {
			e["label"] = unlabel(m[4])
		}
		d.edges = append(d.edges, e)
		return
	}
	if m := stateTextRe.FindStringSubmatch(t); m != nil {
		if n := d.state(m[1], ""); !truthy(n["label"]) {
			n["label"] = unlabel(m[2])
		}
	}
}

// props is what a diagram's end patches onto it.
func (d *diagramState) props() object {
	source := strings.Join(d.src, "\n")
	switch d.kind {
	case "flow":
		return clean(object{"type": "flow", "dir": d.dir, "nodes": d.flow.nodeList(), "edges": d.flow.edges, "groups": groupObjects(d.flow.groups), "source": source})
	case "sequence":
		actors := make([]interface{}, len(d.actors))
		for i, a := range d.actors {
			actors[i] = a
		}
		o := object{"type": "sequence", "actors": actors, "steps": d.steps, "source": source}
		if d.numbered {
			o["numbered"] = true
		}
		return clean(o)
	case "state":
		return clean(object{"type": "state", "dir": d.dir, "nodes": d.nodeList(), "edges": d.edges, "groups": groupObjects(d.groups), "source": source})
	}
	return object{"type": "other", "source": source}
}

// ---------- the parser's open blocks ----------
// While a flow, a diagram or a motion is open its lines are not YL. Each
// reader below takes one line of its block; `mine` false means the line is
// not the block's after all, so the caller reads it as YL.

type flowHead struct {
	id, screen string
	pre        []string // Mermaid comments before the header
}

type motionState struct {
	id, screen string
	src        []string
	chars      int
}

// A film longer than this is cut; its `end` still closes it.
const motionMaxChars = 120000

func patchOp(screen, target string, props object, line string) Operation {
	return Operation{"op": "patch", "screen": screen, "target": target, "props": props, "line": line}
}

// motionLine takes one line of an open motion: a scene header or JavaScript
// (spec/MOTION.md 0.5). A first line that is not a scene header means the head
// was the agent's own one-line ask.
func (p *Parser) motionLine(src string) (op Operation, mine bool) {
	m := p.motion
	line := strings.TrimSuffix(src, "\r")
	t := trim(line)
	if t == "end" {
		return p.motionDone(line), true
	}
	if len(m.src) == 0 {
		if t == "" {
			return nil, true
		}
		if !strings.HasPrefix(t, "===") {
			p.motion = nil
			return nil, false
		}
	}
	if n := jsLen(line); m.chars+n <= motionMaxChars {
		m.src = append(m.src, line)
		m.chars += n + 1
	}
	return nil, true
}

func (p *Parser) motionDone(line string) Operation {
	m := p.motion
	p.motion = nil
	if len(m.src) == 0 {
		return nil
	}
	return patchOp(m.screen, m.id, object{"source": strings.Join(m.src, "\n")}, line)
}

// diagramLine takes one line of an open diagram. A nested block's `end`
// (subgraph, loop, alt...) closes that block first, then the diagram.
func (p *Parser) diagramLine(src string) (op Operation, mine bool) {
	d := p.diagram
	line := strings.TrimSuffix(src, "\r")
	t := trim(line)
	if d.kind == "" {
		switch {
		case t == "" || blankOrCommentRe.MatchString(t):
		case strings.HasPrefix(t, "%%"):
			d.src = append(d.src, line)
		case !dgmHeaderRe.MatchString(t) && !dgmOtherRe.MatchString(t):
			p.diagram = nil
			return nil, false
		default:
			d.src = append(d.src, line)
			d.start(t)
		}
		return nil, true
	}
	if blockEndRe.MatchString(t) && !d.note {
		switch {
		case d.kind == "flow" && d.flow.depth > 0:
			d.src = append(d.src, line)
			d.flow.depth--
			d.flow.closeGroup()
			return nil, true
		case d.kind == "sequence" && d.open > 0:
			d.src = append(d.src, line)
			d.open--
			d.steps = append(d.steps, object{"type": "close"})
			return nil, true
		}
		return p.diagramDone(line), true
	}
	d.src = append(d.src, line)
	if t == "" {
		return nil, true
	}
	switch d.kind {
	case "flow":
		d.flow.statement(t)
	case "sequence":
		d.sequenceLine(t)
	case "state":
		d.stateLine(t)
	}
	return nil, true
}

func (p *Parser) diagramDone(line string) Operation {
	d := p.diagram
	p.diagram = nil
	if d.kind == "" {
		return nil
	}
	return patchOp(d.screen, d.id, d.props(), line)
}

// flowLine takes one line of an open flow. `end` closes a subgraph first,
// then the flow.
func (p *Parser) flowLine(src string) Operation {
	f := p.flow
	line := strings.TrimSuffix(src, "\r")
	t := trim(line)
	if blockEndRe.MatchString(t) {
		if f.depth == 0 {
			return p.flowDone(line)
		}
		f.depth--
		f.src = append(f.src, line)
		return nil
	}
	f.src = append(f.src, line)
	err := ""
	if f.variant {
		err = f.variantStatement(t)
	} else {
		err = f.statement(t)
	}
	if err != "" {
		return Operation{"op": "error", "screen": f.screen, "message": err, "line": line}
	}
	return nil
}

func (p *Parser) flowDone(line string) Operation {
	f := p.flow
	p.flow = nil
	return patchOp(f.screen, f.id, f.props(), line)
}
