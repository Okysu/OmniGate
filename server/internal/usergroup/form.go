package usergroup

import (
	"net/mail"
	"omnigate/internal/apperr"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"
)

// Field.Key is stable across label edits and used for immutable per-group identity bindings.
type Field struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Kind     string   `json:"kind"`
	Required bool     `json:"required"`
	Unique   bool     `json:"unique"`
	Pattern  string   `json:"pattern,omitempty"`
	Options  []string `json:"options,omitempty"`
	Hint     string   `json:"hint,omitempty"`
}

var fieldKey = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,39}$`)
var digits = regexp.MustCompile(`^[0-9]+$`)

func fieldError(message string) error               { return apperr.Validation(message, nil) }
func (f Field) expression() (*regexp.Regexp, error) { return regexp.Compile("^(?:" + f.Pattern + ")$") }
func validateFields(fields []Field) error {
	if len(fields) > 32 {
		return fieldError("表单最多支持 32 个字段")
	}
	seen := map[string]bool{}
	for _, f := range fields {
		if !fieldKey.MatchString(f.Key) || seen[f.Key] || strings.TrimSpace(f.Label) == "" || utf8.RuneCountInString(f.Label) > 80 || len(f.Pattern) > 500 || utf8.RuneCountInString(f.Hint) > 200 {
			return fieldError("请检查字段标识、名称、提示和正则长度")
		}
		seen[f.Key] = true
		switch f.Kind {
		case "text", "textarea", "digits", "email":
		case "select":
			if len(f.Options) == 0 || len(f.Options) > 50 {
				return fieldError("需要 1 到 50 个选项")
			}
			options := map[string]bool{}
			for _, o := range f.Options {
				if o == "" || strings.TrimSpace(o) != o || utf8.RuneCountInString(o) > 120 || options[o] {
					return fieldError("选项不能为空、重复或超过 120 个字符")
				}
				options[o] = true
			}
		default:
			return fieldError("不支持的字段类型")
		}
		if f.Unique && !f.Required {
			return fieldError("唯一标识必须为必填字段")
		}
		if f.Pattern != "" {
			if _, err := f.expression(); err != nil {
				return fieldError("字段「" + f.Label + "」的正则无效")
			}
		}
	}
	return nil
}
func validateAnswers(fields []Field, input map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for _, f := range fields {
		v := strings.TrimSpace(input[f.Key])
		if f.Kind == "email" {
			v = strings.ToLower(v)
		}
		if v == "" && !f.Required {
			out[f.Key] = ""
			continue
		}
		ok := v != "" && utf8.RuneCountInString(v) <= 1024
		switch f.Kind {
		case "select":
			ok = ok && slices.Contains(f.Options, v)
		case "digits":
			ok = ok && digits.MatchString(v)
		case "email":
			addr, e := mail.ParseAddress(v)
			ok = ok && e == nil && addr.Address == v
		}
		if ok && f.Pattern != "" {
			re, e := f.expression()
			ok = e == nil && re.MatchString(v)
		}
		if !ok {
			return nil, fieldError("请检查「" + f.Label + "」的填写格式")
		}
		out[f.Key] = v
	}
	for key := range input {
		if _, ok := out[key]; !ok {
			return nil, fieldError("表单已更新，请重新填写")
		}
	}
	return out, nil
}
