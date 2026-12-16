package gateway

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"path/filepath"
	"regexp"
	"strings"

	"omnigate/internal/platform/netguard"
)

type edgeSite struct {
	Prefix string `json:"prefix,omitempty"`
	Host   string `json:"host"`
	Master string `json:"master"`
	ID     string `json:"id"`
	Secret string `json:"secret"`
}
type edgeSites map[string]*worker

var siteHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)*$`)

func newEdgeSites(primary edgeSite, extra, root string) (edgeSites, error) {
	configs := []edgeSite{primary}
	if extra != "" {
		var others []edgeSite
		if json.Unmarshal([]byte(extra), &others) != nil || len(others) == 0 {
			return nil, errors.New("invalid OMNIGATE_EDGE_EXTRA_MASTERS array")
		}
		configs = append(configs, others...)
	}
	sites := make(edgeSites)
	secrets := map[string]bool{}
	masters := map[string]bool{}
	slots := make(chan struct{}, 16)
	for i, c := range configs {
		host := strings.ToLower(c.Host)
		if !(len(configs) == 1 && host == "") && (!siteHost.MatchString(host) || len(host) > 253) {
			return nil, errors.New("multi-master requires OMNIGATE_EDGE_HOST and a valid host per site")
		}
		w, err := NewEdgeHandler(c.Master, c.ID, c.Secret, netguard.NewTransport(netguard.Options{}), nil)
		if err != nil {
			return nil, err
		}
		if c.Prefix != "" {
			if host == "" || !validSitePrefix(c.Prefix) {
				return nil, errors.New("invalid edge site prefix")
			}
			host += "/" + c.Prefix
		}
		if sites[host] != nil || secrets[c.Secret] || masters[w.master] {
			return nil, errors.New("duplicate edge host, secret or master")
		}
		secrets[c.Secret], masters[w.master] = true, true
		w.preferH2 = true
		w.slots = slots
		// Keep the original queue in place during single -> multi upgrades.
		w.dir = root
		if i != 0 {
			w.dir = filepath.Join(root, fmt.Sprintf("site-%x", sha256.Sum256([]byte(w.master+"\x00"+w.node))))
		}
		sites[host] = w
	}
	return sites, nil
}
func validSitePrefix(v string) bool { return nodeName.MatchString(v) && v != "v1" && v != "healthz" }

func (s edgeSites) ServeHTTP(dst http.ResponseWriter, r *http.Request) {
	if w := s[""]; w != nil {
		w.ServeHTTP(dst, r)
		return
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	host = strings.ToLower(host)
	prefix, rest, found := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if found && validSitePrefix(prefix) {
		if w := s[host+"/"+prefix]; w != nil {
			if r.URL.RawPath != "" || strings.HasPrefix(rest, "/") {
				http.Error(dst, "invalid site path", 400)
				return
			}
			req := r.Clone(r.Context())
			req.URL.Path = "/" + rest
			req.RequestURI = req.URL.RequestURI()
			w.ServeHTTP(dst, req)
			return
		}
	}
	if w := s[host]; w != nil {
		w.ServeHTTP(dst, r)
		return
	}
	// Container-local liveness only. Signed probes always require a matching host.
	if r.URL.Path == "/healthz" && r.URL.RawQuery == "" && (host == "localhost" || host == "127.0.0.1" || host == "::1") {
		dst.WriteHeader(200)
		return
	}
	http.Error(dst, "unknown edge host", http.StatusMisdirectedRequest)
}
func (s edgeSites) start(ctx context.Context) error {
	for _, w := range s {
		if err := w.StartOutbox(ctx, w.dir); err != nil {
			return err
		}
		go w.meter.sample(ctx)
		go w.hooks.RunWatchdog(ctx)
		go w.heartbeat(ctx)
		w.warm(ctx)
	}
	return nil
}
func (s edgeSites) close() {
	for _, w := range s {
		w.pool.close()
		w.second.close()
	}
}
