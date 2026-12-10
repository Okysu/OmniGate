package gateway

import (
	"testing"
	"time"
)

func TestFirstByteTimingSnapshots(t *testing.T) {
	start := timingPoint{at: time.Unix(1, 0)}
	retry := start
	retry.at = start.at.Add(20 * time.Millisecond)
	retry.add(stageJev, 6*time.Millisecond)
	retry.add(stageHeaders, 10*time.Millisecond)
	first := retry
	first.at = start.at.Add(63 * time.Millisecond)
	first.add(stagePlugin, 350*time.Microsecond)
	first.add(stageHeaders, 15*time.Millisecond)
	first.add(stageStream, 22*time.Millisecond)

	whole := first.since(start)
	if whole.GatewayMs != 10 || *whole.JevMs != 6 || *whole.PluginMs != 0 || *whole.HeadersMs != 25 || *whole.StreamWaitMs != 22 {
		t.Fatalf("request timing: %+v", whole)
	}
	attempt := first.since(retry)
	if attempt.GatewayMs != 6 || attempt.JevMs != nil || *attempt.PluginMs != 0 || *attempt.HeadersMs != 15 || *attempt.StreamWaitMs != 22 {
		t.Fatalf("retry timing: %+v", attempt)
	}
}
