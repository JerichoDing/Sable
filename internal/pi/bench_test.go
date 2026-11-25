// Echo burst delivery is a correctness test; latency is a separate benchmark.
// Run performance measurements without -race on an otherwise idle machine:
// go test ./internal/pi -run '^$' -bench '^BenchmarkEventLatency$' -benchtime=5x
// R-M0.3's p99 < 30ms target is evaluated from the reported p99-ms metric,
// not imposed on ordinary or instrumented correctness tests.
package pi

import (
	"context"
	"sort"
	"strings"
	"testing"
	"time"

	"mygo-pilot/internal/protocol"
)

const burstEvents, burstSize = 1000, 64

// benchOnce retains the delivery guarantees for both tests and benchmarks.
// Latency includes the queue and consumer; TS has millisecond wall-clock precision.
func benchOnce(t testing.TB, c Client, sessionID string) ([]float64, time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	latencies := make([]float64, 0, burstEvents)
	start := time.Now()
	if err := c.Prompt(ctx, protocol.PromptRequest{SessionID: sessionID, Text: "bench:1000:64"}); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	for {
		select {
		case e, ok := <-c.Events():
			if !ok {
				t.Fatal("event channel closed")
			}
			if e.SessionID != sessionID {
				t.Fatalf("event belongs to session %q, want %q", e.SessionID, sessionID)
			}
			if e.Type == protocol.EventMessageDelta {
				if e.Text != strings.Repeat("x", burstSize) || e.TS <= 0 {
					t.Fatalf("invalid burst event: %+v", e)
				}
				latencies = append(latencies, float64(time.Now().UnixMilli()-e.TS))
			}
			if e.Type == protocol.EventSessionEnd {
				elapsed := time.Since(start)
				if len(latencies) != burstEvents {
					t.Fatalf("got %d events before terminal, want %d", len(latencies), burstEvents)
				}
				if e.Outcome != "succeeded" {
					t.Fatalf("burst outcome=%q error=%q", e.Outcome, e.Error)
				}
				if dropped := c.(*client).DroppedEvents(); dropped != 0 {
					t.Fatalf("%d events dropped", dropped)
				}
				return latencies, elapsed
			}
		case <-ctx.Done():
			t.Fatal("timeout waiting session-end")
		}
	}
}

func percentile(sorted []float64, p float64) float64 {
	if len(sorted) == 0 {
		return 0
	}
	idx := int(float64(len(sorted)-1) * p)
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return sorted[idx]
}

func burstSession(t testing.TB) (Client, string) {
	t.Helper()
	if _, err := sidecarBinPath(); err != nil {
		t.Skipf("sidecar binary not built: %v", err)
	}
	t.Setenv("PI_SIDECAR_SESSION_MODE", "echo")
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	c, err := Connect(ctx)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	res, err := c.CreateSession(ctx, protocol.SessionRequest{ProjectRoot: t.TempDir()})
	if err != nil {
		t.Fatalf("CreateSession: %v", err)
	}
	return c, res.SessionID
}

func TestEventBurstDelivery(t *testing.T) {
	c, sessionID := burstSession(t)
	// Two successive runs also verify that terminal delivery permits session reuse.
	benchOnce(t, c, sessionID)
	benchOnce(t, c, sessionID)
}

func BenchmarkEventLatency(b *testing.B) {
	c, sessionID := burstSession(b)
	benchOnce(b, c, sessionID) // Warm up the sidecar before measurement.
	var samples []float64
	var elapsed time.Duration
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		lat, duration := benchOnce(b, c, sessionID)
		samples = append(samples, lat...)
		elapsed += duration
	}
	b.StopTimer()
	sort.Float64s(samples)
	b.ReportMetric(percentile(samples, 0.50), "p50-ms")
	b.ReportMetric(percentile(samples, 0.95), "p95-ms")
	b.ReportMetric(percentile(samples, 0.99), "p99-ms")
	b.ReportMetric(float64(len(samples))/elapsed.Seconds(), "events/s")
}
