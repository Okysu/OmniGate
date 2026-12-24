package protocol

import (
	"bytes"
	"encoding/json"
)

// Byte-preserving edits of a JSON object's top-level members
// (docs/contracts/plugin-routes.md §13.1).

// memberEdit replaces, inserts or (nil value) deletes a member.
type memberEdit struct {
	name  string
	value []byte
}

// member is one "name": value pair. seg is everything between the separators
// around it, so joining the segments with commas rebuilds the object.
type member struct {
	name               string
	segStart, segEnd   int
	valStart, valueEnd int
}

func skipSpace(b []byte, i int) int {
	for i < len(b) && (b[i] == ' ' || b[i] == '\t' || b[i] == '\n' || b[i] == '\r') {
		i++
	}
	return i
}

// skipString returns the index after the string starting at i.
func skipString(b []byte, i int) int {
	for i++; i < len(b); i++ {
		j := bytes.IndexByte(b[i:], '"')
		if j < 0 {
			return len(b)
		}
		i += j
		n := 0
		for b[i-1-n] == '\\' { // stops at the opening quote at the latest
			n++
		}
		if n%2 == 0 {
			return i + 1
		}
	}
	return i
}

// skipValue returns the index after the value starting at i.
func skipValue(b []byte, i int) int {
	depth := 0
	for i < len(b) {
		switch b[i] {
		case '"':
			i = skipString(b, i)
			if depth == 0 {
				return i
			}
			continue
		case '{', '[':
			depth++
		case '}', ']':
			if depth == 0 {
				return i // end of the enclosing object after a scalar
			}
			if depth--; depth == 0 {
				return i + 1
			}
		case ',', ' ', '\t', '\n', '\r':
			if depth == 0 {
				return i
			}
		}
		i++
	}
	return i
}

// members scans a valid JSON object. ok is false for anything else and for
// objects with duplicate names, whose meaning depends on the reader.
func members(b []byte) (list []member, start, end int, ok bool) {
	i := skipSpace(b, 0)
	if i >= len(b) || b[i] != '{' {
		return nil, 0, 0, false
	}
	start = i + 1
	seen := map[string]bool{}
	for i = start; ; i++ {
		m := member{segStart: i}
		i = skipSpace(b, i)
		if i < len(b) && b[i] == '}' && len(list) == 0 {
			return nil, start, i, true
		}
		if i >= len(b) || b[i] != '"' {
			return nil, 0, 0, false
		}
		k := i
		i = skipString(b, i)
		if json.Unmarshal(b[k:i], &m.name) != nil || seen[m.name] {
			return nil, 0, 0, false
		}
		seen[m.name] = true
		i = skipSpace(b, i)
		if i >= len(b) || b[i] != ':' {
			return nil, 0, 0, false
		}
		m.valStart = skipSpace(b, i+1)
		m.valueEnd = skipValue(b, m.valStart)
		i = skipSpace(b, m.valueEnd)
		if i >= len(b) || b[i] != ',' && b[i] != '}' {
			return nil, 0, 0, false
		}
		m.segEnd = i
		list = append(list, m)
		if b[i] == '}' {
			return list, start, i, true
		}
	}
}

func findMember(b []byte, list []member, name string) ([]byte, bool) {
	for _, m := range list {
		if m.name == name {
			return b[m.valStart:m.valueEnd], true
		}
	}
	return nil, false
}

// editMembers applies edits to a valid JSON object and keeps every other
// byte. New members come first.
func editMembers(b []byte, edits ...memberEdit) ([]byte, bool) {
	list, start, end, ok := members(b)
	if !ok {
		return nil, false
	}
	size := len(b)
	for _, e := range edits {
		size += len(e.name) + len(e.value) + 8
	}
	out := append(make([]byte, 0, size), b[:start]...)
	first := true
	sep := func() {
		if !first {
			out = append(out, ',')
		}
		first = false
	}
	for _, e := range edits {
		if _, exists := findMember(b, list, e.name); e.value == nil || exists {
			continue
		}
		sep()
		name, _ := json.Marshal(e.name)
		out = append(append(append(out, name...), ':'), e.value...)
	}
next:
	for _, m := range list {
		for _, e := range edits {
			if e.name != m.name {
				continue
			}
			if e.value != nil {
				sep()
				out = append(append(append(out, b[m.segStart:m.valStart]...), e.value...), b[m.valueEnd:m.segEnd]...)
			}
			continue next
		}
		sep()
		out = append(out, b[m.segStart:m.segEnd]...)
	}
	return append(out, b[end:]...), true
}

// setMembers is editMembers with a re-encode for the objects it refuses.
func setMembers(body []byte, edits ...memberEdit) ([]byte, error) {
	if json.Valid(body) {
		if out, ok := editMembers(body, edits...); ok {
			return out, nil
		}
	}
	var m map[string]json.RawMessage
	if err := json.Unmarshal(body, &m); err != nil {
		return nil, invalid("请求体不是合法的 JSON：%v", err)
	}
	if m == nil {
		return nil, invalid("请求体必须是 JSON 对象")
	}
	for _, e := range edits {
		if e.value == nil {
			delete(m, e.name)
		} else {
			m[e.name] = e.value
		}
	}
	return json.Marshal(m)
}

// SetModel replaces the model of a request body.
func SetModel(body []byte, model string) ([]byte, error) {
	name, _ := json.Marshal(model)
	return setMembers(body, memberEdit{"model", name})
}
