package distiller

// Field coercion for the lenient decode: each coerce* reads one field
// whatever shape the model used (a string, an object, an array, a number)
// and reports what it had to do as a note for the batch's account.

import (
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// coerceText reads `content` whatever shape the model used: a string as
// is; an object → the longest string under the content keys (or under any
// key when none of those is present); an array → its strings joined; a
// number or a boolean → formatted. ok is false when there is no text.
func coerceText(raw json.RawMessage) (string, string, bool) {
	if isNull(raw) {
		return "", "is missing", false
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s, "", true
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(raw, &obj); err == nil {
		best, bestKey := "", ""
		consider := func(k string, v string) {
			if len(v) > len(best) {
				best, bestKey = v, k
			}
		}
		for _, k := range contentKeys {
			if v, ok := stringField(obj, k); ok {
				consider(k, v)
			}
		}
		if best == "" { // any key will do
			for k, rv := range obj {
				var v string
				if json.Unmarshal(rv, &v) == nil {
					consider(k, v)
				}
			}
		}
		if best == "" {
			return "", "was an object with no text", false
		}
		return best, fmt.Sprintf("was an object; took %q", bestKey), true
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err == nil {
		parts := make([]string, 0, len(arr))
		for _, el := range arr {
			var p string
			if json.Unmarshal(el, &p) == nil && strings.TrimSpace(p) != "" {
				parts = append(parts, p)
			}
		}
		if len(parts) == 0 {
			return "", "was an array with no text", false
		}
		return strings.Join(parts, "\n"), fmt.Sprintf("was an array; joined %d part(s)", len(parts)), true
	}
	var v any
	if json.Unmarshal(raw, &v) == nil {
		switch v.(type) {
		case float64, bool:
			return fmt.Sprint(v), "was " + rawTypeName(raw) + "; formatted", true
		}
	}
	return "", "is " + rawTypeName(raw), false
}

// coerceStringList reads a list of strings: a string reads as one entry;
// an array keeps its strings and reports the rest dropped; anything else
// is ignored with a note.
func coerceStringList(raw json.RawMessage) ([]string, string) {
	if isNull(raw) {
		return nil, ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if strings.TrimSpace(s) == "" {
			return nil, ""
		}
		return []string{s}, "was a string; read as one entry"
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err == nil {
		out := make([]string, 0, len(arr))
		for _, el := range arr {
			var p string
			if json.Unmarshal(el, &p) == nil && strings.TrimSpace(p) != "" {
				out = append(out, p)
			}
		}
		if n := len(arr) - len(out); n > 0 {
			return out, fmt.Sprintf("had %d non-string or empty %s dropped", n, entries(n))
		}
		return out, ""
	}
	return nil, "was " + rawTypeName(raw) + "; ignored"
}

// coerceRefs reads entity references: strings, or objects naming
// themselves (`{"name": …}`, `{"entity": …}`, `{"id": …}`).
func coerceRefs(raw json.RawMessage) ([]string, string) {
	if isNull(raw) {
		return nil, ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if strings.TrimSpace(s) == "" {
			return nil, ""
		}
		return []string{s}, "was a string; read as one entry"
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err == nil {
		out := make([]string, 0, len(arr))
		objects := 0
		for _, el := range arr {
			var p string
			if json.Unmarshal(el, &p) == nil {
				if strings.TrimSpace(p) != "" {
					out = append(out, p)
				}
				continue
			}
			var obj map[string]json.RawMessage
			if json.Unmarshal(el, &obj) == nil {
				for _, k := range []string{"name", "entity", "id"} {
					if v, ok := stringField(obj, k); ok && strings.TrimSpace(v) != "" {
						out = append(out, v)
						objects++
						break
					}
				}
			}
		}
		if objects > 0 {
			return out, fmt.Sprintf("had %d object %s read by name", objects, entries(objects))
		}
		return out, ""
	}
	return nil, "was " + rawTypeName(raw) + "; ignored"
}

// coerceFloat reads a confidence: a number as is; a string parsed.
func coerceFloat(raw json.RawMessage) (*float64, string) {
	if isNull(raw) {
		return nil, ""
	}
	var f float64
	if err := json.Unmarshal(raw, &f); err == nil {
		return &f, ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		if v, err := strconv.ParseFloat(strings.TrimSpace(s), 64); err == nil {
			return &v, "was a string; parsed"
		}
		return nil, "was a string that is not a number; ignored"
	}
	return nil, "was " + rawTypeName(raw) + "; ignored"
}

// coerceSlots reads evidence slots: an array of integers (a non-integer
// or negative entry is unusable, -1); a bare integer reads as one slot; a
// string of integers ("1,2", "[0 1]") reads as those.
func coerceSlots(raw json.RawMessage) ([]int, string) {
	if isNull(raw) {
		return nil, ""
	}
	var n float64
	if err := json.Unmarshal(raw, &n); err == nil {
		return []int{slotOf(n)}, ""
	}
	var arr []json.RawMessage
	if err := json.Unmarshal(raw, &arr); err == nil {
		out := make([]int, 0, len(arr))
		bad := 0
		for _, el := range arr {
			if isNull(el) { // JSON null is UNUSABLE (-1), never 0 — `[null]` must not become "slot 0" (G2 P1-4)
				out = append(out, -1)
				bad++
				continue
			}
			var f float64
			if json.Unmarshal(el, &f) == nil {
				s := slotOf(f)
				if s < 0 {
					bad++
				}
				out = append(out, s)
				continue
			}
			out = append(out, -1)
			bad++
		}
		if bad > 0 {
			return out, fmt.Sprintf("had %d unusable %s", bad, entries(bad))
		}
		return out, ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		fields := strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == ' ' || r == '[' || r == ']' || r == ';' })
		out := make([]int, 0, len(fields))
		bad := 0
		for _, f := range fields {
			v, err := strconv.Atoi(f)
			if err != nil || v < 0 {
				out = append(out, -1)
				bad++
				continue
			}
			out = append(out, v)
		}
		if len(out) == 0 {
			return nil, "was a string with no slot; ignored"
		}
		if bad > 0 {
			return out, fmt.Sprintf("was a string; %d unusable", bad)
		}
		return out, "was a string; parsed"
	}
	return nil, "was " + rawTypeName(raw) + "; ignored"
}

func slotOf(f float64) int {
	if f < 0 || f != math.Floor(f) {
		return -1
	}
	return int(f)
}

func entries(n int) string {
	if n == 1 {
		return "entry"
	}
	return "entries"
}

func joinNote(a, b string) string {
	switch {
	case a == "":
		return b
	case b == "":
		return a
	}
	return a + "; " + b
}

func prefixNote(prefix, note string) string {
	if note == "" {
		return ""
	}
	return prefix + note
}
