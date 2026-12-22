package control

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
)

// A second clip must not splice a developer or tool tail into user text.
func clipEvidence(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	if first, rest, ok := strings.Cut(s, "\n"); ok && strings.HasPrefix(first, "user: ") {
		if utf8.RuneCountInString(first)+20 >= n {
			return ends(first, n)
		}
		remaining := n - utf8.RuneCountInString(first) - 1
		if utf8.RuneCountInString(rest) > remaining {
			return first + "\n" + string([]rune(rest)[:remaining-1]) + "…"
		}
	}
	return ends(s, n)
}

func prepareEvidence(items []reviewItem, budget int) int {
	if len(items) == 0 {
		return 0
	}
	if budget <= 0 {
		budget = defaultReviewChars
	}
	// Reserve up to a third of the window for distinct directive samples.
	// Repeated tool turns point back to one sample, leaving room for replies.
	firstInstruction := map[string]string{}
	for i := range items {
		it := &items[i]
		if sample := it.meta.Instruction; sample != "" {
			if id, ok := firstInstruction[sample]; ok && id != "" {
				it.SameInstruction = id
			} else {
				firstInstruction[sample] = it.RequestID
				it.Instruction = sample
			}
		}
	}
	share := budget / 3 / max(1, len(firstInstruction))
	for i := range items {
		it := &items[i]
		if it.Instruction != "" {
			it.Instruction = instructionPrefix(it.Instruction, share)
			budget -= utf8.RuneCountInString(it.Instruction)
		}
	}
	per := budget / len(items)
	bodies, turns := map[string]string{}, map[string]string{}
	duplicates := 0
	for i := range items {
		it := &items[i]
		it.Tool = it.meta.Tool
		if k := it.meta.Body; k != "" {
			if first := bodies[k]; first != "" {
				it.DuplicateOf = first
				duplicates++
			} else {
				bodies[k] = it.RequestID
			}
		}
		if k := it.meta.Turn; k != "" {
			if first := turns[k]; first != "" {
				it.SameTurn = first
			} else {
				turns[k] = it.RequestID
			}
		}
		resp := min(per/3, utf8.RuneCountInString(it.Response))
		it.Truncated = it.meta.Truncated || (it.Instruction != "" && it.Instruction != it.meta.Instruction) || utf8.RuneCountInString(it.Response) > resp || utf8.RuneCountInString(it.Excerpt) > per-resp
		if resp > 0 {
			it.Response = ends(it.Response, resp)
		}
		it.Excerpt = clipEvidence(it.Excerpt, per-resp)
	}
	return duplicates
}

func instructionPrefix(text string, n int) string {
	if n <= 0 {
		return ""
	}
	if utf8.RuneCountInString(text) <= n {
		return text
	}
	return string([]rune(text)[:n-1]) + "…"
}

// Store the exact order, metadata and clipping lengths, not another copy of
// user content. Expiring/deleting a source event also removes its evidence.
type manifestEntry struct {
	Item             reviewItem `json:"item"`
	InputChars       int        `json:"inputChars"`
	OutputChars      int        `json:"outputChars"`
	InstructionChars int        `json:"instructionChars,omitempty"`
}
type manifest struct {
	Window  int             `json:"window"`
	Hash    string          `json:"hash"`
	Entries []manifestEntry `json:"entries"`
}

func evidenceManifest(items []reviewItem, window int, evidence string) string {
	m := manifest{Window: window, Hash: digest([]byte(evidence))}
	for _, it := range items {
		e := manifestEntry{it, utf8.RuneCountInString(it.Excerpt), utf8.RuneCountInString(it.Response), utf8.RuneCountInString(it.Instruction)}
		e.Item.Instruction = ""
		e.Item.Excerpt, e.Item.Response = "", ""
		m.Entries = append(m.Entries, e)
	}
	b, _ := json.Marshal(m)
	return string(b)
}

func (s *Service) getEvidence(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	missing := func() { httpx.WriteError(w, r, apperr.NotFound("复审证据未保存或原始记录已清理")) }
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		missing()
		return
	}
	evidence, err := s.readEvidence(r.Context(), id)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, json.RawMessage(evidence))
}
func (s *Service) readEvidence(ctx context.Context, id uuid.UUID) (string, error) {
	missing := apperr.NotFound("复审证据未保存或原始记录已清理")
	var raw string
	err := s.pool.QueryRow(ctx, `SELECT review_input FROM control_events WHERE id=$1`, id).Scan(&raw)
	if db.IsNoRows(err) {
		return "", missing
	}
	if err != nil {
		return "", err
	}
	var m manifest
	if json.Unmarshal([]byte(raw), &m) != nil || len(m.Entries) == 0 {
		return "", missing
	}
	args := []any{}
	marks := []string{}
	for _, e := range m.Entries {
		eventID, err := uuid.Parse(e.Item.EventID)
		if err != nil {
			return "", missing
		}
		args = append(args, eventID)
		marks = append(marks, fmt.Sprintf("$%d", len(args)))
	}
	rows, err := s.pool.Query(ctx, `SELECT id,excerpt,response_excerpt,evidence_meta FROM control_events WHERE id IN (`+strings.Join(marks, ",")+")", args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	type content struct{ input, output, metadata string }
	found := map[string]content{}
	for rows.Next() {
		var key uuid.UUID
		var c content
		if err := rows.Scan(&key, &c.input, &c.output, &c.metadata); err != nil {
			return "", err
		}
		found[key.String()] = c
	}
	if err := rows.Err(); err != nil {
		return "", err
	}
	items := make([]reviewItem, 0, len(m.Entries))
	for _, e := range m.Entries {
		c, ok := found[e.Item.EventID]
		if !ok {
			return "", missing
		}
		e.Item.Excerpt = clipEvidence(c.input, e.InputChars)
		if e.InstructionChars > 0 {
			var meta evidenceMeta
			if json.Unmarshal([]byte(c.metadata), &meta) != nil {
				return "", missing
			}
			e.Item.Instruction = instructionPrefix(meta.Instruction, e.InstructionChars)
		}
		if e.OutputChars > 0 {
			e.Item.Response = ends(c.output, e.OutputChars)
		}
		items = append(items, e.Item)
	}
	evidence := reviewEvidence(items, m.Window)
	if digest([]byte(evidence)) != m.Hash {
		return "", missing
	}
	return evidence, nil
}
