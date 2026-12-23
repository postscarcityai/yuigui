// Package yuilines reads Yui Lines (YL) v0. Spec: spec/YL.md
// Port of site/lib/yl/yl.mjs. Pure, dependency free.
package yuilines

import (
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

var PRESETS = []string{
	"timer", "ask", "choose", "pick", "slide", "form",
	"list", "table", "card", "image", "camera", "mic",
	"gallery", "video", "compare", "storyboard",
	"chart", "stat", "math", "step", "calc",
	"deck", "page", "plan", "project", "narrate",
	"timeline", "done", "now", "next",
	"sketch", "row", "after",
	"shapes", "shape",
	"diagram", "mock", "part", "motion",
	"map", "area", "pin", "route",
	"game", "flow",
	"query",
	"loop", "drums", "keys", "chords", "tuner", "metronome",
}

var GROUPS = map[string][]string{
	"deck":     {"page", "ask", "choose", "pick", "sketch", "shapes", "diagram", "mock", "map", "math", "chart", "stat", "calc"},
	"plan":     {"page", "ask", "choose", "pick", "slide", "form", "mic", "camera", "sketch", "shapes", "diagram", "mock", "map"},
	"narrate":  {"page", "compare", "image", "video", "card", "stat", "chart", "math", "storyboard", "gallery", "deck"},
	"timeline": {"done", "now", "next"},
	"sketch":   {"row", "after"},
	"shapes":   {"shape"},
	"mock":     {"part"},
	"map":      {"area", "pin", "route"},
}

var ROWS = []string{"done", "now", "next"}

// MarkAt is where a timeline's now marker sits: before the first row that is
// not done, or after the last row when all are done.
func MarkAt(rows []TimelineRow) int {
	for i, r := range rows {
		if r.Kind != "done" {
			return i
		}
	}
	return len(rows)
}

var identPattern = rx(`^[a-zA-Z_][\w-]*$`)
var numPattern = rx(`^-?\d+(\.\d+)?$`)

// ---------- tokenizer ----------

// Operation is one parsed line: the same keys as the JavaScript parser's ops.
type Operation map[string]interface{}

var itoa = strconv.Itoa

type Token struct {
	Raw     string
	Text    string
	Quoted  bool
	Parts   []string // nil when there is no "|"
	HasKey  bool
	Key     string
	Value   interface{} // string, or []string when it has "|"
	VQuoted []bool
}

func tokenize(line string) []Token {
	rs := []rune(line)
	var tokens []Token
	i := 0
	n := len(rs)

	for i < n {
		for i < n && isSpace(rs[i]) {
			i++
		}
		if i >= n {
			break
		}
		if rs[i] == '#' && (i+1 >= n || isSpace(rs[i+1])) {
			break
		}
		start := i
		segs := []string{""}
		segQ := []bool{false}
		anyQuote := false
		wholeQuoted := rs[i] == '"'
		eqAt := -1 // index into segs[0] where "=" appeared, outside quotes
		for i < n && !isSpace(rs[i]) {
			c := rs[i]
			if c == '"' {
				anyQuote = true
				segQ[len(segQ)-1] = true
				i++
				for i < n && rs[i] != '"' {
					if rs[i] == '\\' && i+1 < n {
						segs[len(segs)-1] += string(rs[i+1])
						i += 2
						continue
					}
					segs[len(segs)-1] += string(rs[i])
					i++
				}
				i++ // closing quote (or EOL for unterminated)
				if i < n && !isSpace(rs[i]) {
					wholeQuoted = false
				}
				continue
			}
			if c == '|' {
				segs = append(segs, "")
				segQ = append(segQ, false)
				wholeQuoted = false
				i++
				continue
			}
			if c == '=' && eqAt < 0 && !anyQuote && len(segs) == 1 && identPattern.MatchString(segs[0]) {
				eqAt = len(segs[0])
			}
			segs[len(segs)-1] += string(c)
			i++
		}
		raw := string(rs[start:min(i, n)]) // i is past the end after an unclosed quote
		text := strings.Join(segs, "|")
		t := Token{
			Raw:    raw,
			Text:   text,
			Quoted: wholeQuoted && len(segs) == 1,
		}
		if len(segs) > 1 {
			t.Parts = segs
		}
		if eqAt >= 0 {
			t.HasKey = true
			t.Key = segs[0][:eqAt]
			first := segs[0][eqAt+1:]
			t.Value = first
			if len(segs) > 1 {
				t.Value = append([]string{first}, segs[1:]...)
			}
			t.VQuoted = segQ
			t.Parts = nil
		}
		tokens = append(tokens, t)
	}
	return tokens
}

// ---------- value helpers ----------

func coerce(v string) interface{} {
	if numPattern.MatchString(v) {
		f, _ := strconv.ParseFloat(v, 64)
		return f
	}
	if v == "on" || v == "true" {
		return true
	}
	if v == "off" || v == "false" {
		return false
	}
	return v
}

var secondsRe = rx(`^(\d+)(?::(\d{1,2}))?(\.\d+)?([smh]?)$`)

func seconds(s string) (float64, bool) {
	m := secondsRe.FindStringSubmatch(s)
	if m == nil {
		return 0, false
	}
	if m[2] != "" {
		m1, _ := strconv.ParseFloat(m[1], 64)
		m2, _ := strconv.ParseFloat(m[2], 64)
		return m1*60 + m2, true
	}
	v, _ := strconv.ParseFloat(m[1]+m[3], 64)
	switch m[4] {
	case "m":
		return v * 60, true
	case "h":
		return v * 3600, true
	default:
		return v, true
	}
}

// TEXT_KEYS: values never typed.
var textKeys = map[string]bool{"answer": true}

var flagRe = rx(`^\+[a-zA-Z][\w-]*$`)

func split(tokens []Token) (map[string]interface{}, map[string]bool, []Token) {
	kv := map[string]interface{}{}
	flags := map[string]bool{}
	var pos []Token
	for _, t := range tokens {
		if t.Key == "__proto__" {
			continue // JavaScript never makes this a prop
		}
		if t.HasKey {
			if textKeys[t.Key] {
				if arr, ok := t.Value.([]string); ok {
					vals := make([]interface{}, len(arr))
					for i, v := range arr {
						vals[i] = v
					}
					kv[t.Key] = vals
				} else {
					kv[t.Key] = t.Value
				}
			} else {
				kv[t.Key] = coerceKeyed(t)
			}
		} else if !t.Quoted && t.Parts == nil && flagRe.MatchString(t.Raw) {
			flags[t.Raw[1:]] = true
		} else {
			pos = append(pos, t)
		}
	}
	return kv, flags, pos
}

func coerceKeyed(t Token) interface{} {
	if arr, ok := t.Value.([]string); ok {
		out := make([]interface{}, len(arr))
		for i, v := range arr {
			if i < len(t.VQuoted) && t.VQuoted[i] {
				out[i] = v
			} else {
				out[i] = coerce(v)
			}
		}
		return out
	}
	str, _ := t.Value.(string)
	if len(t.VQuoted) > 0 && t.VQuoted[0] {
		return str
	}
	return coerce(str)
}

func joinText(toks []Token) string {
	parts := make([]string, len(toks))
	for i, t := range toks {
		parts[i] = t.Text
	}
	return strings.Join(parts, " ")
}

var urlRe = rx(`^(https?://|/|data:)`)

func isURL(s string) bool { return urlRe.MatchString(s) }

type mediaItem struct {
	src     string
	caption string
}

func mediaToken(t Token) *mediaItem {
	segs := t.Parts
	if segs == nil {
		segs = []string{t.Text}
	}
	if !isURL(segs[0]) {
		return nil
	}
	i := strings.IndexByte(segs[0], '|')
	if i > 0 {
		return &mediaItem{src: segs[0][:i], caption: segs[0][i+1:]}
	}
	cap := ""
	if len(segs) > 1 {
		cap = strings.Join(segs[1:], "|")
	}
	return &mediaItem{src: segs[0], caption: cap}
}

func mediaSet(pos []Token, itemsKey, capsKey string) map[string]interface{} {
	o := map[string]interface{}{}
	var items []interface{}
	var caps []interface{}
	var title []Token
	anyCap := false
	for _, t := range pos {
		if m := mediaToken(t); m != nil {
			items = append(items, m.src)
			caps = append(caps, m.caption)
			if m.caption != "" {
				anyCap = true
			}
		} else {
			title = append(title, t)
		}
	}
	if len(title) > 0 {
		o["title"] = joinText(title)
	}
	if len(items) > 0 {
		o[itemsKey] = items
	}
	if anyCap {
		o[capsKey] = caps
	}
	return o
}

func clean(o map[string]interface{}) map[string]interface{} {
	for k, v := range o {
		if v == nil {
			delete(o, k)
			continue
		}
		if arr, ok := v.([]interface{}); ok && len(arr) == 0 {
			delete(o, k)
		}
	}
	return o
}

// ---------- presets ----------

var timespecRe = rx(`^(\d+(?::\d{1,2})?(?:\.\d+)?[smh]?)(?:/(\d+(?::\d{1,2})?(?:\.\d+)?[smh]?))?(?:x(\d+))?$`)

func pTimer(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var rest []Token
	haveWork := false
	for _, t := range pos {
		if !haveWork && !t.Quoted {
			if m := timespecRe.FindStringSubmatch(t.Text); m != nil {
				if w, ok := seconds(m[1]); ok {
					o["work"] = w
					haveWork = true
					if m[2] != "" {
						if r, ok := seconds(m[2]); ok {
							o["rest"] = r
						}
					}
					if m[3] != "" {
						n, _ := strconv.ParseFloat(m[3], 64)
						o["rounds"] = n
					}
					continue
				}
			}
		}
		rest = append(rest, t)
	}
	if len(rest) > 0 {
		o["label"] = joinText(rest)
	}
	return o
}

func pAsk(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var q []Token
	for _, t := range pos {
		if o["options"] == nil && t.Parts != nil {
			opts := make([]interface{}, len(t.Parts))
			for i, s := range t.Parts {
				opts[i] = s
			}
			o["options"] = opts
		} else {
			q = append(q, t)
		}
	}
	if o["options"] == nil {
		k := len(q)
		for k > 1 && q[k-1].Quoted {
			k--
		}
		if len(q)-k >= 2 {
			var opts []interface{}
			for _, t := range q[k:] {
				opts = append(opts, t.Text)
			}
			o["options"] = opts
			q = q[:k]
		}
	}
	if len(q) > 0 {
		o["q"] = joinText(q)
	}
	return o
}

var rangeRe = rx(`^(-?\d+(?:\.\d+)?)-(-?\d+(?:\.\d+)?)$`)

func pSlide(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var label []Token
	haveMin := false
	for _, t := range pos {
		if !haveMin && !t.Quoted {
			if m := rangeRe.FindStringSubmatch(t.Text); m != nil {
				minv, _ := strconv.ParseFloat(m[1], 64)
				maxv, _ := strconv.ParseFloat(m[2], 64)
				o["min"] = minv
				o["max"] = maxv
				haveMin = true
				continue
			}
		}
		if len(t.Parts) == 2 && !truthy(o["lo"]) {
			o["lo"] = t.Parts[0]
			o["hi"] = t.Parts[1]
			continue
		}
		label = append(label, t)
	}
	if len(label) > 0 {
		o["label"] = joinText(label)
	}
	return o
}

var fieldRe = rx(`^(?:"((?:[^"\\]|\\.)*)"|([a-zA-Z_][\w-]*))(?::(.+?))?(!)?$`)
var escRe = rx(`\\(.)`)

var slugRe = rx(`[^a-z0-9]+`)

func slug(s, dash string) string {
	return strings.Trim(slugRe.ReplaceAllString(strings.ToLower(s), dash), dash)
}

func field(t Token) map[string]interface{} {
	if t.Quoted { // a quoted token alone is the form title
		return nil
	}
	m := fieldRe.FindStringSubmatch(t.Raw)
	if m == nil {
		return nil
	}
	quoted, hasLabel := group(fieldRe, t.Raw, 1)
	label := escRe.ReplaceAllString(quoted, "$1")
	key, typ := m[2], m[3]
	if typ == "" && hasLabel {
		return nil // "Title" without a type
	}
	if key == "" {
		key = slug(label, "_")
	}
	f := map[string]interface{}{"key": key}
	if label != "" {
		f["label"] = label
	}
	if typ != "" {
		if r := rangeRe.FindStringSubmatch(typ); r != nil {
			f["type"], f["min"], f["max"] = "range", parseNum(r[1]), parseNum(r[2])
		} else if strings.Contains(typ, "|") {
			f["type"] = "choice"
			var opts []interface{}
			for _, o := range strings.Split(typ, "|") {
				opts = append(opts, strings.TrimSuffix(strings.TrimPrefix(o, `"`), `"`))
			}
			f["options"] = opts
		} else {
			f["type"] = typ
		}
	}
	if m[4] != "" {
		f["required"] = true
	}
	return f
}

func pForm(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var fields []interface{}
	var title []Token
	for _, t := range pos {
		if f := field(t); f != nil {
			fields = append(fields, f)
		} else {
			title = append(title, t)
		}
	}
	o["fields"] = fields
	if len(title) > 0 {
		o["title"] = joinText(title)
	}
	return o
}

func pList(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var items []interface{}
	titleSet := false
	for _, t := range pos {
		if !titleSet && len(items) == 0 && !t.Quoted && t.Parts == nil {
			o["title"] = t.Text
			titleSet = true
			continue
		}
		if t.Parts != nil {
			for _, p := range t.Parts {
				items = append(items, p)
			}
		} else {
			items = append(items, t.Text)
		}
	}
	o["items"] = items
	return o
}

func pTable(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var rows []interface{}
	nameSet := false
	var cols []interface{}
	for _, t := range pos {
		if !nameSet && cols == nil && t.Parts == nil && !t.Quoted {
			o["name"] = t.Text
			nameSet = true
			continue
		}
		var cells []string
		if t.Parts != nil {
			cells = t.Parts
		} else if strings.Contains(t.Text, "|") {
			cells = strings.Split(t.Text, "|")
		} else {
			cells = []string{t.Text}
		}
		if cols == nil {
			cols = make([]interface{}, len(cells))
			for i, c := range cells {
				cols[i] = c
			}
		} else {
			row := make([]interface{}, len(cells))
			for i, c := range cells {
				row[i] = coerce(c)
			}
			rows = append(rows, row)
		}
	}
	if cols != nil {
		o["cols"] = cols
	}
	o["rows"] = rows
	return o
}

func pCard(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	if len(pos) > 0 {
		o["title"] = pos[0].Text
	}
	if len(pos) > 1 {
		o["body"] = joinText(pos[1:])
	}
	return o
}

func pImage(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var cap []Token
	srcSet := false
	for _, t := range pos {
		if !srcSet && isURL(t.Text) {
			o["src"] = t.Text
			srcSet = true
		} else {
			cap = append(cap, t)
		}
	}
	if len(cap) > 0 {
		if srcSet {
			o["caption"] = joinText(cap)
		} else {
			o["prompt"] = joinText(cap)
		}
	}
	return o
}

func pCamera(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var q []Token
	for _, t := range pos {
		if !t.Quoted && (t.Text == "front" || t.Text == "back") {
			o["facing"] = t.Text
		} else {
			q = append(q, t)
		}
	}
	if len(q) > 0 {
		o["prompt"] = joinText(q)
	}
	return o
}

func pMic(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	if len(pos) > 0 {
		o["prompt"] = joinText(pos)
	}
	return o
}

func pSay(pos []Token) map[string]interface{} {
	return map[string]interface{}{"text": joinText(pos)}
}

var chartTypes = []string{"line", "bar", "area", "scatter", "pie", "donut"}
var queryViews = []string{"table", "list", "chart", "stat", "send"}

func bareToken(t *Token) bool {
	return t != nil && !t.Quoted && t.Parts == nil
}

func pQuery(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var rest []Token
	tableSet := false
	for i := 0; i < len(pos); i++ {
		t := pos[i]
		if !tableSet && bareToken(&t) {
			o["table"] = t.Text
			tableSet = true
			continue
		}
		var next *Token
		if i+1 < len(pos) {
			next = &pos[i+1]
		}
		if bareToken(&t) && t.Text == "as" && bareToken(next) && contains(queryViews, next.Text) {
			o["as"] = next.Text
			i++
			if next.Text == "chart" {
				var next2 *Token
				if i+1 < len(pos) {
					next2 = &pos[i+1]
				}
				if bareToken(next2) && contains(chartTypes, next2.Text) {
					o["type"] = next2.Text
					i++
				}
			}
			continue
		}
		rest = append(rest, t)
	}
	if len(rest) > 0 {
		o["title"] = joinText(rest)
	}
	return o
}

func pTheme(pos []Token) map[string]interface{} {
	if len(pos) > 0 {
		return map[string]interface{}{"name": joinText(pos)}
	}
	return map[string]interface{}{}
}

func pGallery(pos []Token) map[string]interface{} { return mediaSet(pos, "items", "caps") }
func pVideo(pos []Token) map[string]interface{}   { return pImage(pos) }

func pCompare(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var title []Token
	beforeSet, afterSet := false, false
	for _, t := range pos {
		if !afterSet && t.Parts == nil && isURL(t.Text) {
			if !beforeSet {
				o["before"] = t.Text
				beforeSet = true
			} else {
				o["after"] = t.Text
				afterSet = true
			}
		} else {
			title = append(title, t)
		}
	}
	if len(title) > 0 {
		o["title"] = joinText(title)
	}
	return o
}

func pStoryboard(pos []Token) map[string]interface{} { return mediaSet(pos, "frames", "notes") }

func pChart(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var title []Token
	typeSet := false
	for _, t := range pos {
		if !typeSet && !t.Quoted && t.Parts == nil && contains(chartTypes, t.Text) {
			o["type"] = t.Text
			typeSet = true
		} else {
			title = append(title, t)
		}
	}
	if len(title) > 0 {
		o["title"] = joinText(title)
	}
	return o
}

var qtyRe = rx(`^([$€£¥])?(-?\d+(?:\.\d+)?(?:[eE]-?\d+)?)\s*([^\d\s.,+\-|=][^\s]*)?$`)

type qtyResult struct {
	value float64
	unit  string
}

func quantity(s string) *qtyResult {
	m := qtyRe.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	if m[1] != "" && m[3] != "" {
		return nil
	}
	v, _ := strconv.ParseFloat(m[2], 64)
	q := &qtyResult{value: v}
	if m[1] != "" {
		q.unit = m[1]
	} else if m[3] != "" {
		q.unit = m[3]
	}
	return q
}

func pStat(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var label []Token
	valueSet := false
	for _, t := range pos {
		if !valueSet && !t.Quoted && t.Parts == nil {
			if q := quantity(t.Text); q != nil {
				o["value"] = q.value
				if q.unit != "" {
					o["unit"] = q.unit
				}
				valueSet = true
				continue
			}
		}
		label = append(label, t)
	}
	if !valueSet && len(label) > 0 {
		o["value"] = label[0].Text
		label = label[1:]
	}
	if len(label) > 0 {
		o["label"] = joinText(label)
	}
	return o
}

func pStep(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var text []Token
	imgSet := false
	for _, t := range pos {
		if !imgSet && t.Parts == nil && isURL(t.Text) {
			o["img"] = t.Text
			imgSet = true
		} else {
			text = append(text, t)
		}
	}
	if len(text) > 0 {
		o["text"] = joinText(text)
	}
	return o
}

func pCalc(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	if len(pos) > 0 {
		o["title"] = joinText(pos)
	}
	return o
}

func pPage(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var text []Token
	imgSet := false
	for _, t := range pos {
		if !imgSet && t.Parts == nil && isURL(t.Text) {
			o["img"] = t.Text
			imgSet = true
		} else {
			text = append(text, t)
		}
	}
	if len(text) > 0 {
		o["title"] = text[0].Text
	}
	if len(text) > 1 {
		o["body"] = joinText(text[1:])
	}
	return o
}

var httpsRe = rx(`^https://`)

func pDone(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var text []Token
	urlSet := false
	for _, t := range pos {
		if !urlSet && t.Parts == nil && !t.Quoted && httpsRe.MatchString(t.Text) {
			o["url"] = t.Text
			urlSet = true
		} else {
			text = append(text, t)
		}
	}
	if len(text) > 0 {
		o["text"] = joinText(text)
	}
	return o
}

func pRow(pos []Token) map[string]interface{} {
	if len(pos) > 0 {
		return map[string]interface{}{"text": joinText(pos)}
	}
	return map[string]interface{}{}
}

func pAfter(pos []Token) map[string]interface{} {
	if len(pos) > 0 {
		return map[string]interface{}{"label": joinText(pos)}
	}
	return map[string]interface{}{}
}

var gameWordRe = rx(`^[a-zA-Z][a-zA-Z0-9_-]*$`)

// firstWord reads presets whose first bare word that passes `re` is one prop
// and whose other text is another: shape, part, game, pin.
func firstWord(pos []Token, re *regexp.Regexp, wordKey, textKey string) map[string]interface{} {
	o := map[string]interface{}{}
	var text []Token
	for _, t := range pos {
		if o[wordKey] == nil && t.Parts == nil && !t.Quoted && re.MatchString(t.Text) {
			o[wordKey] = t.Text
		} else {
			text = append(text, t)
		}
	}
	if len(text) > 0 {
		o[textKey] = joinText(text)
	}
	return o
}

func pShape(pos []Token) map[string]interface{} { return firstWord(pos, gameWordRe, "kind", "label") }
func pPart(pos []Token) map[string]interface{}  { return firstWord(pos, gameWordRe, "kind", "text") }
func pGame(pos []Token) map[string]interface{}  { return firstWord(pos, gameWordRe, "kind", "title") }
func pPin(pos []Token) map[string]interface{}   { return firstWord(pos, latLonRe, "at", "label") }

// A country code (ISO 3166 alpha-2 or alpha-3) and a lat,lon place.
var isoRe = rx(`^[A-Z]{2,3}$`)
var latLonRe = rx(`^-?\d+(\.\d+)?,-?\d+(\.\d+)?$`)

func every(parts []string, re *regexp.Regexp) bool {
	for _, p := range parts {
		if !re.MatchString(p) {
			return false
		}
	}
	return len(parts) > 0
}

func anyList(parts []string) []interface{} {
	out := make([]interface{}, len(parts))
	for i, p := range parts {
		out[i] = p
	}
	return out
}

// area [label...] [CN|MN|RU] [pts=lat,lon|...]: bare two or three capital
// letters, or options that all are, are country codes; options that are all
// lat,lon points are a drawn outline. The rest is the label.
func pArea(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var codes []interface{}
	var text []Token
	for _, t := range pos {
		switch {
		case !t.Quoted && t.Parts == nil && isoRe.MatchString(t.Text):
			codes = append(codes, t.Text)
		case !t.Quoted && every(t.Parts, isoRe):
			codes = append(codes, anyList(t.Parts)...)
		case o["pts"] == nil && !t.Quoted && every(t.Parts, latLonRe):
			o["pts"] = anyList(t.Parts)
		default:
			text = append(text, t)
		}
	}
	if len(codes) > 0 {
		o["codes"] = codes
	}
	if len(text) > 0 {
		o["label"] = joinText(text)
	}
	return o
}

// route [label...] [a|b|c]: the first options are its stops, each a lat,lon
// or a pin's id.
func pRoute(pos []Token) map[string]interface{} {
	o := map[string]interface{}{}
	var text []Token
	for _, t := range pos {
		if o["pts"] == nil && t.Parts != nil {
			o["pts"] = anyList(t.Parts)
		} else {
			text = append(text, t)
		}
	}
	if len(text) > 0 {
		o["label"] = joinText(text)
	}
	return o
}

// Music (spec/MUSIC.md). Each takes its special positionals wherever they
// sit; the rest of the positional text is the title.
type musicSpec struct {
	prop string
	re   *regexp.Regexp
}

var bpmSpec = musicSpec{"bpm", rx(`^(\d+(?:\.\d+)?)(?:[bB][pP][mM])?$`)}
var gridSpec = musicSpec{"grid", rx(`^[1-4][xX][1-4]$`)}
var keySpec = musicSpec{"key", rx(`^[A-G][#b]?m?$`)}
var scaleSpec = musicSpec{"scale", rx(`^(major|minor|pentatonic|blues|dorian|mixolydian|chromatic)$`)}
var progSpec = musicSpec{"prog", rx(`^[b#]?[ivIV]+[a-z0-9+]*(?:-[b#]?[ivIV]+[a-z0-9+]*)+$`)}
var instrumentSpec = musicSpec{"instrument", rx(`^(guitar|ukulele|bass|chromatic)$`)}

// The first bare token that passes a still-empty prop's test fills it.
func music(specs ...musicSpec) func([]Token) map[string]interface{} {
	return func(pos []Token) map[string]interface{} {
		o := map[string]interface{}{}
		var text []Token
	next:
		for _, t := range pos {
			if !t.Quoted && t.Parts == nil {
				for _, s := range specs {
					if m := s.re.FindStringSubmatch(t.Text); m != nil && o[s.prop] == nil {
						if s.prop == "bpm" {
							o["bpm"] = parseNum(m[1])
						} else {
							o[s.prop] = t.Text
						}
						continue next
					}
				}
			}
			text = append(text, t)
		}
		if len(text) > 0 {
			o["title"] = joinText(text)
		}
		return o
	}
}

// chords [KEY] [I-V-vi-IV | C|G|Am|F] [title...]
func pChords(pos []Token) map[string]interface{} {
	var chords []interface{}
	var rest []Token
	for _, t := range pos {
		if t.Parts != nil && chords == nil {
			chords = anyList(t.Parts)
		} else {
			rest = append(rest, t)
		}
	}
	o := music(keySpec, progSpec)(rest)
	if chords != nil {
		o["chords"] = chords
	}
	return o
}

func presetArgFn(preset string) func([]Token) map[string]interface{} {
	switch preset {
	case "timer":
		return pTimer
	case "ask", "choose", "pick":
		return pAsk
	case "slide":
		return pSlide
	case "form":
		return pForm
	case "list":
		return pList
	case "table":
		return pTable
	case "card", "project":
		return pCard
	case "image":
		return pImage
	case "camera":
		return pCamera
	case "mic":
		return pMic
	case "say":
		return pSay
	case "query":
		return pQuery
	case "theme":
		return pTheme
	case "gallery":
		return pGallery
	case "video":
		return pVideo
	case "compare":
		return pCompare
	case "storyboard":
		return pStoryboard
	case "chart":
		return pChart
	case "stat":
		return pStat
	case "step":
		return pStep
	case "calc", "deck", "plan", "flow", "narrate", "timeline", "shapes", "diagram", "motion", "mock", "map":
		return pCalc
	case "page":
		return pPage
	case "done", "now", "next":
		return pDone
	case "sketch":
		return pCalc
	case "row":
		return pRow
	case "after":
		return pAfter
	case "shape":
		return pShape
	case "game":
		return pGame
	case "part":
		return pPart
	case "area":
		return pArea
	case "pin":
		return pPin
	case "route":
		return pRoute
	case "loop", "metronome":
		return music(bpmSpec)
	case "drums":
		return music(gridSpec)
	case "keys":
		return music(keySpec, scaleSpec)
	case "chords":
		return pChords
	case "tuner":
		return music(instrumentSpec)
	}
	return nil
}

// ---------- normalize ----------

var listProps = map[string][]string{
	"gallery":    {"items", "caps"},
	"storyboard": {"frames", "notes"},
	"compare":    {"notes", "labels"},
	"chart":      {"names", "color"},
	"table":      {"units"},
	"query":      {"where", "sort", "cols", "y", "sum", "avg", "min", "max", "names", "color"},
	"page":       {"points"},
	"project":    {"facts", "next"},
	"pick":       {"answer"},
	"game":       {"items"},
	"shape":      {"pts"},
	"part":       {"items"},
	"area":       {"codes", "pts"},
	"route":      {"pts"},
	"loop":       {"rows", "p"},
	"drums":      {"pads"},
	"chords":     {"chords"},
	"tuner":      {"strings"},
}

func asList(v interface{}) []interface{} {
	switch x := v.(type) {
	case []string:
		out := make([]interface{}, len(x))
		for i, e := range x {
			out[i] = e
		}
		return out
	case []interface{}:
		out := make([]interface{}, len(x))
		for i, e := range x {
			if s, ok := e.(string); ok {
				out[i] = s
			} else {
				out[i] = toStr(e)
			}
		}
		return out
	case string:
		parts := strings.Split(x, "|")
		out := make([]interface{}, len(parts))
		for i, p := range parts {
			out[i] = p
		}
		return out
	default:
		return []interface{}{toStr(v)}
	}
}

var pmRe = rx(`^(-?\d+(?:\.\d+)?)(?:±|\+-)(\d+(?:\.\d+)?)$`)

func chartSeries(o map[string]interface{}) {
	if x, ok := o["x"]; ok {
		if _, isArr := x.([]interface{}); !isArr {
			o["x"] = []interface{}{x}
		}
	}
	yRe := rx(`^(y|err)(\d*)$`)
	keys := make([]string, 0, len(o))
	for k := range o {
		keys = append(keys, k)
	}
	for _, k := range keys {
		m := yRe.FindStringSubmatch(k)
		if m == nil {
			continue
		}
		var list []interface{}
		if arr, ok := o[k].([]interface{}); ok {
			list = arr
		} else {
			list = []interface{}{o[k]}
		}
		if m[1] == "err" {
			o[k] = list
			continue
		}
		var errs []interface{}
		anyErr := false
		newList := make([]interface{}, len(list))
		for i, v := range list {
			if s, ok := v.(string); ok {
				if pm := pmRe.FindStringSubmatch(s); pm != nil {
					e, _ := strconv.ParseFloat(pm[2], 64)
					errs = append(errs, e)
					if e != 0 {
						anyErr = true
					}
					nv, _ := strconv.ParseFloat(pm[1], 64)
					newList[i] = nv
					continue
				}
			}
			errs = append(errs, float64(0))
			newList[i] = v
		}
		o[k] = newList
		ek := "err" + m[2]
		if anyErr {
			if _, exists := o[ek]; !exists {
				o[ek] = errs
			}
		}
	}
}

func boxes(v interface{}) []interface{} {
	var raw []string
	switch x := v.(type) {
	case []interface{}:
		for _, e := range x {
			raw = append(raw, toStr(e))
		}
	default:
		raw = strings.Split(toStr(v), "|")
	}
	var out []interface{}
	for _, b := range raw {
		parts := strings.Split(b, ",")
		if len(parts) != 4 {
			continue
		}
		ok := true
		nums := make([]interface{}, 4)
		for i, p := range parts {
			p = trim(p)
			if !numPattern.MatchString(p) {
				ok = false
				break
			}
			f, _ := strconv.ParseFloat(p, 64)
			nums[i] = f
		}
		if ok {
			out = append(out, nums)
		}
	}
	return out
}

func cellList(v interface{}) []interface{} {
	var raw []interface{}
	if arr, ok := v.([]interface{}); ok {
		raw = arr
	} else {
		raw = []interface{}{v}
	}
	var out []interface{}
	for _, c := range raw {
		switch x := c.(type) {
		case float64:
			out = append(out, x)
		case string:
			if numPattern.MatchString(x) {
				f, _ := strconv.ParseFloat(x, 64)
				out = append(out, f)
			}
		}
	}
	return out
}

var calcPropsSet = map[string]bool{"title": true, "f": true, "plot": true, "unit": true, "digits": true}
var varRangeRe = rx(`^(-?\d+(?:\.\d+)?)-(-?\d+(?:\.\d+)?)(?:@(-?\d+(?:\.\d+)?))?\s*([^\d\s][^\s]*)?$`)

func calcVar(v interface{}) map[string]interface{} {
	if f, ok := v.(float64); ok {
		return map[string]interface{}{"value": f}
	}
	s, ok := v.(string)
	if !ok {
		return nil
	}
	s = trim(s)
	if r := varRangeRe.FindStringSubmatch(s); r != nil {
		minv, _ := strconv.ParseFloat(r[1], 64)
		maxv, _ := strconv.ParseFloat(r[2], 64)
		o := map[string]interface{}{"min": minv, "max": maxv}
		if r[3] != "" {
			val, _ := strconv.ParseFloat(r[3], 64)
			o["value"] = val
		} else {
			o["value"] = (minv + maxv) / 2
		}
		if r[4] != "" {
			o["unit"] = r[4]
		}
		return o
	}
	if q := quantity(s); q != nil {
		o := map[string]interface{}{"value": q.value}
		if q.unit != "" {
			o["unit"] = q.unit
		}
		return o
	}
	return nil
}

func normalizeOp(preset string, o map[string]interface{}) map[string]interface{} {
	for _, k := range listProps[preset] {
		if v, ok := o[k]; ok && v != true {
			o[k] = asList(v)
		}
	}
	if preset == "compare" {
		if v, ok := o["hl"]; ok {
			o["hl"] = boxes(v)
		}
	}
	if preset == "game" {
		for _, k := range []string{"x", "o"} {
			if v, ok := o[k]; ok {
				o[k] = cellList(v)
			}
		}
	}
	if v, ok := o["prog"]; ok && preset == "chords" && v != true {
		// prog=I-V-vi-IV and prog=I|V|vi|IV are the same list.
		var prog []interface{}
		for _, c := range asList(v) {
			for _, part := range strings.Split(c.(string), "-") {
				if part != "" {
					prog = append(prog, part)
				}
			}
		}
		o["prog"] = prog
	}
	if preset == "chart" {
		chartSeries(o)
	}
	if preset == "stat" {
		if v, ok := o["spark"]; ok {
			if _, isArr := v.([]interface{}); !isArr {
				o["spark"] = []interface{}{v}
			}
		}
	}
	if preset == "step" {
		if v, ok := o["time"]; ok {
			if s, ok := v.(string); ok {
				if sec, ok := seconds(s); ok {
					o["time"] = sec
				}
			}
		}
	}
	if preset == "calc" {
		for k, v := range o {
			if calcPropsSet[k] {
				continue
			}
			if cv := calcVar(v); cv != nil {
				o[k] = cv
			}
		}
	}
	return o
}

// ---------- math/step raw args ----------

var mathPropRe = rx(`^(caption|size)=("(?:[^"\\]|\\.)*"|\S*)(?:\s+|$)`)

var oneQuoteRe = rx(`^"[^"]*"$`)

func mathArgs(rest string) map[string]interface{} {
	o := map[string]interface{}{}
	r := trim(rest)
	for {
		m := mathPropRe.FindStringSubmatch(r)
		if m == nil {
			break
		}
		val := m[2]
		if strings.HasPrefix(val, `"`) {
			// The quotes, or whatever ends a string that never closed.
			_, size := utf8.DecodeLastRuneInString(val)
			val = escRe.ReplaceAllString(val[1:max(1, len(val)-size)], "$1")
		}
		o[m[1]] = val
		r = r[len(m[0]):]
	}
	r = trim(r)
	if oneQuoteRe.MatchString(r) {
		r = r[1 : len(r)-1]
	}
	if r != "" {
		o["tex"] = r
	}
	return o
}

var dollarRe = rx(`(^|\s)\$(\s|$)`)

func stepArgs(rest string) map[string]interface{} {
	loc := dollarRe.FindStringIndex(rest)
	head := rest
	if loc != nil {
		head = rest[:loc[0]]
	}
	o := parseArgs("step", tokenize(head))
	if loc != nil {
		tex := trim(rest[loc[1]:])
		if tex != "" {
			o["tex"] = tex
		}
	}
	return o
}

var rawPresets = map[string]bool{"math": true, "step": true}

// ---------- Parser ----------

type groupEntry struct {
	id     string
	preset string
	screen string
}

// Parser is stateful: it remembers the focused screen and which preset each id
// belongs to, so "~hiit rounds=10" knows to read its args as a timer.
type Parser struct {
	screen string
	ids    map[string]string
	auto   int
	open   []groupEntry
	// Blocks whose lines are not YL, while one is open (diagram.go).
	flowHead *flowHead
	flow     *flowState
	diagram  *diagramState
	motion   *motionState
}

// NewParser starts a parser. `known` is the ids that last from earlier replies
// (spec section 5, Ids that last), id -> preset; nil means none.
func NewParser(known map[string]string) *Parser {
	ids := map[string]string{}
	for k, v := range known {
		ids[k] = v
	}
	return &Parser{screen: "1", ids: ids}
}

func parseArgs(preset string, tokens []Token) map[string]interface{} {
	kv, flags, pos := split(tokens)
	var base map[string]interface{}
	if fn := presetArgFn(preset); fn != nil {
		base = fn(pos)
	} else {
		base = map[string]interface{}{}
	}
	merged := map[string]interface{}{}
	for k, v := range base {
		merged[k] = v
	}
	for k := range flags {
		merged[k] = true
	}
	for k, v := range kv {
		merged[k] = v
	}
	return clean(normalizeOp(preset, merged))
}

func rawArgs(preset, rest string) map[string]interface{} {
	if preset == "math" {
		return mathArgs(rest)
	}
	return stepArgs(rest)
}

// group(): bookkeeping for one parsed op.
func (p *Parser) group(op Operation) Operation {
	if op == nil {
		return op
	}
	opv, _ := op["op"].(string)
	if opv == "error" || opv == "theme" || opv == "menu" || opv == "table" || opv == "put" || opv == "doing" || opv == "visual" {
		return op
	}
	if opv == "close" {
		p.open = nil
		return op
	}
	if opv == "end" {
		if len(p.open) == 0 {
			return Operation{"op": "error", "screen": op["screen"], "message": "end: no open deck, plan, narrate, timeline or sketch", "line": op["line"]}
		}
		g := p.open[len(p.open)-1]
		p.open = p.open[:len(p.open)-1]
		op["target"] = g.id
		return op
	}
	joins := func(g groupEntry) bool {
		if opv != "add" {
			return false
		}
		if op["screen"] != g.screen {
			return false
		}
		preset, _ := op["preset"].(string)
		return contains(GROUPS[g.preset], preset)
	}
	for len(p.open) > 0 && !joins(p.open[len(p.open)-1]) {
		p.open = p.open[:len(p.open)-1]
	}
	var out Operation
	if len(p.open) > 0 {
		g := p.open[len(p.open)-1]
		out = Operation{"op": op["op"], "screen": op["screen"], "preset": op["preset"], "id": op["id"], "in": g.id, "props": op["props"], "line": op["line"]}
	} else {
		out = op
	}
	if opv == "add" {
		if preset, _ := op["preset"].(string); preset != "" {
			if _, isGroup := GROUPS[preset]; isGroup {
				scr, _ := op["screen"].(string)
				idv, _ := op["id"].(string)
				p.open = append(p.open, groupEntry{id: idv, preset: preset, screen: scr})
			}
		}
	}
	return out
}

// Line reads one line. nil when it gives no op (a comment, or a line inside a
// flow, diagram or motion that is still open).
func (p *Parser) Line(src string) Operation {
	if p.motion != nil {
		if op, mine := p.motionLine(src); mine {
			return op
		}
	}
	if p.flow != nil {
		return p.flowLine(src)
	}
	if p.diagram != nil {
		if op, mine := p.diagramLine(src); mine {
			return op
		}
	}
	if h := p.flowHead; h != nil {
		// The line after a flow head decides: a Mermaid header starts the
		// chart (inline flow), anything else leaves it a saved flow by name.
		t := trim(src)
		if t == "" || blankOrCommentRe.MatchString(t) {
			return nil
		}
		// Mermaid comments may come before the header.
		if strings.HasPrefix(t, "%%") {
			h.pre = append(h.pre, strings.TrimSuffix(src, "\r"))
			return nil
		}
		p.flowHead = nil
		if flowHeaderRe.MatchString(t) {
			p.flow = newFlow(h, strings.TrimSuffix(src, "\r"))
			return nil
		}
	}
	op := p.group(p.parseLine(src))
	if op["op"] != "add" {
		return op
	}
	id, _ := op["id"].(string)
	screen, _ := op["screen"].(string)
	switch op["preset"] {
	case "diagram":
		p.diagram = &diagramState{graph: newGraph(), id: id, screen: screen}
	case "motion":
		p.motion = &motionState{id: id, screen: screen}
	case "flow":
		// `as=` makes it a variant of the saved flow it names: its lines follow.
		if props, _ := op["props"].(map[string]interface{}); props["as"] != nil {
			p.flow = newVariant(id, screen)
		} else {
			p.flowHead = &flowHead{id: id, screen: screen}
		}
	}
	return op
}

// Finish ends the input: a block still open gives what it has now.
func (p *Parser) Finish() Operation {
	p.flowHead = nil
	switch {
	case p.motion != nil:
		return p.motionDone("")
	case p.diagram != nil:
		return p.diagramDone("")
	case p.flow != nil:
		return p.flowDone("")
	}
	return nil
}

var blankOrCommentRe = rx(`^#(\s|$)`)
var routeRe = rx(`^>([\w-]+)(?:\s+|$)`)
var customRe = rx(`^custom(?:@([\w-]+))?\s+(.*)$`)
var patchIdRe = rx(`^([a-z]+)@([\w-]+)$`)
var headRe = rx(`^([a-z]+)(?:@([\w-]+))?$`)

func (p *Parser) parseLine(src string) Operation {
	line := strings.TrimSuffix(src, "\r")
	body := trim(line)
	if body == "" || blankOrCommentRe.MatchString(body) {
		return nil
	}

	screen := p.screen
	if m := routeRe.FindStringSubmatch(body); m != nil {
		if m[1] == "chat" {
			screen = "1"
		} else {
			screen = m[1]
		}
		body = body[len(m[0]):]
		if body == "" || blankOrCommentRe.MatchString(body) {
			p.screen = screen
			if m[1] == "chat" {
				return Operation{"op": "close", "screen": "full", "line": line}
			}
			return Operation{"op": "focus", "screen": screen, "line": line}
		}
	}

	if m := customRe.FindStringSubmatch(body); m != nil {
		spec, err := readJSON(m[2])
		if err != nil {
			return Operation{"op": "error", "screen": screen, "message": "custom: bad JSON (" + err.Error() + ")", "line": line}
		}
		id := m[1]
		if id == "" {
			p.auto++
			id = "c" + itoa(p.auto)
		}
		p.ids[id] = "custom"
		return Operation{"op": "add", "screen": screen, "preset": "custom", "id": id, "props": map[string]interface{}{"spec": spec}, "line": line}
	}

	tokens := tokenize(body)
	if len(tokens) == 0 {
		return nil
	}
	head := tokens[0].Raw
	tokens = tokens[1:]

	if strings.HasPrefix(head, "~") {
		target := head[1:]
		if pm := patchIdRe.FindStringSubmatch(target); pm != nil {
			if !contains(PRESETS, pm[1]) && pm[1] != "say" && pm[1] != "custom" {
				return Operation{"op": "error", "screen": screen, "message": `patch: unknown preset "` + pm[1] + `"`, "line": line}
			}
			known, hasKnown := p.ids[pm[2]]
			if hasKnown && known != pm[1] {
				return Operation{"op": "error", "screen": screen, "message": `patch: "` + pm[2] + `" is a ` + known + `, not a ` + pm[1], "line": line}
			}
			if hasKnown {
				target = pm[2]
			} else {
				target = pm[1]
			}
		}
		var preset string
		if contains(PRESETS, target) || target == "say" {
			preset = target
		} else {
			preset = p.ids[target]
		}
		if preset == "" {
			return Operation{"op": "error", "screen": screen, "message": `patch: nothing called "` + target + `"`, "line": line}
		}
		if preset == "custom" {
			return Operation{"op": "error", "screen": screen, "message": "patch: custom blocks are replaced, not patched", "line": line}
		}
		var props map[string]interface{}
		if rawPresets[preset] {
			props = rawArgs(preset, body[len(head):])
		} else {
			props = parseArgs(preset, tokens)
		}
		if contains(ROWS, preset) {
			if kind, ok := props["kind"]; ok {
				kindStr, _ := kind.(string)
				if !contains(ROWS, kindStr) {
					return Operation{"op": "error", "screen": screen, "message": "patch: kind= is done, now or next", "line": line}
				}
				if !contains(ROWS, target) {
					p.ids[target] = kindStr
				}
			}
		}
		return Operation{"op": "patch", "screen": screen, "target": target, "props": props, "line": line}
	}

	if head == "save" || head == "show" || head == "forget" {
		var parts []string
		for _, t := range tokens {
			if t.Text != "" {
				parts = append(parts, t.Text)
			}
		}
		name := strings.Join(parts, " ")
		if name == "" {
			return Operation{"op": "error", "screen": screen, "message": head + ": needs a name", "line": line}
		}
		return Operation{"op": head, "screen": screen, "name": name, "line": line}
	}
	if head == "menu" {
		return p.menuLine(screen, tokens, line)
	}
	if head == "clear" {
		return Operation{"op": "clear", "screen": screen, "line": line}
	}
	if head == "end" {
		return Operation{"op": "end", "screen": screen, "line": line}
	}
	if head == "close" {
		if len(tokens) > 0 {
			return Operation{"op": "error", "screen": screen, "message": "close: takes nothing else", "line": line}
		}
		p.screen = "1"
		return Operation{"op": "close", "screen": "full", "line": line}
	}
	if head == "theme" {
		if len(tokens) > 0 && !tokens[0].HasKey && !tokens[0].Quoted && tokens[0].Parts == nil && tokens[0].Text == "app" {
			return p.appTheme(screen, tokens[1:], line)
		}
		return Operation{"op": "theme", "screen": screen, "props": parseArgs("theme", tokens), "line": line}
	}
	if head == "talk" {
		var word string
		ok := true
		if len(tokens) == 0 {
			word = "on"
		} else if len(tokens) == 1 {
			word = tokens[0].Text
		} else {
			ok = false
		}
		if !ok || (word != "on" && word != "off") {
			return Operation{"op": "error", "screen": screen, "message": "talk: takes nothing, on or off", "line": line}
		}
		return Operation{"op": "talk", "screen": screen, "props": map[string]interface{}{"on": word == "on"}, "line": line}
	}
	if head == "doing" {
		return doingLine(screen, tokens, line)
	}
	if head == "visual" {
		return visualLine(screen, tokens, line)
	}
	if head == "put" {
		return p.putLine(screen, tokens, line)
	}
	if head == "table" || strings.HasPrefix(head, "table@") {
		if len(tokens) > 0 && !tokens[0].Quoted && !tokens[0].HasKey && tokens[0].Raw == "create" {
			if head != "table" {
				return Operation{"op": "error", "screen": screen, "message": "table create: takes no @id", "line": line}
			}
			return p.tableCreate(screen, tokens[1:], line)
		}
	}

	hm := headRe.FindStringSubmatch(head)
	if hm == nil || !(contains(PRESETS, hm[1]) || hm[1] == "say") {
		return Operation{"op": "error", "screen": screen, "message": `unknown preset "` + head + `"`, "line": line}
	}
	preset := hm[1]
	id := hm[2]
	if id == "" {
		p.auto++
		id = "n" + itoa(p.auto)
	}
	p.ids[id] = preset
	var props map[string]interface{}
	if rawPresets[preset] {
		props = rawArgs(preset, body[len(head):])
	} else {
		props = parseArgs(preset, tokens)
	}
	return Operation{"op": "add", "screen": screen, "preset": preset, "id": id, "props": props, "line": line}
}

// ---------- menu ----------

var menuBuckets = []string{"review", "backlog", "shortcut"}
var menuKeys = []string{"sub", "say", "show", "url"}

const menuMax = 20
const menuLabel = 60

func menuID(label string) string {
	if s := slug(label, "-"); s != "" {
		return s
	}
	return "item"
}

var menuDoneIDRe = rx(`^[\w-]+$`)

func (p *Parser) menuLine(screen string, tokens []Token, line string) Operation {
	bad := func(msg string) Operation {
		return Operation{"op": "error", "screen": screen, "message": msg, "line": line}
	}
	if len(tokens) == 0 {
		return bad("menu: needs review, backlog, shortcut or done")
	}
	hm := headRe.FindStringSubmatch(tokens[0].Raw)
	if hm == nil || !(contains(menuBuckets, hm[1]) || (hm[1] == "done" && hm[2] == "")) {
		return bad(`menu: "` + tokens[0].Raw + `" is not review, backlog, shortcut or done`)
	}
	rest := tokens[1:]
	if hm[1] == "done" {
		var parts []string
		for _, t := range rest {
			if t.Text != "" {
				parts = append(parts, t.Text)
			}
		}
		name := strings.Join(parts, " ")
		if name == "" {
			return bad("menu done: needs an id")
		}
		id := name
		if !menuDoneIDRe.MatchString(name) {
			id = menuID(name)
		}
		return Operation{"op": "menu", "screen": screen, "id": id, "props": map[string]interface{}{"done": true}, "line": line}
	}
	props := map[string]interface{}{"bucket": hm[1]}
	var words []string
	for _, t := range rest {
		if t.HasKey {
			if contains(menuKeys, t.Key) {
				if arr, ok := t.Value.([]string); ok {
					props[t.Key] = strings.Join(arr, "|")
				} else {
					props[t.Key], _ = t.Value.(string)
				}
			}
		} else if !(!t.Quoted && t.Parts == nil && flagRe.MatchString(t.Raw)) && t.Text != "" {
			words = append(words, t.Text)
		}
	}
	label := strings.Join(words, " ")
	if label == "" {
		return bad("menu: needs a label")
	}
	id := ""
	if hm[2] != "" {
		id = hm[2]
	} else {
		id = menuID(label)
	}
	out := map[string]interface{}{"bucket": props["bucket"], "label": label}
	for k, v := range props {
		if k != "bucket" {
			out[k] = v
		}
	}
	return Operation{"op": "menu", "screen": screen, "id": id, "props": out, "line": line}
}

func MenuOf(ops []Operation) map[string]interface{} {
	buckets := map[string][]map[string]interface{}{"review": {}, "backlog": {}, "shortcut": {}}
	for _, o := range ops {
		if o["op"] != "menu" {
			continue
		}
		id, _ := o["id"].(string)
		for _, b := range menuBuckets {
			var filtered []map[string]interface{}
			for _, it := range buckets[b] {
				if it["id"] != id {
					filtered = append(filtered, it)
				}
			}
			buckets[b] = filtered
		}
		props, _ := o["props"].(map[string]interface{})
		if props["done"] == true {
			continue
		}
		bucket, _ := props["bucket"].(string)
		label, _ := props["label"].(string)
		chars := []rune(label)
		cut := label
		if len(chars) > menuLabel {
			cut = trimEnd(string(chars[:menuLabel-1])) + "…"
		}
		item := map[string]interface{}{"id": id, "label": cut}
		for k, v := range props {
			if k != "bucket" && k != "label" {
				item[k] = v
			}
		}
		items := append([]map[string]interface{}{item}, buckets[bucket]...)
		if len(items) > menuMax {
			items = items[:menuMax]
		}
		buckets[bucket] = items
	}
	out := map[string]interface{}{}
	for _, b := range menuBuckets {
		arr := make([]interface{}, len(buckets[b]))
		for i, it := range buckets[b] {
			arr[i] = it
		}
		out[b] = arr
	}
	return out
}

// ---------- theme app ----------

var hexRe = rx(`^#[0-9a-fA-F]{6}$`)

func (p *Parser) appTheme(screen string, tokens []Token, line string) Operation {
	bad := func(msg string) Operation {
		return Operation{"op": "error", "screen": screen, "message": "theme app: " + msg, "line": line}
	}
	props := map[string]interface{}{"scope": "app"}
	var words []string
	styleKeys := []string{"screen", "gallery", "chart", "buttons"}
	appKeys := append([]string{"accent", "bg", "radius", "font", "weight", "motion"}, motionKeyNames...)
	for _, t := range tokens {
		if t.HasKey {
			var v string
			if arr, ok := t.Value.([]string); ok {
				v = strings.Join(arr, "|")
			} else {
				v, _ = t.Value.(string)
			}
			if contains(styleKeys, t.Key) {
				return bad(t.Key + "= is one agent's style, not the app's")
			}
			if !contains(appKeys, t.Key) {
				return bad("unknown key " + t.Key + "=")
			}
			if !appKeyValid(t.Key, v) {
				return bad(t.Key + "=" + v + " is not a value the app takes")
			}
			props[t.Key] = v
		} else if !t.Quoted && t.Parts == nil && flagRe.MatchString(t.Raw) {
			return bad(t.Raw + " is not a flag here; the person always sees a preview first")
		} else {
			words = append(words, t.Text)
		}
	}
	if len(words) > 1 {
		return bad(`one set name, not "` + strings.Join(words, " ") + `"`)
	}
	if len(words) == 1 {
		name := words[0]
		if name == "reset" {
			if len(props) > 1 {
				return bad("reset takes nothing else")
			}
		} else if !isSet(name) {
			return bad("no set named " + name)
		}
		props["name"] = name
	}
	if len(props) == 1 {
		return bad("needs a set name, reset or keys")
	}
	return Operation{"op": "theme", "screen": screen, "props": props, "line": line}
}

var radii = []string{"round", "soft", "square"}
var fonts = []string{"rounded", "default", "serif", "mono"}
var weights = []string{"regular", "semibold", "bold", "heavy"}
var motions = []string{"bouncy", "calm", "snappy"}

func isSet(name string) bool {
	_, ok := setsData[name]
	return ok
}

func appKeyValid(key, v string) bool {
	switch key {
	case "accent":
		return hexRe.MatchString(v) || isSet(v)
	case "bg":
		return hexRe.MatchString(v) || papersData[v] != ""
	case "radius":
		return contains(radii, v)
	case "font":
		return contains(fonts, v)
	case "weight":
		return contains(weights, v)
	case "motion":
		return contains(motions, v)
	}
	return contains(motionKeys[key], v)
}

// ---------- agent tables (spec/TABLES.md); the store is in tables.go ----------

var tableNameRe = rx(`^[a-zA-Z][\w-]*$`)
var colDefRe = rx(`^([a-zA-Z_][\w-]*):([a-z]+)(?::(\S+))?$`)
var tableTypes = []string{"text", "number", "date", "bool"}

func (p *Parser) tableCreate(screen string, tokens []Token, line string) Operation {
	bad := func(msg string) Operation {
		return Operation{"op": "error", "screen": screen, "message": "table create: " + msg, "line": line}
	}
	if len(tokens) == 0 {
		return bad("needs a name, then col:type ...")
	}
	nameTok := tokens[0]
	rest := tokens[1:]
	if nameTok.Quoted || nameTok.Parts != nil || nameTok.HasKey || !tableNameRe.MatchString(nameTok.Raw) {
		return bad("needs a name, then col:type ...")
	}
	if len(rest) == 0 {
		return bad("needs at least one col:type")
	}
	var cols []interface{}
	for _, t := range rest {
		if t.Quoted || t.HasKey {
			return bad(`"` + t.Raw + `" is not col:type`)
		}
		m := colDefRe.FindStringSubmatch(t.Raw)
		if m == nil {
			return bad(`"` + t.Raw + `" is not col:type`)
		}
		if !contains(tableTypes, m[2]) {
			return bad(`"` + m[2] + `" is not text, number, date or bool`)
		}
		if m[3] != "" && m[2] != "number" {
			return bad(`only number columns take a unit ("` + t.Raw + `")`)
		}
		col := map[string]interface{}{"name": m[1], "type": m[2]}
		if m[3] != "" {
			col["unit"] = m[3]
		}
		cols = append(cols, col)
	}
	return Operation{"op": "table", "screen": screen, "name": nameTok.Raw, "cols": cols, "line": line}
}

func (p *Parser) putLine(screen string, tokens []Token, line string) Operation {
	kv, flags, pos := split(tokens)
	bad := func(msg string) Operation {
		return Operation{"op": "error", "screen": screen, "message": "put: " + msg, "line": line}
	}
	if len(pos) == 0 {
		return bad("needs a table name")
	}
	tableTok := pos[0]
	if tableTok.Quoted || tableTok.Parts != nil || !tableNameRe.MatchString(tableTok.Raw) {
		return bad("needs a table name")
	}
	var keyTok *Token
	if len(pos) > 1 {
		keyTok = &pos[1]
	}
	if len(pos) > 2 {
		return bad("one key, then col=value ...")
	}
	if keyTok != nil && keyTok.Parts != nil {
		return bad("a key has no |")
	}
	del := flags["delete"]
	delete(flags, "delete")
	values := map[string]interface{}{}
	for k := range flags {
		values[k] = true
	}
	for k, v := range kv {
		values[k] = v
	}
	out := Operation{"op": "put", "screen": screen, "table": tableTok.Raw}
	if keyTok != nil {
		out["key"] = keyTok.Text
	}
	if del {
		if keyTok == nil {
			return bad("+delete needs a key")
		}
		if len(values) > 0 {
			return bad("+delete takes no values")
		}
		out["values"] = map[string]interface{}{}
		out["delete"] = true
		out["line"] = line
		return out
	}
	if len(values) == 0 {
		return bad("needs at least one col=value")
	}
	out["values"] = values
	out["line"] = line
	return out
}

// ---------- top level parse ----------

// Parse reads a whole document at once. `known`: ids that last (NewParser).
func Parse(text string, known map[string]string) []Operation {
	p := NewParser(known)
	var ops []Operation
	for _, l := range strings.Split(text, "\n") {
		if op := p.Line(l); op != nil {
			ops = append(ops, op)
		}
	}
	if op := p.Finish(); op != nil {
		ops = append(ops, op)
	}
	return ops
}

// StreamParser takes chunks as they arrive and gives ops for every completed line.
type StreamParser struct {
	buf string
	p   *Parser
}

// NewStreamParser starts a stream; `known` as in NewParser.
func NewStreamParser(known map[string]string) *StreamParser {
	return &StreamParser{p: NewParser(known)}
}

// Push adds a chunk and gives the ops of the lines it completes.
func (s *StreamParser) Push(chunk string) []Operation {
	s.buf += chunk
	var out []Operation
	for {
		idx := strings.IndexByte(s.buf, '\n')
		if idx < 0 {
			break
		}
		lineSrc := s.buf[:idx]
		s.buf = s.buf[idx+1:]
		if op := s.p.Line(lineSrc); op != nil {
			out = append(out, op)
		}
	}
	return out
}

// Flush finishes the tail: the last line, and a block still open.
func (s *StreamParser) Flush() []Operation {
	rest := s.buf
	s.buf = ""
	var out []Operation
	if trim(rest) != "" {
		if op := s.p.Line(rest); op != nil {
			out = append(out, op)
		}
	}
	if op := s.p.Finish(); op != nil {
		out = append(out, op)
	}
	return out
}

// ---------- pages / stage ----------

const maxPage = 12

// PageOf is the page a screen name is: 2 to 12 for those screens, 1 for every other.
func PageOf(screen string) int {
	n, err := strconv.Atoi(screen)
	if err != nil {
		return 1
	}
	if strconv.Itoa(n) != screen {
		return 1
	}
	if n >= 2 && n <= maxPage {
		return n
	}
	return 1
}

var stagePresets = []string{"timer", "camera", "mic", "deck", "plan", "game", "flow", "loop", "drums", "keys", "chords", "tuner"}

func isWorkout(preset string, props map[string]interface{}) bool {
	if preset != "timer" {
		return false
	}
	if up, ok := props["up"].(bool); ok && up {
		return false
	}
	rounds, ok := props["rounds"]
	return (ok && toNum(rounds) > 1) || toNum(props["rest"]) > 0
}

// OnStage says whether an add op opens on the stage. `style` is the agent's
// style profile (screen=chat|full, gallery=...). Group members follow their head.
func OnStage(op Operation, style map[string]interface{}) bool {
	if op == nil || op["op"] != "add" {
		return false
	}
	scr, _ := op["screen"].(string)
	if scr == "full" {
		return true
	}
	props, _ := op["props"].(map[string]interface{})
	if props == nil {
		props = map[string]interface{}{}
	}
	preset, _ := op["preset"].(string)
	if isWorkout(preset, props) {
		return true
	}
	if PageOf(scr) != 1 {
		return false
	}
	if inline, ok := props["inline"].(bool); ok && inline {
		return false
	}
	if s, ok := style["screen"].(string); ok {
		if s == "chat" {
			return false
		}
		if s == "full" {
			return true
		}
	}
	if contains(stagePresets, preset) {
		return true
	}
	if preset == "gallery" {
		layout, ok := props["layout"]
		if !ok {
			layout = style["gallery"]
		}
		return layout == "row3d"
	}
	return false
}

// Talking is the pages whose composer is on after these ops, in number order.
func Talking(ops []Operation) []int {
	on := map[int]bool{}
	for _, o := range ops {
		scr, _ := o["screen"].(string)
		n := PageOf(scr)
		if n == 1 {
			continue
		}
		opv, _ := o["op"].(string)
		if opv == "talk" {
			props, _ := o["props"].(map[string]interface{})
			if on2, ok := props["on"].(bool); ok && on2 {
				on[n] = true
			} else {
				delete(on, n)
			}
		} else if opv == "clear" {
			delete(on, n)
		}
	}
	var out []int
	for k := range on {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

// ---------- typed / attach ----------

func TypedBody(screen string, words string) string {
	if PageOf(screen) == 1 {
		return words
	}
	return "[yui] screen=" + screen + "\n" + words
}

var readTypedRe = rx(`^\[yui\] screen=(\S+)\r?\n`)

func ReadTyped(body string) (screen, words string, ok bool) {
	m := readTypedRe.FindStringSubmatchIndex(body)
	if m == nil {
		return "", "", false
	}
	scr := body[m[2]:m[3]]
	if PageOf(scr) == 1 {
		return "", "", false
	}
	return scr, body[m[1]:], true
}

var attachSectionRe = rx(`^[a-z]{1,20}$`)
var attachIDRe = rx(`^[A-Za-z0-9][A-Za-z0-9._-]{0,99}$`)
var attachRevRe = rx(`^[A-Za-z0-9]{1,64}$`)

func AttachBody(section, id, rev, words string) string {
	if !attachSectionRe.MatchString(section) || !attachIDRe.MatchString(id) || strings.Contains(id, "..") || !attachRevRe.MatchString(rev) {
		return words
	}
	return "[yui] attach section=" + section + " id=" + id + " rev=" + rev + "\n" + words
}

var readAttachRe = rx(`^\[yui\] attach section=(\S+) id=(\S+) rev=(\S+)\r?\n`)

func ReadAttach(body string) (section, id, rev, words string, ok bool) {
	m := readAttachRe.FindStringSubmatchIndex(body)
	if m == nil {
		return "", "", "", "", false
	}
	section = body[m[2]:m[3]]
	id = body[m[4]:m[5]]
	rev = body[m[6]:m[7]]
	words = body[m[1]:]
	if AttachBody(section, id, rev, "") == "" {
		return "", "", "", "", false
	}
	return section, id, rev, words, true
}

// ---------- timeline rows ----------

// TimelineRow is one row of a timeline: its id and its kind (done, now or next).
type TimelineRow struct{ ID, Kind string }

// TimelineRows is a timeline's rows after these ops land on an empty screen
// (spec/YL.md section 4, timeline, Moving a row), in line order. A patch lands
// on the newest id or preset match; `kind=` re-kinds a row in place.
func TimelineRows(ops []Operation) []TimelineRow {
	type part struct {
		screen string
		row    *TimelineRow
	}
	var parts []part
	for _, o := range ops {
		screen, _ := o["screen"].(string)
		switch o["op"] {
		case "add":
			id, _ := o["id"].(string)
			preset, _ := o["preset"].(string)
			parts = append(parts, part{screen, &TimelineRow{id, preset}})
		case "patch":
			props, _ := o["props"].(map[string]interface{})
			kind, _ := props["kind"].(string)
			for i := len(parts) - 1; i >= 0; i-- {
				r := parts[i].row
				if r.ID == o["target"] || r.Kind == o["target"] {
					if contains(ROWS, r.Kind) && contains(ROWS, kind) {
						r.Kind = kind
					}
					break
				}
			}
		case "clear":
			var kept []part
			for _, p := range parts {
				if p.screen != screen {
					kept = append(kept, p)
				}
			}
			parts = kept
		}
	}
	var out []TimelineRow
	for _, p := range parts {
		if contains(ROWS, p.row.Kind) {
			out = append(out, *p.row)
		}
	}
	return out
}
