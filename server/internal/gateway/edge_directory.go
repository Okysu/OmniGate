package gateway

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/platform/netguard"
)

func validEdgeBase(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && raw == "https://"+u.Host+"/v1"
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
func online(ctx context.Context, c *http.Client, n EdgeNode) bool {
	nonce := uuid.NewString()
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimSuffix(n.BaseURL, "/v1")+"/healthz?nonce="+nonce, nil)
	if err != nil {
		return false
	}
	req.Header.Set("X-Edge-Challenge", proof(n.Secret, "probe:"+nonce))
	res, err := c.Do(req)
	if err != nil {
		return false
	}
	defer res.Body.Close()
	return res.StatusCode == 200 && hmac.Equal([]byte(res.Header.Get("X-Edge-Proof")), []byte(proof(n.Secret, nonce)))
}

func EdgeDirectory(master string, nodes []EdgeNode) http.HandlerFunc {
	c := &http.Client{Transport: netguard.NewTransport(netguard.Options{}), CheckRedirect: netguard.NoRedirect, Timeout: 4 * time.Second}
	var mu sync.Mutex
	var until time.Time
	var list []endpoint
	return func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		if time.Now().After(until) {
			visible := make([]bool, len(nodes))
			var wg sync.WaitGroup
			for i, n := range nodes {
				if n.BaseURL == "" {
					continue
				}
				wg.Add(1)
				go func() { defer wg.Done(); visible[i] = online(context.Background(), c, n) }()
			}
			wg.Wait()
			list = []endpoint{{"master", strings.TrimSuffix(master, "/") + "/v1"}}
			for i, n := range nodes {
				if visible[i] {
					list = append(list, endpoint{n.ID, n.BaseURL})
				}
			}
			until = time.Now().Add(20 * time.Second)
		}
		items := list
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	}
}
