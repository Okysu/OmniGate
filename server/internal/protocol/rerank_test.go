package protocol

import "testing"

func TestRerankUsage(t *testing.T) {
	for _, tc := range []struct {
		body              string
		input             int64
		reported, invalid bool
	}{
		{`{"results":[],"meta":{"billed_units":{"input_tokens":9}},"usage":{"total_tokens":12}}`, 9, true, false},
		{`{"results":[],"usage":{"prompt_tokens":3,"total_tokens":3}}`, 3, true, false},
		{`{"results":[],"meta":{"billed_units":{"search_units":1}}}`, 0, false, false},
		{`{"results":[],"usage":{"total_tokens":0}}`, 0, true, false},
		{`{"results":[],"usage":{"total_tokens":-1}}`, 0, false, true},
		{`{"id":"incomplete"}`, 0, false, true},
	} {
		u, ok, err := UsageFromRerankResponse([]byte(tc.body))
		if u.Input != tc.input || u.Output != 0 || ok != tc.reported || (err != nil) != tc.invalid {
			t.Errorf("%s: %+v, %t, %v", tc.body, u, ok, err)
		}
	}
}
