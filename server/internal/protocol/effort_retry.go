package protocol

import (
	"encoding/json"
	"regexp"
	"slices"
	"strings"
)

var effortLevels = []string{"low", "medium", "high", "xhigh", "max"}
var levelWord = regexp.MustCompile(`\b(?:low|medium|high|xhigh|max)\b`)
var effortField = regexp.MustCompile(`\b(?:reasoning[._ ]effort|output_config\.effort)\b`)
var rejectedValue = regexp.MustCompile(`(?:unsupported|invalid) (?:value|(?:reasoning[._ ])?effort|level)|not (?:a )?(?:valid|supported)|(?:does not|doesn't) support|不支持`)
var allowedList = regexp.MustCompile(`\b(?:supported|allowed) (?:values|levels|efforts)(?: are| include)?|only supports? |supports? only |must be one of|expected one of|input should be|仅支持|可选值`)

// RejectedEffort returns a single safer retry level only for a rejection of
// the value actually sent. Unknown parameters and unrelated errors don't qualify.
func RejectedEffort(raw []byte, sent string) string {
	rank := slices.Index(effortLevels, sent)
	if rank <= 0 || len(raw) > 64<<10 {
		return ""
	}
	type detail struct{ Code, Param, Message string }
	var e struct {
		detail
		Error    *detail
		Response *struct{ Error *detail }
	}
	if json.Unmarshal(raw, &e) != nil {
		return ""
	}
	d := e.detail
	if e.Error != nil {
		d = *e.Error
	} else if e.Response != nil && e.Response.Error != nil {
		d = *e.Response.Error
	}
	msg := strings.ToLower(d.Message)
	param := strings.ToLower(d.Param)
	if d.Code == "unsupported_parameter" || d.Code == "unknown_parameter" || strings.Contains(msg, "unknown parameter") || strings.Contains(msg, "unsupported parameter") || strings.Contains(msg, "unrecognized request argument") {
		return ""
	}
	field := func(s string) bool {
		return s == "reasoning.effort" || s == "reasoning_effort" || s == "output_config.effort"
	}
	if param != "" && !field(param) {
		return ""
	}
	if param == "" && !effortField.MatchString(msg) {
		return ""
	}
	if loc := allowedList.FindStringIndex(msg); loc != nil {
		// A list for another rejected value must not drive this request.
		if before := levelWord.FindAllString(msg[:loc[0]], -1); len(before) > 0 && !slices.Contains(before, sent) {
			return ""
		}
		levels := levelWord.FindAllString(msg[loc[1]:], -1)
		if slices.Contains(levels, sent) {
			return ""
		}
		for i := rank - 1; i >= 0; i-- {
			if slices.Contains(levels, effortLevels[i]) {
				return effortLevels[i]
			}
		}
		return ""
	}
	if !rejectedValue.MatchString(msg) && d.Code != "unsupported_value" && d.Code != "invalid_value" {
		return ""
	}
	if (sent == "max" || sent == "xhigh") && slices.Contains(levelWord.FindAllString(msg, -1), sent) {
		return "high"
	}
	return ""
}

// WithEffort patches only the selected field, before request signing.
func WithEffort(dialect string, body []byte, level string) ([]byte, error) {
	var root map[string]json.RawMessage
	if err := json.Unmarshal(body, &root); err != nil {
		return nil, err
	}
	value, _ := json.Marshal(level)
	switch dialect {
	case OpenAIChat:
		root["reasoning_effort"] = value
	case OpenAIResponses, Anthropic:
		key := "reasoning"
		if dialect == Anthropic {
			key = "output_config"
		}
		var obj map[string]json.RawMessage
		if json.Unmarshal(root[key], &obj) != nil || obj == nil {
			return nil, invalid("missing effort configuration")
		}
		obj["effort"] = value
		root[key], _ = json.Marshal(obj)
	default:
		return nil, invalid("unsupported effort dialect")
	}
	return json.Marshal(root)
}
