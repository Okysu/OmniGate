package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

func (w *worker) StartOutbox(ctx context.Context, dir string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, "write-test-*")
	if err != nil {
		return err
	}
	_ = f.Close()
	w.remove(f.Name())
	w.dir = dir
	go w.runQueue(ctx)
	return nil
}
func (w *worker) saveReceipt(rec receipt) (string, error) {
	b, err := json.Marshal(rec)
	if err != nil {
		return "", err
	}
	f, err := os.CreateTemp(w.dir, "pending-*")
	if err != nil {
		return "", err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, err = f.Write(b)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return "", err
	}
	name := tmp + ".json"
	if err = os.Rename(tmp, name); err != nil {
		return "", err
	}
	if runtime.GOOS != "windows" {
		d, err := os.Open(w.dir)
		if err != nil {
			return name, err
		}
		defer d.Close()
		if err = d.Sync(); err != nil {
			return name, err
		}
	}
	return name, nil
}
func (w *worker) post(ctx context.Context, method string, data []byte) error {
	req, err := http.NewRequestWithContext(ctx, method, w.master+receiptPath, bytes.NewReader(data))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+w.secret)
	req.Header.Set("X-Omnigate-Node", w.node)
	if method == "HEAD" && w.cert != "" {
		req.Header.Set("X-Edge-Certificate", w.cert)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := w.client.Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1024))
	if res.StatusCode != 204 {
		return fmt.Errorf("master status %d", res.StatusCode)
	}
	if method == "HEAD" {
		mode := res.Header.Get("X-Edge-Transport")
		w.meter.mode.Store(&mode)
		if res.Header.Get("X-Edge-QUIC") != "enabled" {
			w.meter.quic.Swap(nil).drain()
		}
	}
	return nil
}
func (w *worker) heartbeat(ctx context.Context) {
	for ctx.Err() == nil {
		check, cancel := context.WithTimeout(ctx, 5*time.Second)
		_ = w.post(check, "HEAD", nil)
		cancel()
		select {
		case <-ctx.Done():
			return
		case <-time.After(15 * time.Second):
		}
	}
}
func (w *worker) replay(ctx context.Context, cutoff time.Time) {
	files, err := os.ReadDir(w.dir)
	if err != nil {
		slog.Error("edge outbox unreadable", "err", err)
		return
	}
	for _, file := range files {
		if ctx.Err() != nil {
			return
		}
		if !strings.HasPrefix(file.Name(), "pending-") || !strings.HasSuffix(file.Name(), ".json") || !file.Type().IsRegular() {
			continue
		}
		stat, err := file.Info()
		if err != nil || stat.ModTime().After(cutoff) {
			continue
		}
		name := filepath.Join(w.dir, file.Name())
		data, err := os.ReadFile(name)
		if err != nil {
			continue
		}
		attempt, cancel := context.WithTimeout(ctx, 15*time.Second)
		err = w.post(attempt, "POST", data)
		cancel()
		if err != nil {
			slog.Warn("edge receipt retained", "file", file.Name(), "err", err)
			continue
		}
		w.remove(name)
	}
}
func (w *worker) remove(name string) {
	if err := os.Remove(name); err != nil && !os.IsNotExist(err) {
		slog.Warn("cannot remove edge receipt", "err", err)
	}
}
func (w *worker) runQueue(ctx context.Context) {
	w.replay(ctx, time.Now())
	tick := time.NewTicker(15 * time.Second)
	defer tick.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-tick.C:
			w.replay(ctx, now.Add(-30*time.Second))
		}
	}
}
