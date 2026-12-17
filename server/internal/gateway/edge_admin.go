package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"omnigate/internal/apperr"
	"omnigate/internal/audit"
	"omnigate/internal/auth"
	"omnigate/internal/authz"
	"omnigate/internal/channel"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
	"omnigate/internal/platform/secretbox"
)

const edgeSettingsKey = "edge.nodes.v1"

// A nil override masks a deleted environment node, including after restart.
type edgeOverrides map[string]*EdgeNode
type edgeSnapshot struct {
	nodes     []EdgeNode
	version   int
	overrides edgeOverrides
	probes    edgeProbes
}

type EdgeManager struct {
	offers   chan reverseOffer
	pool     *db.DB
	box      *secretbox.Keyring
	audit    *audit.Recorder
	reg      *channel.Registry
	defaults []EdgeNode
	mu       sync.Mutex
	current  *edgeSnapshot
	expires  time.Time
}

func NewEdgeManager(pool *db.DB, box *secretbox.Keyring, rec *audit.Recorder, reg *channel.Registry, defaults []EdgeNode) *EdgeManager {
	return &EdgeManager{offers: make(chan reverseOffer, 32), pool: pool, box: box, audit: rec, reg: reg, defaults: defaults}
}

func (s *EdgeManager) load(ctx context.Context, q db.Querier) (*edgeSnapshot, error) {
	v := &edgeSnapshot{overrides: edgeOverrides{}}
	var raw []byte
	err := q.QueryRow(ctx, "SELECT value,version FROM system_settings WHERE key=$1", edgeSettingsKey).Scan(&raw, &v.version)
	if err == nil {
		var cipher string
		if err = json.Unmarshal(raw, &cipher); err != nil {
			return nil, err
		}
		plain, err := s.box.Open(cipher, edgeSettingsKey)
		if err != nil {
			return nil, err
		}
		if err = json.Unmarshal(plain, &v.overrides); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, db.ErrNoRows) {
		return nil, err
	}
	for _, n := range s.defaults {
		if _, ok := v.overrides[n.ID]; !ok {
			v.nodes = append(v.nodes, n)
		}
	}
	for _, n := range v.overrides {
		if n != nil {
			v.nodes = append(v.nodes, *n)
		}
	}
	sort.Slice(v.nodes, func(i, j int) bool { return v.nodes[i].ID < v.nodes[j].ID })
	return v, nil
}

func (s *EdgeManager) snapshot(ctx context.Context) (*edgeSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if time.Now().Before(s.expires) {
		return s.current, nil
	}
	v, err := s.load(ctx, s.pool)
	if err != nil {
		return nil, err
	}
	if s.current == nil || s.current.version != v.version {
		s.current = v
	}
	s.expires = time.Now().Add(3 * time.Second)
	return s.current, nil
}

func (s *EdgeManager) AdminRoutes(r chi.Router) {
	r.With(auth.Require(authz.SettingsWrite)).Get("/edges", s.list)
	r.With(auth.Require(authz.SettingsWrite)).Post("/edges", s.change)
	r.With(auth.Require(authz.SettingsWrite)).Put("/edges/{id}", s.change)
	r.With(auth.Require(authz.SettingsWrite)).Delete("/edges/{id}", s.change)
}

func edgeTarget(rt *channel.Runtime) *url.URL {
	if rt.Plugin != nil && (rt.Plugin.SignsRequests() || rt.Plugin.CustomProtocol()) {
		return nil
	}
	u, err := url.Parse(rt.BaseURL)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.User != nil || u.Hostname() == "" {
		return nil
	}
	return u
}

// Pin the scheme as well as the host. Legacy bare host grants are HTTPS.
func edgeHost(rt *channel.Runtime) string {
	if rt.Scope != authz.ScopePrivate && !rt.PlatformOwned() {
		return ""
	}
	u := edgeTarget(rt)
	if u == nil {
		return ""
	}
	if u.Scheme == "http" {
		return "http://" + u.Host
	}
	return u.Host
}

func (s *EdgeManager) PersonalNodes(ctx context.Context, rt *channel.Runtime) ([]string, error) {
	v, err := s.snapshot(ctx)
	if err != nil {
		return nil, err
	}
	ids := []string{}
	var host string
	if rt != nil {
		host = edgeHost(rt)
		if rt.Scope != authz.ScopePrivate || host == "" {
			return ids, nil
		}
	}
	for _, n := range v.nodes {
		if !n.Disabled && (n.AllChannels || (rt != nil && n.Channels[rt.ID] == host)) {
			ids = append(ids, n.ID)
		}
	}
	return ids, nil
}

func (s *EdgeManager) PersonalOptions(w http.ResponseWriter, r *http.Request) {
	var rt *channel.Runtime
	if raw := r.URL.Query().Get("channelId"); raw != "" {
		id, err := uuid.Parse(raw)
		c, ok := s.reg.Get(id)
		if err != nil || !ok || c.Owner.ID != auth.PrincipalFrom(r.Context()).UserID || c.Scope != authz.ScopePrivate {
			httpx.WriteJSON(w, 200, map[string]any{"items": []string{}})
			return
		}
		rt = c
	}
	ids, err := s.PersonalNodes(r.Context(), rt)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": ids})
}

func (s *EdgeManager) list(w http.ResponseWriter, r *http.Request) {
	v, err := s.snapshot(r.Context())
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	channels := []map[string]string{}
	for _, rt := range s.reg.All() {
		if h := edgeHost(rt); h != "" {
			channels = append(channels, map[string]string{"id": rt.ID.String(), "name": rt.Name, "host": h, "scope": string(rt.Scope), "owner": rt.Owner.DisplayName})
		}
	}
	statuses := v.statuses(r.URL.Query().Get("refresh") == "1")
	items := []map[string]any{}
	for i, n := range v.nodes {
		_, managed := v.overrides[n.ID]
		items = append(items, map[string]any{"id": n.ID, "baseUrl": n.BaseURL, "channels": n.Channels, "allChannels": n.AllChannels, "enabled": !n.Disabled, "transport": n.Transport, "udpPort": n.UDPPort, "managed": managed, "status": statuses[i]})
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": items, "version": v.version, "channels": channels})
}

type edgeInput struct {
	Transport           string
	UDPPort             int
	AllChannels         *bool
	ID, BaseURL, Secret string
	ChannelIDs          []uuid.UUID
	Enabled             bool
	Version             int
}

func (s *EdgeManager) change(w http.ResponseWriter, r *http.Request) {
	var in edgeInput
	if r.Method == http.MethodDelete {
		var err error
		in.Version, err = strconv.Atoi(r.URL.Query().Get("version"))
		if err != nil {
			httpx.WriteError(w, r, apperr.Validation("缺少版本号", nil))
			return
		}
	} else if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if r.Method != http.MethodPost {
		in.ID = chi.URLParam(r, "id")
	}
	p := auth.PrincipalFrom(r.Context())
	ctx := r.Context()
	err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
		v, err := s.load(ctx, tx)
		if err != nil {
			return err
		}
		if v.version != in.Version {
			return apperr.VersionConflict()
		}
		var old *EdgeNode
		for i := range v.nodes {
			if v.nodes[i].ID == in.ID {
				old = &v.nodes[i]
			}
		}
		if r.Method == http.MethodPost && old != nil {
			return apperr.Validation("节点 ID 已存在", nil)
		}
		if r.Method != http.MethodPost && old == nil {
			return apperr.NotFound("边缘节点")
		}
		action := "edge.delete"
		if r.Method == http.MethodDelete {
			delete(v.overrides, in.ID)
			for _, n := range s.defaults {
				if n.ID == in.ID {
					v.overrides[in.ID] = nil
				}
			}
		} else {
			action = "edge.create"
			if !validTransport(in.Transport, in.UDPPort) {
				return apperr.Validation("请选择有效的传输模式和 UDP 端口", nil)
			}
			all := len(in.ChannelIDs) == 0
			if in.AllChannels != nil {
				all = *in.AllChannels
			}
			n := &EdgeNode{Transport: in.Transport, UDPPort: in.UDPPort, AllChannels: all, ID: in.ID, BaseURL: strings.TrimSuffix(strings.TrimSpace(in.BaseURL), "/"), Secret: in.Secret, Disabled: !in.Enabled, Channels: map[uuid.UUID]string{}}
			if old != nil {
				action = "edge.update"
				if n.Secret == "" {
					n.Secret = old.Secret
				}
			}
			if !nodeName.MatchString(n.ID) || n.ID == "master" {
				return apperr.Validation("节点 ID 仅允许 1 至 48 位字母、数字、短横线和下划线，不能使用 master", nil)
			}
			if !validEdgeBase(n.BaseURL) {
				return apperr.Validation("请填写以 /v1 结尾的 HTTPS 地址", nil)
			}
			if len(n.Secret) < 32 || len(n.Secret) > 512 || strings.IndexFunc(n.Secret, func(c rune) bool { return c < 33 || c > 126 }) >= 0 {
				return apperr.Validation("节点密钥应为 32 至 512 位可打印 ASCII 字符，不能含空格", nil)
			}
			for _, other := range v.nodes {
				if other.ID != n.ID && (strings.EqualFold(other.BaseURL, n.BaseURL) || other.Secret == n.Secret) {
					return apperr.Validation("节点地址或密钥重复", nil)
				}
			}
			if n.AllChannels && len(in.ChannelIDs) > 0 {
				return apperr.Validation("全部渠道和指定渠道不能同时设置", nil)
			}
			for _, id := range in.ChannelIDs {
				rt, ok := s.reg.Get(id)
				if !ok || edgeHost(rt) == "" {
					return apperr.Validation("请选择支持 Edge 的渠道", nil)
				}
				n.Channels[id] = edgeHost(rt)
			}
			if !n.AllChannels && len(n.Channels) == 0 {
				return apperr.Validation("请选择渠道或明确授权全部符合条件的渠道", nil)
			}
			v.overrides[n.ID] = n
		}
		b, err := json.Marshal(v.overrides)
		if err != nil {
			return err
		}
		cipher, err := s.box.Seal(b, edgeSettingsKey)
		if err != nil {
			return err
		}
		raw, _ := json.Marshal(cipher)
		stmt := "INSERT INTO system_settings(key,value,version,updated_at,updated_by) VALUES ($1,$2,1,$3,$4) ON CONFLICT(key) DO NOTHING"
		args := []any{edgeSettingsKey, raw, time.Now().UTC(), p.UserID}
		if v.version != 0 {
			stmt = "UPDATE system_settings SET value=$2,version=version+1,updated_at=$3,updated_by=$4 WHERE key=$1 AND version=$5"
			args = append(args, v.version)
		}
		tag, err := tx.Exec(ctx, stmt, args...)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return apperr.VersionConflict()
		}
		return s.audit.Record(ctx, tx, audit.Entry{ActorID: &p.UserID, ActorName: &p.Name, Action: action, ResourceType: "edge", Metadata: map[string]any{"node": in.ID, "transport": in.Transport, "udpPort": in.UDPPort, "channels": in.ChannelIDs, "allChannels": len(in.ChannelIDs) == 0 && action != "edge.delete", "enabled": in.Enabled, "secretChanged": in.Secret != "", "version": v.version + 1}})
	})
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	s.mu.Lock()
	s.expires = time.Time{}
	s.mu.Unlock()
	httpx.WriteJSON(w, 200, map[string]int{"version": in.Version + 1})
}
