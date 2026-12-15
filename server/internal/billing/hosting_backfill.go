package billing

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"omnigate/internal/apperr"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
	"omnigate/internal/pricing"
	"omnigate/internal/protocol"
)

type hostingBackfillInput struct {
	From time.Time `json:"from"`
	To   time.Time `json:"to"`
}

type hostingBackfillResult struct {
	Recipient uuid.UUID `json:"recipient"`
	Matched   int       `json:"matched"`
	Credits   int       `json:"credits"`
	Amount    string    `json:"amount"`
}

type hostingRequest struct {
	id      string
	at      time.Time
	priceID uuid.UUID
	usage   protocol.Usage
}

func (h *Handler) hostingBackfill(w http.ResponseWriter, r *http.Request) {
	channelID, err := uuid.Parse(chi.URLParam(r, "channelId"))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound("渠道"))
		return
	}
	var in hostingBackfillInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if in.From.IsZero() || !in.From.Before(in.To) || in.To.After(h.svc.now()) || in.To.Sub(in.From) > 31*24*time.Hour {
		httpx.WriteError(w, r, apperr.Validation("请选择已结束的时间范围，最多 31 天", nil))
		return
	}
	dryRun := r.URL.Query().Get("dryRun") == "true"
	out, err := h.svc.backfillHosting(r.Context(), actor(r), meta(r), channelID, in, dryRun)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Service) backfillHosting(ctx context.Context, actor Actor, meta RequestMeta, channelID uuid.UUID, in hostingBackfillInput, dryRun bool) (hostingBackfillResult, error) {
	var out hostingBackfillResult
	var wallet *walletRow
	var total money.Amount
	err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
		var prefix, rawModels string
		var shareBPS int
		err := tx.QueryRow(ctx, `SELECT h.user_id,h.prefix,h.share_bps,h.public_models
   FROM channel_hosting h JOIN channels c ON c.id=h.channel_id JOIN users u ON u.id=c.owner_id
   WHERE h.channel_id=$1 AND c.scope='shared' AND u.role='system_admin'`, channelID).Scan(&out.Recipient, &prefix, &shareBPS, &rawModels)
		if db.IsNoRows(err) {
			return apperr.NotFound("托管渠道")
		}
		if err != nil {
			return err
		}
		var configuredAt time.Time
		err = tx.QueryRow(ctx, `SELECT created_at FROM audit_logs WHERE action='channel.hosting_configure' AND resource_id=$1
    ORDER BY created_at DESC,id DESC LIMIT 1`, channelID.String()).Scan(&configuredAt)
		if db.IsNoRows(err) || err == nil && in.From.Before(configuredAt) {
			return apperr.Validation("补发范围必须在当前托管配置生效之后", nil)
		}
		if err != nil {
			return err
		}
		var publicModels []string
		if err := json.Unmarshal([]byte(rawModels), &publicModels); err != nil {
			return err
		}
		requests, err := hostingRequests(ctx, tx, channelID, in, prefix, publicModels)
		if err != nil {
			return err
		}
		out.Matched = len(requests)
		if !dryRun && out.Matched > 0 {
			wallet, err = s.lockWallet(ctx, tx, out.Recipient, true)
			if err != nil {
				return err
			}
		}
		prices := make(map[uuid.UUID]*pricing.Price)
		for _, req := range requests {
			price := prices[req.priceID]
			if price == nil {
				price, err = pricing.ByID(ctx, tx, req.priceID)
				if err != nil {
					return err
				}
				prices[req.priceID] = price
			}
			base, err := price.ListAmount(req.usage)
			if err != nil {
				return err
			}
			expected, err := base.MulDiv(int64(shareBPS), 10000)
			if err != nil {
				return err
			}
			if expected <= 0 {
				continue
			}
			var delta money.Amount
			if dryRun {
				paid, _, err := hostingPaid(ctx, tx, req.id, out.Recipient)
				if err != nil {
					return err
				}
				delta = max(0, expected-paid)
			} else {
				delta, err = s.reconcileHosting(ctx, tx, wallet, req.id, channelID, expected, &actor.ID)
				if err != nil {
					return err
				}
			}
			if delta > 0 {
				out.Credits++
				total, err = total.Add(delta)
				if err != nil {
					return err
				}
			}
		}
		out.Amount = total.String()
		if dryRun || out.Credits == 0 {
			return nil
		}
		return s.audit(ctx, tx, actor, meta, "billing.hosting_backfill", "channel", channelID.String(), map[string]any{
			"recipient": out.Recipient, "from": in.From, "to": in.To, "matched": out.Matched, "credits": out.Credits, "amount": out.Amount,
		})
	})
	if err == nil && out.Credits > 0 && !dryRun {
		s.dispatch(ctx, wallet)
	}
	return out, err
}

func hostingRequests(ctx context.Context, q db.Querier, channelID uuid.UUID, in hostingBackfillInput, prefix string, publicModels []string) ([]hostingRequest, error) {
	rows, err := q.Query(ctx, `SELECT request_id,started_at,model,COALESCE(upstream_model,''),sell_price_id,
  input_tokens,output_tokens,cache_read_tokens,cache_write_tokens,image_input_tokens,image_count,
  audio_input_tokens,audio_output_tokens,audio_seconds,input_characters
  FROM request_logs WHERE channel_id=$1 AND started_at >= $2 AND started_at < $3
  AND channel_tier='platform' AND sell_price_id IS NOT NULL
  AND ((status_code BETWEEN 200 AND 399 AND error_class IS NULL) OR (status_code=499 AND error_class='client_closed'))
  ORDER BY started_at,request_id LIMIT 1001`, channelID, in.From.UTC(), in.To.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []hostingRequest
	scanned := 0
	for rows.Next() {
		scanned++
		if scanned > 1000 {
			return nil, apperr.Validation("单次补发最多扫描 1000 条请求，请缩小时间范围", nil)
		}
		var r hostingRequest
		var model, upstream string
		u := &r.usage
		if err := rows.Scan(&r.id, &r.at, &model, &upstream, &r.priceID, &u.Input, &u.Output, &u.CacheRead, &u.CacheWrite, &u.ImageInput, &u.Images, &u.AudioInput, &u.AudioOutput, &u.AudioSeconds, &u.Characters); err != nil {
			return nil, err
		}
		if strings.HasPrefix(upstream, prefix+"/") && slices.Contains(publicModels, prefix+"/"+model) {
			out = append(out, r)
		}
	}
	return out, rows.Err()
}
