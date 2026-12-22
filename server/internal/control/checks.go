package control

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
)

type comparison struct {
	Truncated bool          `json:"truncated,omitempty"`
	RequestID string        `json:"requestId"`
	Version   int           `json:"version"`
	Results   []checkResult `json:"results"`
	CreatedAt time.Time     `json:"createdAt"`
}

func (s *Service) storeChecks(p snapshot, requestID string, results []checkResult) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	raw, err := json.Marshal(results)
	if err != nil {
		return
	}
	err = db.InTx(ctx, s.pool, func(tx db.Tx) error {
		_, err := tx.Exec(ctx, `INSERT INTO control_checks(id,request_id,config_version,results,created_at) VALUES($1,$2,$3,$4,$5)`, uuid.Must(uuid.NewV7()), requestID, p.Version, string(raw), time.Now().UTC())
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `DELETE FROM control_checks WHERE id < (SELECT id FROM control_checks ORDER BY id DESC LIMIT 1 OFFSET $1)`, p.Keep-1)
		return err
	})
	if err != nil {
		slog.Warn("control check statistics unavailable", "error", err)
	}
}
func (s *Service) listChecks(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	rows, err := s.pool.Query(r.Context(), `SELECT request_id,config_version,results,created_at FROM control_checks ORDER BY created_at DESC,id DESC LIMIT 500`)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer rows.Close()
	items := []comparison{}
	for rows.Next() {
		var item comparison
		var raw string
		if err = rows.Scan(&item.RequestID, &item.Version, &raw, &item.CreatedAt); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if err = json.Unmarshal([]byte(raw), &item.Results); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		items = append(items, item)
	}
	if err = rows.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": items})
}

func snapshotText(snap Snapshot) string {
	if !snap.Truncated {
		return Extract(snap.Payload)
	}
	var partial struct {
		Text string `json:"text"`
	}
	if json.Unmarshal(snap.Payload, &partial) != nil {
		return ""
	}
	return partial.Text
}

func (s *Service) replay(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var input struct {
		EventID uuid.UUID `json:"eventId"`
		BatchID uuid.UUID `json:"batchId"`
	}
	if err := httpx.DecodeJSON(r, &input); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p, err := s.load(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if len(p.Providers) == 0 {
		httpx.WriteError(w, r, apperr.Validation("请先保存供应商配置", nil))
		return
	}
	snap, err := s.snapshotForEvent(r.Context(), input.EventID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if snap.LegacyShared {
		httpx.WriteError(w, r, apperr.Validation("历史快照不完整或来源无法核验", nil))
		return
	}
	full := snapshotText(snap)
	if full == "" {
		httpx.WriteError(w, r, apperr.Validation("无可审核文本", nil))
		return
	}
	select {
	case s.reviewSlots <- struct{}{}:
		defer func() { <-s.reviewSlots }()
	default:
		httpx.WriteError(w, r, apperr.New(apperr.KindConflict, "review_busy", "复核繁忙，请稍后再试"))
		return
	}
	sample := checkInput{jev: fit(full), sample: providerText(snap.Payload, full)}
	if !snap.Truncated {
		var user, key, channel uuid.UUID
		var rule string
		if err := s.pool.QueryRow(r.Context(), `SELECT user_id,key_id,channel_id,rule_id FROM control_events WHERE id=$1`, input.EventID).Scan(&user, &key, &channel, &rule); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if input.BatchID == uuid.Nil {
			input.BatchID = uuid.New()
		}
		sample.scope = input.BatchID.String() + "/" + user.String() + "/" + key.String() + "/" + channel.String() + "/" + rule + "/" + snap.Dialect + "/" + snap.Model
		sample.body = snap.Payload
		sample.replayCache = &s.replayDeltas
	}
	results := s.checks(r.Context(), p, sample, false, false)
	results = append(results, s.checks(r.Context(), p, sample, true, false)...)
	httpx.WriteJSON(w, 200, comparison{Truncated: snap.Truncated, RequestID: snap.RequestID, Version: p.Version, CreatedAt: time.Now().UTC(), Results: results})
}
