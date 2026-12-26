package protocol

import (
	"bufio"
	"bytes"
	"encoding/json"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/tidwall/gjson"
)

// customInput is the free-form input in a function call's arguments. partial
// marks JSON that was cut off (output limit, broken stream): running half an
// input is worse than losing the call.
func customInput(args string) (input string, partial bool) {
	var obj map[string]json.RawMessage
	if json.Unmarshal([]byte(args), &obj) == nil {
		var s string
		if v, ok := obj["input"]; ok {
			if json.Unmarshal(v, &s) == nil {
				return s, false
			}
			return string(v), false
		}
		if len(obj) == 1 { // the model renamed the only parameter
			for _, v := range obj {
				if json.Unmarshal(v, &s) == nil {
					return s, false
				}
			}
		}
		return args, false
	}
	var s string
	if json.Unmarshal([]byte(args), &s) == nil {
		return s, false
	}
	// A JSON wrapper can be cut anywhere, even inside its first key. Never
	// reinterpret malformed structured arguments as a complete free-form call.
	if t := strings.TrimSpace(args); t != "" && strings.ContainsRune("{[\"", rune(t[0])) && !json.Valid([]byte(t)) {
		return "", true
	}
	return args, false // raw text instead of JSON
}

// restoreItem gives a call its client-side shape: nil = unchanged, drop = the
// call is unusable and must not reach the client. done is false for the item
// of an output_item.added event, whose arguments are still to come.
func (m *ToolMap) restoreItem(raw []byte, done, incomplete bool) (out []byte, drop bool) {
	it := gjson.ParseBytes(raw)
	typ := it.Get("type").Str
	if typ != "function_call" && typ != "custom_tool_call" {
		return nil, false
	}
	ref, ok, denied := m.resolve(it)
	if denied {
		return nil, true
	}
	if !ok {
		return nil, false
	}
	if done && (ref.Kind == toolCustom || ref.Kind == toolSearch) && (incomplete || it.Get("status").Str == "incomplete") {
		return nil, true
	}
	edits := []memberEdit{{"name", rawJSON(ref.Name)}}
	if ref.Namespace != "" {
		edits = append(edits, memberEdit{"namespace", rawJSON(ref.Namespace)})
	}
	args := it.Get("arguments").Str
	switch {
	case typ == "custom_tool_call":
	case ref.Kind == toolFunction:
		// Codex takes a namespaced call without this list as sealed.
		edits = append(edits, memberEdit{"encrypted_function_args", []byte("[]")})
	case ref.Kind == toolCustom:
		input := ""
		if done {
			if input, drop = customInput(args); drop {
				return nil, true
			}
		}
		edits = append(edits, memberEdit{"type", []byte(`"custom_tool_call"`)}, memberEdit{name: "arguments"},
			memberEdit{"input", rawJSON(input)}, memberEdit{"id", rawJSON(retypedID(it.Get("id").Str, "ctc_"))})
	case ref.Kind == toolSearch:
		obj := json.RawMessage("{}")
		if done && strings.TrimSpace(args) != "" {
			if obj = json.RawMessage(args); !gjson.Valid(args) || !gjson.Parse(args).IsObject() {
				return nil, true
			}
		}
		edits = []memberEdit{{"type", []byte(`"tool_search_call"`)}, {name: "name"}, {"execution", []byte(`"client"`)},
			{"arguments", obj}, {"id", rawJSON(retypedID(it.Get("id").Str, "tsc_"))}}
	}
	out, err := setMembers(raw, edits...)
	if err != nil {
		return nil, false
	}
	return out, false
}

// retypedID keeps an item id stable across the events of a stream while giving
// it the prefix OpenAI requires for its item type.
func retypedID(id, prefix string) string {
	return prefix + strings.TrimPrefix(id, "fc_")
}

// restoreOutput rewrites the calls of an output array; nil = unchanged.
func (m *ToolMap) restoreOutput(raw []byte, incomplete bool) []byte {
	var items []json.RawMessage
	if json.Unmarshal(raw, &items) != nil {
		return nil
	}
	out := make([]json.RawMessage, 0, len(items))
	changed := false
	for _, it := range items {
		r, drop := m.restoreItem(it, true, incomplete)
		switch {
		case drop:
			changed = true
			continue
		case r != nil:
			it, changed = r, true
		}
		out = append(out, it)
	}
	if !changed {
		return nil
	}
	return rawJSON(out)
}

// Restore rewrites a non-streaming Responses response for the client.
func (m *ToolMap) Restore(body []byte) []byte {
	if m == nil {
		return body
	}
	if out := m.restoreOutput([]byte(gjson.GetBytes(body, "output").Raw), gjson.GetBytes(body, "status").Str == "incomplete"); out != nil {
		if b, err := setMembers(body, memberEdit{"output", out}); err == nil {
			return b
		}
	}
	return body
}

// Stream wraps the processor of a Responses client.
func (m *ToolMap) Stream(inner StreamProcessor) StreamProcessor {
	if m == nil {
		return inner
	}
	return &toolStream{StreamProcessor: inner, m: m, calls: map[string]*toolStreamCall{}}
}

// RestoreTools makes a plugin stream restore the client's tools.
func (s *CanonicalStream) RestoreTools(m *ToolMap) { s.proc = m.Stream(s.proc) }

type toolStreamCall struct {
	denied bool
	ref    toolRef
	id     string // the id the client knows
	input  inputDecoder
	sent   strings.Builder
}

type toolStream struct {
	StreamProcessor
	m      *ToolMap
	calls  map[string]*toolStreamCall
	shift  int64   // events added minus events removed so far
	hidden []int64 // denied output indices, omitted from the final output array
}

func (s *toolStream) Process(ev *Event) ([]byte, error) {
	b, err := s.StreamProcessor.Process(ev)
	out, perr := s.pipe(b)
	if perr != nil {
		return nil, perr
	}
	return out, err
}

func (s *toolStream) Finish() []byte {
	b := s.StreamProcessor.Finish()
	if out, err := s.pipe(b); err == nil {
		return out
	}
	// An oversized or malformed final event must not bypass tool filtering.
	return nil
}

func (s *toolStream) pipe(b []byte) ([]byte, error) {
	if len(b) == 0 {
		return nil, nil
	}
	if s.shift == 0 && len(s.hidden) == 0 && len(s.calls) == 0 && !bytes.Contains(b, []byte("function_call")) && !bytes.Contains(b, []byte("custom_tool_call")) {
		return b, nil // text and reasoning: keep the bytes
	}
	var out bytes.Buffer
	r := &SSEReader{r: bufio.NewReaderSize(bytes.NewReader(b), min(len(b)+1, 64<<10))}
	for {
		ev, err := r.Next()
		if err == io.EOF {
			return out.Bytes(), nil
		}
		if err != nil {
			return nil, err
		}
		if err := s.event(&out, ev); err != nil {
			return nil, err
		}
	}
}

func (s *toolStream) emit(out *bytes.Buffer, typ string, data []byte, edits ...memberEdit) error {
	if len(s.hidden) > 0 {
		if n := gjson.GetBytes(data, "output_index"); n.Exists() {
			before, _ := slices.BinarySearch(s.hidden, n.Int())
			if before > 0 {
				edits = append(edits, memberEdit{"output_index", strconv.AppendInt(nil, n.Int()-int64(before), 10)})
			}
		}
	}
	if s.shift != 0 {
		if n := gjson.GetBytes(data, "sequence_number"); n.Exists() {
			edits = append(edits, memberEdit{"sequence_number", strconv.AppendInt(nil, n.Int()+s.shift, 10)})
		}
	}
	data, err := setMembers(data, edits...)
	if err != nil {
		return err
	}
	out.Write(FormatEvent(typ, data))
	return nil
}

func (s *toolStream) event(out *bytes.Buffer, ev *Event) error {
	e := gjson.ParseBytes(ev.Data)
	if !e.IsObject() {
		out.Write(ev.Raw)
		return nil
	}
	typ := e.Get("type").Str
	key := e.Get("item_id").Str
	if item := e.Get("item"); item.Exists() {
		key = item.Get("id").Str
	}
	if key == "" {
		key = "#" + e.Get("output_index").Raw
	}
	// Some providers identify deltas by index only, others by item_id.
	if c := s.calls[key]; c != nil && c.denied {
		if typ == "response.output_item.done" {
			delete(s.calls, key)
		}
		s.shift--
		return nil
	}
	if len(s.hidden) > 0 {
		if index := e.Get("output_index"); index.Exists() {
			if _, hidden := slices.BinarySearch(s.hidden, index.Int()); hidden {
				s.shift--
				return nil
			}
		}
	}
	switch typ {
	case "response.output_item.added":
		item := e.Get("item")
		fixed, drop := s.m.restoreItem([]byte(item.Raw), false, false)
		if drop {
			s.calls[key] = &toolStreamCall{denied: true}
			if index := e.Get("output_index"); index.Exists() {
				pos, _ := slices.BinarySearch(s.hidden, index.Int())
				s.hidden = slices.Insert(s.hidden, pos, index.Int())
			}
			s.shift--
			return nil
		}
		if fixed == nil {
			break
		}
		if err := s.emit(out, typ, ev.Data, memberEdit{"item", fixed}); err != nil {
			return err
		}
		if item.Get("type").Str == "function_call" {
			ref, _, _ := s.m.resolve(item)
			c := &toolStreamCall{ref: ref, id: gjson.GetBytes(fixed, "id").Str}
			s.calls[key] = c
			if a := item.Get("arguments").Str; ref.Kind == toolCustom && a != "" {
				// The restored added event has an empty input. Emit any decoded
				// prefix before the first real delta, including its sequence slot.
				if d := c.input.feed(a); d != "" {
					c.sent.WriteString(d)
					s.shift++
					return s.customEvent(out, c, "response.custom_tool_call_input.delta", ev.Data, "delta", d)
				}
			}
		}
		return nil
	case "response.output_item.done":
		fixed, drop := s.m.restoreItem([]byte(e.Get("item").Raw), true, false)
		delete(s.calls, key)
		if drop {
			s.shift--
			return nil
		}
		if fixed != nil {
			return s.emit(out, typ, ev.Data, memberEdit{"item", fixed})
		}
	case "response.function_call_arguments.delta":
		c := s.calls[key]
		if c == nil || c.ref.Kind == toolFunction {
			break
		}
		if c.ref.Kind == toolCustom {
			if d := c.input.feed(e.Get("delta").Str); d != "" {
				c.sent.WriteString(d)
				return s.customEvent(out, c, "response.custom_tool_call_input.delta", ev.Data, "delta", d)
			}
		}
		s.shift--
		return nil
	case "response.function_call_arguments.done":
		c := s.calls[key]
		if c == nil {
			break
		}
		if c.ref.Kind == toolFunction {
			if e.Get("name").Exists() {
				return s.emit(out, typ, ev.Data, memberEdit{"name", rawJSON(c.ref.Name)})
			}
			break
		}
		if c.ref.Kind == toolCustom {
			if input, partial := customInput(e.Get("arguments").Str); !partial {
				if rest, ok := strings.CutPrefix(input, c.sent.String()); ok && rest != "" {
					if err := s.customEvent(out, c, "response.custom_tool_call_input.delta", ev.Data, "delta", rest); err != nil {
						return err
					}
					s.shift++
				}
				return s.customEvent(out, c, "response.custom_tool_call_input.done", ev.Data, "input", input)
			}
		}
		s.shift--
		return nil
	default:
		if o := e.Get("response.output"); o.IsArray() && o.Get("0").Exists() {
			if fixed := s.m.restoreOutput([]byte(o.Raw), typ == "response.incomplete" || e.Get("response.status").Str == "incomplete"); fixed != nil {
				resp, err := setMembers([]byte(e.Get("response").Raw), memberEdit{"output", fixed})
				if err != nil {
					return err
				}
				return s.emit(out, typ, ev.Data, memberEdit{"response", resp})
			}
		}
	}
	if s.shift != 0 || len(s.hidden) > 0 {
		return s.emit(out, typ, ev.Data)
	}
	out.Write(ev.Raw)
	return nil
}

func (s *toolStream) customEvent(out *bytes.Buffer, c *toolStreamCall, typ string, data []byte, field, value string) error {
	edits := []memberEdit{{"type", rawJSON(typ)}, {"item_id", rawJSON(c.id)}, {name: "item"}, {name: "arguments"}, {name: "name"}, {field, rawJSON(value)}}
	return s.emit(out, typ, data, edits...)
}

// inputDecoder reads the string in {"input":"…"} while it is still arriving,
// so a long patch is shown as the model writes it. Anything else yields
// nothing here and is delivered whole at the end.
type inputDecoder struct {
	buf    string
	inside bool
	dead   bool
}

func (d *inputDecoder) feed(s string) string {
	if d.dead {
		return ""
	}
	d.buf += s
	if !d.inside {
		rest := d.buf
		for _, token := range []string{"{", `"input"`, ":", `"`} {
			rest = strings.TrimLeft(rest, " \t\r\n")
			if !strings.HasPrefix(rest, token) {
				if !strings.HasPrefix(token, rest) {
					d.dead, d.buf = true, ""
				}
				return ""
			}
			rest = rest[len(token):]
		}
		d.buf, d.inside = rest, true
	}
	var out strings.Builder
	i := 0
scan:
	for i < len(d.buf) {
		c := d.buf[i]
		switch {
		case c == '"':
			d.dead = true
			break scan
		case c != '\\':
			_, n := utf8.DecodeRuneInString(d.buf[i:])
			if !utf8.FullRuneInString(d.buf[i:]) {
				break scan
			}
			out.WriteString(d.buf[i : i+n])
			i += n
		case i+1 >= len(d.buf):
			break scan
		case d.buf[i+1] != 'u':
			switch e := d.buf[i+1]; e {
			case 'n':
				out.WriteByte('\n')
			case 't':
				out.WriteByte('\t')
			case 'r':
				out.WriteByte('\r')
			case 'b':
				out.WriteByte('\b')
			case 'f':
				out.WriteByte('\f')
			default:
				out.WriteByte(e)
			}
			i += 2
		default:
			r, n, ok := unicodeEscape(d.buf[i:])
			if !ok {
				break scan
			}
			out.WriteRune(r)
			i += n
		}
	}
	d.buf = d.buf[i:]
	return out.String()
}

// unicodeEscape decodes \uXXXX, or a surrogate pair of them. ok is false
// while more input is needed.
func unicodeEscape(s string) (r rune, n int, ok bool) {
	if len(s) < 6 {
		return 0, 0, false
	}
	hi, err := strconv.ParseUint(s[2:6], 16, 16)
	if err != nil || !utf16.IsSurrogate(rune(hi)) {
		if err != nil {
			return utf8.RuneError, 6, true
		}
		return rune(hi), 6, true
	}
	if hi >= 0xdc00 || len(s) > 6 && s[6] != '\\' || len(s) > 7 && s[7] != 'u' {
		return utf8.RuneError, 6, true // unpaired
	}
	if len(s) < 12 {
		return 0, 0, false
	}
	lo, err := strconv.ParseUint(s[8:12], 16, 16)
	if err != nil {
		return utf8.RuneError, 6, true
	}
	if p := utf16.DecodeRune(rune(hi), rune(lo)); p != utf8.RuneError {
		return p, 12, true
	}
	return utf8.RuneError, 6, true
}
