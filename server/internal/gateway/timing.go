package gateway

import (
	"time"

	"omnigate/internal/requestlog"
)

type timingStage int

const (
	stageJev timingStage = iota
	stagePlugin
	stageHeaders
	stageStream
	stageAuth
	stageRoute
	stageAdmission
	stageTransfer
	stageConvert
	stageConnect
	stageDispatch
	stageCount
)

type timingPoint struct {
	at     time.Time
	stages [stageCount]time.Duration
	calls  [stageCount]int
}

func (p timingPoint) now() timingPoint {
	p.at = time.Now()
	return p
}

func (p *timingPoint) add(stage timingStage, elapsed time.Duration) {
	p.stages[stage] += elapsed
	p.calls[stage]++
}

// Preserve the same elapsed milliseconds as the TTFT displayed on the log.
func (end timingPoint) since(start timingPoint) *requestlog.FirstByteTiming {
	left := max(end.at.Sub(start.at).Milliseconds(), 0)
	duration := func(stage timingStage) *int64 {
		if end.calls[stage] == start.calls[stage] {
			return nil
		}
		ms := (end.stages[stage] - start.stages[stage]).Milliseconds()
		left -= ms
		return &ms
	}
	result := &requestlog.FirstByteTiming{JevMs: duration(stageJev), PluginMs: duration(stagePlugin), HeadersMs: duration(stageHeaders), StreamWaitMs: duration(stageStream)}
	result.AuthMs = duration(stageAuth)
	result.RouteMs = duration(stageRoute)
	result.AdmissionMs = duration(stageAdmission)
	result.TransferMs = duration(stageTransfer)
	result.ConvertMs = duration(stageConvert)
	result.ConnectMs = duration(stageConnect)
	result.DispatchMs = duration(stageDispatch)
	result.GatewayMs = max(left, 0)
	return result
}

// Non-streaming requests use response headers; streaming replaces this point
// when the gateway emits its first data. Failed attempts discard their mark.
func (st *reqState) markFirstByte() int64 {
	st.firstByte = st.timing.now()
	return st.firstByte.at.Sub(st.start).Milliseconds()
}

// Only time stream reads and transformations before the first downstream write.
func (st *reqState) beforeOutput() time.Time {
	if st.written {
		return time.Time{}
	}
	return time.Now()
}

func (st *reqState) endStage(stage timingStage, start time.Time) {
	if !start.IsZero() {
		st.timing.add(stage, time.Since(start))
	}
}
