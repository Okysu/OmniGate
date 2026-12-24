package gateway

import (
	"context"
	"net/http"
	"time"

	"omnigate/internal/protocol"
)

// After a client hangs up mid-stream the upstream may still be read for a
// while to learn the final usage (docs/contracts/plugin-routes.md §13.3).

// drainable reports whether the request's stream may outlive its client.
func (st *reqState) drainable() bool {
	return st.info.Stream && st.multipart == nil && !protocol.IsImages(st.dialect) && !protocol.IsAudio(st.dialect)
}

// drainFor is how long the stream is read after a disconnect (0 = not at all).
func (g *Gateway) drainFor(ctx context.Context, st *reqState) time.Duration {
	switch {
	case !st.drainable():
		return 0
	case st.job != nil:
		return time.Duration(st.job.Drain) * time.Second
	case g.opts.DisconnectDrain != nil:
		return g.opts.DisconnectDrain(ctx)
	}
	return 0
}

// upstreamContext is the context of an upstream call. Without draining it is
// the client's. With draining it survives the client for st.drain once output
// was delivered; before that a disconnect still cancels at once. The caller
// must call stop when the attempt ends.
func (g *Gateway) upstreamContext(r *http.Request, st *reqState) (ctx context.Context, stop func()) {
	st.drain = g.drainFor(r.Context(), st)
	if st.drain <= 0 {
		return r.Context(), func() {}
	}
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	unwatch := context.AfterFunc(r.Context(), func() {
		if st.delivered.Load() {
			t := time.NewTimer(st.drain)
			defer t.Stop()
			select {
			case <-t.C:
			case <-g.closing:
			case <-ctx.Done():
			}
		}
		cancel()
	})
	return ctx, func() { unwatch(); cancel() }
}

// StopDraining ends the reading for disconnected clients (shutdown).
func (g *Gateway) StopDraining() { g.closeOnce.Do(func() { close(g.closing) }) }
