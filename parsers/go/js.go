package yuilines

import (
	"encoding/json"
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf16"
)

// Small pieces of JavaScript the reference parser leans on, so the rest of
// the port can follow it line by line.

// jsSpace is what \s and trim() mean in JavaScript, as a regexp class body.
const jsSpace = `\t\n\v\f\r \x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}\x{feff}`

// rx compiles a JavaScript regex: \s, \S and "." get their JavaScript
// meaning, everything else reads the same in Go. Go has no lookaheads; the
// few patterns that need one say how they do without.
func rx(src string) *regexp.Regexp {
	var b strings.Builder
	inClass := false
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case c == '\\' && i+1 < len(src):
			i++
			switch {
			case src[i] == 's' && inClass:
				b.WriteString(jsSpace)
			case src[i] == 's':
				b.WriteString("[" + jsSpace + "]")
			case src[i] == 'S' && !inClass:
				b.WriteString("[^" + jsSpace + "]")
			default:
				b.WriteByte(c)
				b.WriteByte(src[i])
			}
		case inClass:
			inClass = c != ']'
			b.WriteByte(c)
		case c == '[':
			inClass = true
			b.WriteByte(c)
		case c == '.':
			b.WriteString(`[^\n\r\x{2028}\x{2029}]`)
		default:
			b.WriteByte(c)
		}
	}
	return regexp.MustCompile(b.String())
}

func isSpace(r rune) bool {
	switch {
	case r >= '\t' && r <= '\r', r == ' ', r == 0xa0, r == 0x1680, r >= 0x2000 && r <= 0x200a,
		r == 0x2028, r == 0x2029, r == 0x202f, r == 0x205f, r == 0x3000, r == 0xfeff:
		return true
	}
	return false
}

func trim(s string) string      { return strings.TrimFunc(s, isSpace) }
func trimStart(s string) string { return strings.TrimLeftFunc(s, isSpace) }
func trimEnd(s string) string   { return strings.TrimRightFunc(s, isSpace) }

// jsLen is a string's length as JavaScript counts it, in UTF-16 units.
func jsLen(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// group gives a submatch and whether it took part in the match at all, for
// the places where the reference tells undefined from "".
func group(re *regexp.Regexp, s string, n int) (string, bool) {
	m := re.FindStringSubmatchIndex(s)
	if m == nil || m[2*n] < 0 {
		return "", false
	}
	return s[m[2*n]:m[2*n+1]], true
}

// toStr is String(v).
func toStr(v interface{}) string {
	switch x := v.(type) {
	case nil:
		return "null"
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return numStr(x)
	case []interface{}:
		parts := make([]string, len(x))
		for i, e := range x {
			if e != nil {
				parts[i] = toStr(e)
			}
		}
		return strings.Join(parts, ",")
	case map[string]interface{}:
		return "[object Object]"
	}
	b, _ := json.Marshal(v)
	return string(b)
}

func numStr(f float64) string {
	abs := math.Abs(f)
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	case f == 0:
		return "0"
	case abs >= 1e-6 && abs < 1e21:
		return strconv.FormatFloat(f, 'f', -1, 64)
	}
	s := strconv.FormatFloat(f, 'e', -1, 64)
	// Go pads the exponent to two digits, JavaScript does not.
	if i := strings.LastIndexAny(s, "+-"); i > 0 && s[i+1] == '0' && len(s) > i+2 {
		s = s[:i+1] + s[i+2:]
	}
	return s
}

var jsNumRe = rx(`^[+-]?(?:\d+\.?\d*|\.\d+)(?:[eE][+-]?\d+)?$`)

// toNum is Number(v).
func toNum(v interface{}) float64 {
	switch x := v.(type) {
	case nil:
		return 0
	case float64:
		return x
	case bool:
		if x {
			return 1
		}
		return 0
	case string:
		s := trim(x)
		if s == "" {
			return 0
		}
		if jsNumRe.MatchString(s) {
			f, _ := strconv.ParseFloat(s, 64)
			return f
		}
		return math.NaN()
	case []interface{}:
		return toNum(toStr(x))
	}
	return math.NaN()
}

// truthy is Boolean(v).
func truthy(v interface{}) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0 && !math.IsNaN(x)
	}
	return true
}

func parseNum(s string) float64 {
	f, _ := strconv.ParseFloat(s, 64)
	return f
}

func contains(arr []string, s string) bool {
	for _, v := range arr {
		if v == s {
			return true
		}
	}
	return false
}

// readJSON is JSON.parse, with every number a float64 (a huge one is
// Infinity, as in JavaScript, not an error).
func readJSON(s string) (interface{}, error) {
	var raw json.RawMessage
	if err := json.Unmarshal([]byte(s), &raw); err != nil {
		return nil, err
	}
	d := json.NewDecoder(strings.NewReader(s))
	d.UseNumber()
	var v interface{}
	if err := d.Decode(&v); err != nil {
		return nil, err
	}
	return floats(v), nil
}

func floats(v interface{}) interface{} {
	switch x := v.(type) {
	case json.Number:
		return parseNum(x.String())
	case []interface{}:
		for i := range x {
			x[i] = floats(x[i])
		}
	case map[string]interface{}:
		for k := range x {
			x[k] = floats(x[k])
		}
	}
	return v
}
