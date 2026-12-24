package gateway

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

// JSON Pointer (RFC 6901) access for raw plugin routes.

func pointerTokens(p string) []string {
	parts := strings.Split(p[1:], "/")
	for i, s := range parts {
		if strings.IndexByte(s, '~') >= 0 {
			parts[i] = strings.ReplaceAll(strings.ReplaceAll(s, "~1", "/"), "~0", "~")
		}
	}
	return parts
}

var errDuplicateKey = errors.New("duplicate key")

// pointerRange finds the bytes of the value at p. ok is false when it does
// not exist. A key repeated along the path is an error: upstreams disagree on
// which one counts, so the gateway could check another value than they use.
func pointerRange(doc []byte, p string) (start, end int, ok bool, err error) {
	end = len(doc)
	for _, tok := range pointerTokens(p) {
		s, e, found, err := child(doc[start:end], tok)
		if err != nil || !found {
			return 0, 0, false, err
		}
		start, end = start+s, start+e
	}
	return start, end, true, nil
}

func child(doc []byte, name string) (start, end int, found bool, err error) {
	dec := json.NewDecoder(bytes.NewReader(doc))
	t, err := dec.Token()
	if err != nil {
		return 0, 0, false, err
	}
	d, isDelim := t.(json.Delim)
	if !isDelim {
		return 0, 0, false, nil
	}
	for i := 0; dec.More(); i++ {
		match := d == '[' && name == strconv.Itoa(i)
		if d == '{' {
			k, err := dec.Token()
			if err != nil {
				return 0, 0, false, err
			}
			match = k == name
		}
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return 0, 0, false, err
		}
		if match {
			if found {
				return 0, 0, false, fmt.Errorf("%w %q", errDuplicateKey, name)
			}
			end = int(dec.InputOffset())
			start, found = end-len(raw), true
		}
	}
	return start, end, found, nil
}

// collectText appends the strings below a JSON value, in document order.
// Inline data (data: URLs, long base64) is skipped.
func collectText(raw []byte, out []string) []string {
	dec := json.NewDecoder(bytes.NewReader(raw))
	type frame struct{ object, key bool }
	var stack []frame
	for {
		t, err := dec.Token()
		if err != nil {
			return out
		}
		top := len(stack) - 1
		if d, ok := t.(json.Delim); ok {
			if d == '{' || d == '[' {
				if top >= 0 {
					stack[top].key = true
				}
				stack = append(stack, frame{object: d == '{', key: true})
			} else {
				stack = stack[:top]
			}
			continue
		}
		if top >= 0 && stack[top].object {
			if stack[top].key {
				stack[top].key = false // a member name
				continue
			}
			stack[top].key = true
		}
		if s, ok := t.(string); ok {
			if s = strings.TrimSpace(s); s != "" && !inlineData(s) {
				out = append(out, s)
			}
		}
	}
}

func inlineData(s string) bool {
	if len(s) >= 5 && strings.EqualFold(s[:5], "data:") {
		return true
	}
	if len(s) < 1024 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '/' || c == '-' || c == '_' || c == '=' || c == '\r' || c == '\n') {
			return false
		}
	}
	return true
}

// lookup returns the decoded value at p.
func lookup(v any, p string) any {
	for _, tok := range pointerTokens(p) {
		switch x := v.(type) {
		case map[string]any:
			v = x[tok]
		case []any:
			i, err := strconv.Atoi(tok)
			if err != nil || i < 0 || i >= len(x) {
				return nil
			}
			v = x[i]
		default:
			return nil
		}
	}
	return v
}

// count converts a reported amount to a whole number (rounded up).
func count(v any) (int64, bool) {
	n, ok := v.(json.Number)
	if !ok {
		return 0, false
	}
	f, err := n.Float64()
	if err != nil || math.IsNaN(f) || f < 0 || f > 1<<50 {
		return 0, false
	}
	return int64(math.Ceil(f)), true
}
