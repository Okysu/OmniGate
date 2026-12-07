package protocol

import (
	"encoding/json"
	"errors"
)

// UsageFromRerankResponse reads token counts from Jina and Cohere compatible
// responses. Search units and returned document counts are not tokens.
func UsageFromRerankResponse(body []byte) (Usage, bool, error) {
	var response struct {
		Results []json.RawMessage `json:"results"`
		Usage   struct {
			Prompt *int64 `json:"prompt_tokens"`
			Total  *int64 `json:"total_tokens"`
			Input  *int64 `json:"input_tokens"`
		} `json:"usage"`
		Meta struct {
			BilledUnits struct {
				Input *int64 `json:"input_tokens"`
			} `json:"billed_units"`
		} `json:"meta"`
	}
	if err := json.Unmarshal(body, &response); err != nil {
		return Usage{}, false, err
	}
	if response.Results == nil {
		return Usage{}, false, errors.New("rerank response missing results array")
	}
	for _, n := range []*int64{response.Meta.BilledUnits.Input, response.Usage.Input, response.Usage.Prompt, response.Usage.Total} {
		if n != nil {
			if *n < 0 {
				return Usage{}, false, errors.New("negative rerank usage")
			}
			return Usage{Input: *n}, true, nil
		}
	}
	return Usage{}, false, nil
}
