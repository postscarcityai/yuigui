package yuilines

import "strings"

func isFlag(t Token) bool { return !t.Quoted && t.Parts == nil && flagRe.MatchString(t.Raw) }

func isOff(tokens []Token) bool {
	return len(tokens) == 1 && !tokens[0].Quoted && tokens[0].Raw == "off"
}

// newest is the props of the last `kind` op, or nil when there is none or it
// was `off`.
func newest(ops []Operation, kind string) map[string]interface{} {
	var now map[string]interface{}
	for _, o := range ops {
		if o["op"] != kind {
			continue
		}
		now, _ = o["props"].(map[string]interface{})
		if truthy(now["off"]) {
			now = nil
		}
	}
	return now
}

// ---------- doing (spec section 5, The working row) ----------
// `doing "Reading your calendar" 2/5`: a few words on what the agent is
// doing, and a bar when a last bare `n/m` says how far along it is. `doing
// off` puts the working word back. Words and a step only: keys and flags are
// errors.
var doingStepRe = rx(`^(\d+)/(\d+)$`)

func doingLine(screen string, tokens []Token, line string) Operation {
	bad := func(msg string) Operation {
		return Operation{"op": "error", "screen": screen, "message": "doing: " + msg, "line": line}
	}
	op := func(props map[string]interface{}) Operation {
		return Operation{"op": "doing", "screen": screen, "props": props, "line": line}
	}
	if isOff(tokens) {
		return op(map[string]interface{}{"off": true})
	}
	for _, t := range tokens {
		if t.HasKey || isFlag(t) {
			return bad("takes words and a step like 2/5, no keys or flags")
		}
	}
	props := map[string]interface{}{}
	if n := len(tokens); n > 0 && !tokens[n-1].Quoted && tokens[n-1].Parts == nil {
		if m := doingStepRe.FindStringSubmatch(tokens[n-1].Raw); m != nil {
			step, of := parseNum(m[1]), parseNum(m[2])
			if of < 1 || step > of {
				return bad("the step is n/m with n from 0 to m")
			}
			props["step"], props["of"] = step, of
			tokens = tokens[:n-1]
		}
	}
	var words []string
	for _, t := range tokens {
		if t.Text != "" {
			words = append(words, t.Text)
		}
	}
	if len(words) > 0 {
		props["text"] = strings.Join(words, " ")
	}
	if len(props) == 0 {
		return bad("needs words, a step like 2/5, or off")
	}
	return op(props)
}

// DoingOf is the working row after these ops: the newest doing's {text?,
// step?, of?}, or nil when there is none or the last one was `doing off`.
func DoingOf(ops []Operation) map[string]interface{} { return newest(ops, "doing") }

// ---------- visual (spec section 5, The visual; spec/VISUAL.md) ----------
// `visual aurora tone=mint react=voice`: a live shader behind the stage's
// chunks, or alone on it. `visual off` takes it away. Anything else (a flag,
// another key, a word that is not a look) is an error, so the line never
// draws something half right.

// VisualLooks and VisualReact are the words `visual` takes.
var VisualLooks = []string{"orb", "aurora", "waves", "grain", "bloom"}
var VisualReact = []string{"voice", "music", "mic", "off"}

func visualLine(screen string, tokens []Token, line string) Operation {
	bad := func(msg string) Operation {
		return Operation{"op": "error", "screen": screen, "message": "visual: " + msg, "line": line}
	}
	props := map[string]interface{}{}
	if isOff(tokens) {
		props["off"] = true
		tokens = nil
	}
	for _, t := range tokens {
		if t.HasKey {
			if t.Key != "tone" && t.Key != "react" {
				return bad("takes a look, tone= and react=, nothing else")
			}
			v, one := t.Value.(string)
			if !one {
				return bad(t.Key + "= takes one value")
			}
			if t.Key == "tone" && v != "accent" && !isSet(v) && !hexRe.MatchString(v) {
				return bad("tone= is accent, a theme set name or #RRGGBB")
			}
			if t.Key == "react" && !contains(VisualReact, v) {
				return bad("react= is voice, music, mic or off")
			}
			props[t.Key] = v
			continue
		}
		if isFlag(t) {
			return bad("takes no flags")
		}
		if t.Quoted || t.Parts != nil || !contains(VisualLooks, t.Raw) {
			return bad("the look is one of " + strings.Join(VisualLooks, ", "))
		}
		if props["look"] != nil {
			return bad("one look at a time")
		}
		props["look"] = t.Raw
	}
	return Operation{"op": "visual", "screen": screen, "props": props, "line": line}
}

// VisualOf is the visual after these ops: the newest visual's {look?, tone?,
// react?}, or nil when there is none or the last one was `visual off`.
func VisualOf(ops []Operation) map[string]interface{} { return newest(ops, "visual") }
