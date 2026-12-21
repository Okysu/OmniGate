package app_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"omnigate/internal/control"
)

const appealPath = "/api/auth/appeal"
const appealAdmin = "/api/admin/control/appeals"

func appealInput(caseID any) map[string]any {
	return map[string]any{"caseId": caseID, "form": control.AppealForm{Purpose: "维护应用", Client: "IDE", Context: "正在编辑公司内部授权的回归测试", Explanation: "请检查被引用的文件与实际用户要求的区别", Confirmed: true}}
}

func TestControlManualAppeal(t *testing.T) {
	e := setupGateway(t)
	id := e.userID(e.carol)
	change := func(status string) {
		u := e.user(id)["user"].(map[string]any)
		input := map[string]any{"version": u["version"], "status": status}
		if status == "disabled" {
			input["disabledReason"] = "自动管控规则「伪造」"
		}
		e.mustDo(e.admin, http.MethodPatch, "/api/admin/users/"+id, input, 200)
	}
	change("disabled")
	c := e.h.newClient()
	e.mustDo(c, http.MethodGet, appealPath, nil, 403)
	if loc := c.login("carol"); !strings.Contains(loc, "account_disabled") {
		t.Fatal(loc)
	}
	e.mustDo(c, http.MethodGet, "/api/me", nil, 401)
	e.mustDo(c, http.MethodGet, appealAdmin, nil, 401)
	state := e.mustDo(c, http.MethodGet, appealPath, nil, 200)
	form := appealInput(state["caseId"])
	e.mustDo(c, http.MethodPost, appealPath, appealInput("other"), 422)
	e.mustDo(c, http.MethodPost, appealPath, map[string]any{"caseId": state["caseId"]}, 422)
	// Independent verified browsers race to submit the same suspension.
	second := e.h.newClient()
	second.login("carol")
	codes := make(chan int, 2)
	for _, browser := range []*client{c, second} {
		go func() { resp, _ := browser.do(http.MethodPost, appealPath, form); codes <- resp.StatusCode }()
	}
	first, last := <-codes, <-codes
	if !(first == 202 && last == 409 || first == 409 && last == 202) {
		t.Fatalf("concurrent submit %d %d", first, last)
	}
	if err := e.app.FlushLogs(t.Context()); err != nil {
		t.Fatal(err)
	}
	other := e.h.newClient()
	other.login("carol")
	e.mustDo(other, http.MethodPost, appealPath, form, 409)
	got := e.mustDo(other, http.MethodGet, appealPath, nil, 200)
	if got["status"] != "manual" || got["report"] != nil {
		t.Fatal(got)
	}
	list := e.mustDo(e.admin, http.MethodGet, appealAdmin, nil, 200)
	row := list["items"].([]any)[0].(map[string]any)
	path := fmt.Sprintf("%s/%s/decision", appealAdmin, row["id"])
	approve := map[string]any{"decision": "approved"}
	change("active")
	change("disabled")
	if res := e.mustDo(e.admin, http.MethodPost, path, approve, 200); res["status"] != "closed" {
		t.Fatal(res)
	}
	if e.user(id)["user"].(map[string]any)["status"] != "disabled" {
		t.Fatal("stale appeal restored new ban")
	}
	c.login("carol")
	state = e.mustDo(c, http.MethodGet, appealPath, nil, 200)
	if state["caseId"] == form["caseId"] {
		t.Fatal("reused old case")
	}
	e.mustDo(c, http.MethodPost, appealPath, appealInput(state["caseId"]), 202)
	if err := e.app.FlushLogs(t.Context()); err != nil {
		t.Fatal(err)
	}
	row = e.mustDo(e.admin, http.MethodGet, appealAdmin, nil, 200)["items"].([]any)[0].(map[string]any)
	path = fmt.Sprintf("%s/%s/decision", appealAdmin, row["id"])
	e.mustDo(e.admin, http.MethodPost, path, approve, 200)
	e.mustDo(e.admin, http.MethodPost, path, approve, 409)
	if e.user(id)["user"].(map[string]any)["status"] != "active" {
		t.Fatal("admin approval not applied")
	}
}
