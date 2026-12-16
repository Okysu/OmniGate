package gateway

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/platform/netguard"
)

func validEdgeBase(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.RawPath != "" || u.RawQuery != "" || u.Fragment != "" || raw != "https://"+u.Host+u.Path {
		return false
	}
	return u.Path == "/v1" || (strings.HasPrefix(u.Path, "/") && strings.HasSuffix(u.Path, "/v1") && validSitePrefix(strings.TrimSuffix(strings.TrimPrefix(u.Path, "/"), "/v1")))
}

func proof(secret, nonce string) string {
	m := hmac.New(sha256.New, []byte(secret))
	m.Write([]byte("edge-health-v1:" + nonce))
	return hex.EncodeToString(m.Sum(nil))
}

type endpoint struct {
	ID   string `json:"id"`
	Base string `json:"baseUrl"`
}

// Probe only operator-configured public URLs. A stale DNS record or another
// tenant on a recycled port must not be advertised to clients.
type edgeStatus struct {
	Traffic   *edgeTraffic `json:"traffic,omitempty"`
	Online    bool         `json:"online"`
	Latency   *int64       `json:"latencyMs"`
	Pending   *int         `json:"pending"`
	CheckedAt time.Time    `json:"checkedAt"`
}
type edgeProbes struct {
	mu     sync.Mutex
	until  time.Time
	values []edgeStatus
}

func probe(ctx context.Context, c *http.Client, n EdgeNode) edgeStatus {
	result := edgeStatus{CheckedAt: time.Now().UTC()}
	if n.BaseURL == "" {
		return result
	}
	nonce := uuid.NewString()
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(n.BaseURL, "/v1")+"/healthz?nonce="+nonce, nil)
	if err != nil {
		return result
	}
	req.Header.Set("X-Edge-Challenge", proof(n.Secret, "probe:"+nonce))
	res, err := c.Do(req)
	if err != nil {
		return result
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || !hmac.Equal([]byte(res.Header.Get("X-Edge-Proof")), []byte(proof(n.Secret, nonce))) {
		return result
	}
	ms := time.Since(result.CheckedAt).Milliseconds()
	result.Online = true
	result.Traffic = readTraffic(res.Header, n.Secret, nonce)
	if n.Transport == "quic" && (result.Traffic == nil || result.Traffic.QUIC == nil) {
		result.Online = false
	}
	result.Latency = &ms
	raw := res.Header.Get("X-Edge-Pending")
	if count, err := strconv.Atoi(raw); err == nil && count >= 0 && hmac.Equal([]byte(res.Header.Get("X-Edge-Queue-Proof")), []byte(proof(n.Secret, "queue:"+nonce+":"+raw))) {
		result.Pending = &count
	}
	return result
}

var probeClient = &http.Client{Transport: netguard.NewTransport(netguard.Options{}), CheckRedirect: netguard.NoRedirect, Timeout: 4 * time.Second}

func (v *edgeSnapshot) statuses(force bool) []edgeStatus {
	p := &v.probes
	p.mu.Lock()
	defer p.mu.Unlock()
	if time.Now().Before(p.until) && !force {
		return p.values
	}
	values := make([]edgeStatus, len(v.nodes))
	var wg sync.WaitGroup
	for i, n := range v.nodes {
		wg.Add(1)
		go func() { defer wg.Done(); values[i] = probe(context.Background(), probeClient, n) }()
	}
	wg.Wait()
	p.values = values
	p.until = time.Now().Add(4 * time.Second)
	return values
}
func (s *EdgeManager) Directory(master string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		items := []endpoint{{"master", strings.TrimSuffix(master, "/") + "/v1"}}
		if v, err := s.snapshot(r.Context()); err == nil {
			statuses := v.statuses(false)
			for i, n := range v.nodes {
				if !n.Disabled && statuses[i].Online {
					items = append(items, endpoint{n.ID, n.BaseURL})
				}
			}
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	}
}
