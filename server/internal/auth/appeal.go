package auth

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/platform/httpx"
)

const appealCookie = "og_appeal"
const appealPath = "/api/auth/appeal"

type AppealTicket struct {
	Login   uuid.UUID
	User    uuid.UUID
	Case    string
	Expires int64
}

func (h *Handler) clearAppealCookie(w http.ResponseWriter) {
	http.SetCookie(w, &http.Cookie{Name: appealCookie, Path: appealPath, MaxAge: -1, HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteStrictMode})
}

// Issued only after an identity provider authenticated a disabled login.
// Never mint a session or accept a user ID from the appeal form.
func (h *Handler) setAppealCookie(w http.ResponseWriter, r *http.Request, login uuid.UUID) {
	h.clearAppealCookie(w)
	now := time.Now().UTC()
	user, key, err := h.svc.store.ActiveSuspension(r.Context(), login, now)
	if err != nil {
		return
	}
	raw, _ := json.Marshal(AppealTicket{login, user, key, now.Add(30 * time.Minute).Unix()})
	token, err := h.stateBox.Seal(raw, appealCookie)
	if err != nil {
		return
	}
	http.SetCookie(w, &http.Cookie{Name: appealCookie, Path: appealPath, Value: token, MaxAge: 1800, HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteStrictMode})
}

func (h *Handler) Appeal(next func(http.ResponseWriter, *http.Request, AppealTicket)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		var ticket AppealTicket
		if c, err := r.Cookie(appealCookie); err == nil {
			raw, err := h.stateBox.Open(c.Value, appealCookie)
			if err == nil && json.Unmarshal(raw, &ticket) == nil && ticket.Expires > time.Now().Unix() {
				next(w, r, ticket)
				return
			}
		}
		httpx.WriteError(w, r, apperr.New(apperr.KindForbidden, "appeal_expired", "请重新使用原登录方式验证身份"))
	}
}
