package auth

import (
	"encoding/json"
	"net/http"
	"time"

	"github.com/google/uuid"
	"golang.org/x/oauth2"
	"omnigate/internal/apperr"
	"omnigate/internal/audit"
	"omnigate/internal/identity"
	"omnigate/internal/platform/httpx"
)

const profilePath = "/console/settings/profile"

type linkIntent struct {
	User, Session                 uuid.UUID
	Source, Target, SourceSubject string
	Verified                      *identity.External
}

func (h *Handler) startLink(w http.ResponseWriter, r *http.Request) {
	var req struct{ Source, Target string }
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	source := h.providers[req.Source]
	if source == nil || h.providers[req.Target] == nil {
		httpx.WriteError(w, r, apperr.Validation("请选择已配置的登录方式", nil))
		return
	}
	p := PrincipalFrom(r.Context())
	link := &linkIntent{User: p.UserID, Session: p.SessionID, Source: req.Source, Target: req.Target}
	h.linkChallenge(w, r, source, link, true)
}
func (h *Handler) linkChallenge(w http.ResponseWriter, r *http.Request, p Provider, link *linkIntent, asJSON bool) {
	h.beginOAuth(w, r, p, oauthState{Provider: p.ID(), State: randString(), Nonce: randString(), Verifier: oauth2.GenerateVerifier(), Expires: time.Now().Add(stateTTL).Unix(), Link: link}, asJSON)
}
func (h *Handler) linkCallback(w http.ResponseWriter, r *http.Request, st *oauthState, ext identity.External) {
	l := st.Link
	c, err := r.Cookie(SessionCookie)
	if err != nil {
		httpx.WriteError(w, r, apperr.Unauthenticated())
		return
	}
	p, _, err := h.svc.Authenticate(r.Context(), c.Value)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if p == nil || l.User != p.UserID || l.Session != p.SessionID || ext.Subject == "" || ext.Provider != st.Provider {
		httpx.WriteError(w, r, apperr.Forbidden())
		return
	}
	if l.SourceSubject == "" {
		u, err := h.svc.store.FindByIdentity(r.Context(), ext.Provider, ext.Subject)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if u == nil || u.ID != p.UserID || ext.Provider != l.Source {
			http.Redirect(w, r, profilePath+"?link=mismatch", http.StatusFound)
			return
		}
		l.SourceSubject = ext.Subject
		provider := h.providers[l.Target]
		if provider == nil {
			h.fail(w, r, "unknown_provider")
			return
		}
		h.linkChallenge(w, r, provider, l, false)
		return
	}
	if ext.Provider != l.Target {
		httpx.WriteError(w, r, apperr.Forbidden())
		return
	}
	l.Verified = &ext
	raw, err := json.Marshal(oauthState{Link: l, Expires: st.Expires})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	sealed, err := h.stateBox.Seal(raw, stateCookie)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: stateCookie, Value: sealed, Path: "/api/auth/", HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteLaxMode, MaxAge: int(stateTTL.Seconds())})
	http.Redirect(w, r, profilePath+"?link=confirm", http.StatusFound)
}
func (h *Handler) verifiedLink(r *http.Request) (*linkIntent, error) {
	p := PrincipalFrom(r.Context())
	st, err := h.readState(r)
	if err != nil || st.Link == nil || st.Link.Verified == nil || st.Link.Session != p.SessionID || st.Link.User != p.UserID {
		return nil, apperr.Forbidden()
	}
	return st.Link, nil
}
func (h *Handler) pendingLink(w http.ResponseWriter, r *http.Request) {
	l, err := h.verifiedLink(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	e := l.Verified
	label := e.Login
	if label == "" {
		label = e.Email
	}
	if label == "" {
		label = e.Subject
	}
	httpx.WriteJSON(w, 200, map[string]string{"provider": e.Provider, "account": label})
}
func (h *Handler) confirmLink(w http.ResponseWriter, r *http.Request) {
	l, err := h.verifiedLink(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	cookie, err := r.Cookie(SessionCookie)
	if err != nil {
		httpx.WriteError(w, r, apperr.Unauthenticated())
		return
	}
	token, err := newToken()
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	expires, err := h.svc.store.LinkVerified(r.Context(), l.User, l.Session, l.Source, l.SourceSubject, *l.Verified, cookie.Value, token, h.svc.now())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: SessionCookie, Value: token, Path: "/", Expires: expires, HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteLaxMode})
	_ = h.svc.audit.Record(r.Context(), nil, audit.Entry{ActorID: &l.User, Action: "workspace.link", ResourceType: "identity", RequestID: httpx.RequestID(r.Context()), Metadata: map[string]any{"provider": l.Target}})
	h.clearLink(w, r)
}

func (h *Handler) clearLink(w http.ResponseWriter, _ *http.Request) {
	http.SetCookie(w, &http.Cookie{Name: stateCookie, Path: "/api/auth/", MaxAge: -1, HttpOnly: true, Secure: h.secure, SameSite: http.SameSiteLaxMode})
	w.WriteHeader(204)
}
func (h *Handler) switchWorkspace(w http.ResponseWriter, r *http.Request) {
	var req struct{ WorkspaceID uuid.UUID }
	if err := httpx.DecodeJSON(r, &req); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	p := PrincipalFrom(r.Context())
	if err := h.svc.store.SwitchWorkspace(r.Context(), p.UserID, p.SessionID, req.WorkspaceID, h.svc.now()); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.WriteHeader(204)
}
