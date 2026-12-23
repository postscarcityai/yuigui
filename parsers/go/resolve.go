package yuilines

import (
	"math"
	"strings"
)

// Kit is the drum kit in pad order: a 2x2 gets the first four, a 4x4 all
// sixteen, a looper's rows the first eight (spec/MUSIC.md, section 4).
var Kit = []string{"kick", "snare", "clap", "hat", "open", "rim", "tom", "shaker",
	"crash", "cow", "snap", "conga", "pop", "sweep", "tick", "bell"}

func none() []interface{} { return []interface{}{} }

func words(s ...string) []interface{} { return anyList(s) }

// Defaults that are plain values. The presets whose defaults depend on their
// other props are finished in Resolve.
func defaults(preset string) object {
	switch preset {
	case "timer":
		return object{"work": 60.0, "rest": 0.0, "rounds": 1.0, "label": "", "up": false, "auto": false, "sound": true}
	case "ask":
		return object{"q": "Continue?", "options": words("Yes", "No")}
	case "choose":
		return object{"q": "", "options": none(), "other": false}
	case "pick":
		return object{"q": "", "options": none(), "other": false, "submit": "Done"}
	case "slide":
		return object{"label": "", "min": 1.0, "max": 5.0, "step": 1.0}
	case "form":
		return object{"title": "", "fields": none(), "submit": "Submit"}
	case "list":
		return object{"title": "", "items": none(), "check": false, "num": false}
	case "table":
		return object{"name": "", "cols": nil, "rows": none(), "units": none(), "sort": false}
	case "card":
		return object{"title": "", "body": ""}
	case "image":
		return object{"fit": "cover", "edit": false}
	case "camera":
		return object{"prompt": "Take a photo", "facing": "back", "scan": false}
	case "mic":
		return object{"prompt": "Tap and talk", "auto": false}
	case "gallery":
		return object{"title": "", "items": none(), "caps": none(), "layout": "row", "pick": false, "submit": "Done"}
	case "video":
		return object{"loop": false, "auto": false, "mute": false}
	case "compare":
		return object{"title": "", "mode": "slider", "labels": words("Before", "After"), "notes": none(), "hl": none(), "pick": false}
	case "storyboard":
		return object{"title": "", "frames": none(), "notes": none(), "reorder": false, "comment": true}
	case "chart":
		return object{"type": "line", "title": "", "x": none(), "names": none(), "unit": "", "stack": false}
	case "stat":
		return object{"label": "", "unit": "", "good": "up"}
	case "math":
		return object{"tex": "", "size": "md"}
	case "step":
		return object{"text": "", "all": false}
	case "calc":
		return object{"title": "", "digits": 3.0}
	case "deck":
		return object{"title": "", "layout": "slides", "full": false, "notes": false}
	case "page":
		return object{"title": "", "body": "", "points": none(), "notes": ""}
	case "plan", "flow":
		return object{"title": "", "submit": "Send", "review": true}
	case "project":
		return object{"title": "", "body": "", "facts": none(), "next": none(), "status": ""}
	case "narrate":
		return object{"title": "", "voice": "agent", "rate": 1.0, "auto": false, "captions": true}
	case "timeline":
		return object{"title": "", "mark": "Now", "fold": 5.0, "reorder": false}
	case "done", "now", "next", "row":
		return object{"text": ""}
	case "sketch":
		return object{"title": "", "frame": "window", "before": "Before"}
	case "query":
		return object{"table": "", "as": "table", "title": "", "where": none(), "sort": none()}
	case "after":
		return object{"label": "After"}
	case "shapes":
		return object{"title": "", "caption": "", "w": 10.0, "h": 6.0}
	case "shape", "pin":
		return object{"label": ""}
	case "diagram":
		return object{"title": "", "caption": ""}
	case "motion":
		return object{"title": ""}
	case "mock":
		return object{"title": "", "frame": "phone"}
	case "part":
		return object{"text": "", "items": none()}
	case "map":
		return object{"title": "", "caption": "", "fit": "auto"}
	case "area":
		return object{"label": "", "codes": none(), "pts": none()}
	case "route":
		return object{"label": "", "pts": none()}
	case "game":
		return object{"title": "", "you": "x", "first": "you", "speed": 2.0, "size": 15.0, "pairs": 6.0, "items": none()}
	case "loop":
		return object{"title": "", "bpm": 96.0, "swing": 0.0, "steps": 8.0, "rows": words(Kit[:8]...), "p": none(), "sound": "pluck", "play": false}
	case "drums":
		return object{"title": "", "bpm": 96.0, "record": false, "grid": "2x2"}
	case "keys":
		return object{"title": "", "key": "C", "sound": "keys", "octave": 4.0, "send": false}
	case "chords":
		return object{"title": "", "key": "C", "chords": none(), "strum": "down", "sound": "pluck", "send": false}
	case "tuner":
		return object{"title": "", "instrument": "guitar", "tuning": "standard", "a4": 440.0, "strings": none()}
	case "metronome":
		return object{"title": "", "bpm": 100.0, "beats": 4.0, "sub": 1.0, "play": false}
	}
	return object{}
}

// Resolve gives an add's props over its preset's defaults: what a renderer
// reads. The props passed in are not changed.
func Resolve(preset string, props map[string]interface{}) map[string]interface{} {
	r := with(defaults(preset), props)
	_, has := props["value"]
	switch preset {
	case "slide":
		if !has {
			r["value"] = middle(r["min"], r["max"])
		}
	case "project":
		if _, ok := props["cta"]; !ok {
			r["cta"] = ""
			if truthy(props["open"]) {
				r["cta"] = "Open"
			}
		}
	case "shape":
		r["kind"] = lowerOr(props["kind"], "box")
	case "part":
		r["kind"] = lowerOr(props["kind"], "text")
	case "game":
		r["kind"] = lowerOr(props["kind"], "")
		x := cells(props["x"], nil)
		// A cell both marks claim is x's.
		r["x"], r["o"] = x, cells(props["o"], x)
	case "drums":
		grid := strings.ToLower(toStr(r["grid"]))
		r["grid"] = grid
		if !truthy(props["pads"]) {
			r["pads"] = words(Kit[:padCount(grid)]...)
		}
	case "keys":
		if _, ok := props["scale"]; !ok {
			r["scale"] = "major"
			if strings.HasSuffix(toStr(r["key"]), "m") {
				r["scale"] = "minor"
			}
		}
	case "chords":
		if _, ok := props["prog"]; !ok {
			r["prog"] = words("I", "V", "vi", "IV")
			if truthy(props["chords"]) {
				r["prog"] = none()
			}
		}
	}
	return r
}

func lowerOr(v interface{}, missing string) string {
	if v == nil {
		return missing
	}
	return strings.ToLower(toStr(v))
}

// middle is Math.round((min + max) / 2), nil when it is not a number. As in
// JavaScript, + joins the two as text when either is not a number or a bool.
func middle(lo, hi interface{}) interface{} {
	text := func(v interface{}) bool {
		switch v.(type) {
		case float64, bool:
			return false
		}
		return true
	}
	sum := toNum(lo) + toNum(hi)
	if text(lo) || text(hi) {
		sum = toNum(toStr(lo) + toStr(hi))
	}
	if math.IsNaN(sum) {
		return nil
	}
	return math.Floor(sum/2 + 0.5)
}

// cells keeps tic-tac-toe cells 1 to 9, once each, without the ones in `not`.
func cells(v interface{}, not []interface{}) []interface{} {
	out := none()
	list, _ := v.([]interface{})
	seen := map[interface{}]bool{}
	for _, c := range not {
		seen[c] = true
	}
	for _, c := range list {
		if n, ok := c.(float64); ok && n == math.Trunc(n) && n >= 1 && n <= 9 && !seen[c] {
			seen[c] = true
			out = append(out, c)
		}
	}
	return out
}

// padCount is how many of the kit's sounds a grid like 2x4 gets; a grid that
// is not two numbers gets none. A negative count drops from the end, as
// slice(0, n) does.
func padCount(grid string) int {
	rc := strings.Split(grid, "x")
	if len(rc) < 2 {
		return 0
	}
	n := toNum(rc[0]) * toNum(rc[1])
	switch {
	case math.IsNaN(n):
		return 0
	case n < 0:
		return int(math.Max(0, float64(len(Kit))+math.Trunc(math.Max(n, -100))))
	}
	return int(math.Min(n, float64(len(Kit))))
}
