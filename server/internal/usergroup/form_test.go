package usergroup

import "testing"

func TestConfigurableEnrollmentValidation(t *testing.T) {
	fields := []Field{{Key: "id", Label: "编号", Kind: "digits", Required: true, Unique: true, Pattern: "[0-9]{4}"}, {Key: "team", Label: "组别", Kind: "select", Required: true, Options: []string{"开发", "设计"}}, {Key: "mail", Label: "邮箱", Kind: "email"}}
	if err := validateFields(fields); err != nil {
		t.Fatal(err)
	}
	valid, err := validateAnswers(fields, map[string]string{"id": "0012", "team": "开发", "mail": " A@Example.org "})
	if err != nil || valid["id"] != "0012" || valid["mail"] != "a@example.org" {
		t.Fatal(valid, err)
	}
	for _, bad := range []map[string]string{{"id": "0012", "team": "未知"}, {"id": "00123", "team": "设计"}, {"id": "0012", "team": "设计", "mail": "display <a@example.org>"}, {"id": "0012", "team": "开发", "role": "admin"}} {
		if _, err := validateAnswers(fields, bad); err == nil {
			t.Fatal("accepted", bad)
		}
	}
	fields[0].Pattern = "["
	if err := validateFields(fields); err == nil {
		t.Fatal("invalid regex saved")
	}
}
