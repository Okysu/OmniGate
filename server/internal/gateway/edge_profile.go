package gateway

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"sync"

	"omnigate/internal/plugin"
	"omnigate/internal/plugin/engine"
)

// Profiles contain no request headers, target URL, tickets or API keys.
// Master still authorizes every attempt and sends its final URL and headers.
type edgeProfile struct {
	Timeout        int
	Gzip           bool
	MaxTokensField string
	Transform      string `json:",omitempty"`
}

func (p edgeProfile) version() string {
	b, _ := json.Marshal(p)
	sum := sha256.Sum256(b)
	return base64.RawURLEncoding.EncodeToString(sum[:])
}

type profileCache struct {
	mu      sync.Mutex
	entries map[string]edgeProfile
}

// Pin a small snapshot per turn. An eviction during a concurrent call must
// never make the version advertised to Master disappear.
func (c *profileCache) snapshot(m *edgeMeta) map[string]edgeProfile {
	c.mu.Lock()
	defer c.mu.Unlock()
	known := make(map[string]edgeProfile, len(c.entries))
	m.ProfilesV1 = true
	for id, p := range c.entries {
		known[id] = p
		m.Known = append(m.Known, id)
	}
	return known
}
func (j *edgeJob) syncProfile(m edgeMeta, bundle string) {
	if !m.ProfilesV1 {
		return
	}
	p := edgeProfile{j.Timeout, j.GzipRequests, j.MaxTokensField, bundle}
	j.ProfileID = p.version()
	if !slices.Contains(m.Known, j.ProfileID) {
		j.Profile = &p
	}
	j.Timeout, j.GzipRequests, j.MaxTokensField = 0, false, ""
}
func (c *profileCache) apply(j *edgeJob, known map[string]edgeProfile, e *engine.Engine) error {
	if j.ProfileID == "" {
		return nil
	}
	p, ok := known[j.ProfileID]
	if j.Profile != nil {
		p = *j.Profile
		ok = p.version() == j.ProfileID
	}
	if !ok {
		return errors.New("invalid edge profile")
	}
	if p.Transform != "" {
		loaded, err := plugin.EdgeTransform(e, p.Transform)
		if err != nil {
			return err
		}
		j.hook = loaded
	}
	if j.Profile != nil {
		c.mu.Lock()
		if len(c.entries) >= 32 || c.entries == nil {
			c.entries = map[string]edgeProfile{}
		}
		c.entries[j.ProfileID] = p
		c.mu.Unlock()
	}
	j.Timeout, j.GzipRequests, j.MaxTokensField = p.Timeout, p.Gzip, p.MaxTokensField
	return nil
}
