package metrics

import (
	"fmt"
	"math"
	"sort"
	"sync"
	"sync/atomic"
)

const ringSize = 1000

type Snapshot struct {
	TotalRequests      uint64  `json:"total_requests"`
	ScoringRequests    uint64  `json:"scoring_requests"`
	CacheHits          uint64  `json:"cache_hits"`
	CacheMisses        uint64  `json:"cache_misses"`
	CacheHitRate       float64 `json:"cache_hit_rate"`
	ChampionRequests   uint64  `json:"champion_requests"`
	ChallengerRequests uint64  `json:"challenger_requests"`
	LatencyP50Ms       float64 `json:"latency_p50_ms"`
	LatencyP95Ms       float64 `json:"latency_p95_ms"`
	LatencyP99Ms       float64 `json:"latency_p99_ms"`
	SampleCount        int     `json:"sample_count"`
	AuditDropped       uint64  `json:"audit_dropped"`
}

type Telemetry struct {
	totalRequests      atomic.Uint64
	scoringRequests    atomic.Uint64
	cacheHits          atomic.Uint64
	cacheMisses        atomic.Uint64
	championRequests   atomic.Uint64
	challengerRequests atomic.Uint64

	mu      sync.Mutex
	samples []float64
	pos     int
	filled  bool
}

func NewTelemetry() *Telemetry {
	return &Telemetry{
		samples: make([]float64, ringSize),
	}
}

func (t *Telemetry) RecordHTTPRequest() {
	t.totalRequests.Add(1)
}

func (t *Telemetry) RecordScoring(lane string, cacheHit bool, latencyMs float64) {
	t.scoringRequests.Add(1)
	if cacheHit {
		t.cacheHits.Add(1)
	} else {
		t.cacheMisses.Add(1)
	}
	if lane == "challenger" {
		t.challengerRequests.Add(1)
	} else {
		t.championRequests.Add(1)
	}

	t.mu.Lock()
	t.samples[t.pos] = latencyMs
	t.pos++
	if t.pos >= ringSize {
		t.pos = 0
		t.filled = true
	}
	t.mu.Unlock()
}

func (t *Telemetry) percentiles() (p50, p95, p99 float64, count int) {
	t.mu.Lock()
	if t.filled {
		count = ringSize
	} else {
		count = t.pos
	}
	if count == 0 {
		t.mu.Unlock()
		return 0, 0, 0, 0
	}
	vals := make([]float64, count)
	copy(vals, t.samples[:count])
	t.mu.Unlock()

	sort.Float64s(vals)
	p := func(pct float64) float64 {
		idx := int(math.Ceil((pct/100.0)*float64(count))) - 1
		if idx < 0 {
			idx = 0
		}
		if idx >= count {
			idx = count - 1
		}
		return vals[idx]
	}
	return p(50), p(95), p(99), count
}

func (t *Telemetry) Snapshot(auditDropped uint64) Snapshot {
	hits := t.cacheHits.Load()
	misses := t.cacheMisses.Load()
	hitRate := 0.0
	if hits+misses > 0 {
		hitRate = float64(hits) / float64(hits+misses)
	}
	p50, p95, p99, count := t.percentiles()
	return Snapshot{
		TotalRequests:      t.totalRequests.Load(),
		ScoringRequests:    t.scoringRequests.Load(),
		CacheHits:          hits,
		CacheMisses:        misses,
		CacheHitRate:       hitRate,
		ChampionRequests:   t.championRequests.Load(),
		ChallengerRequests: t.challengerRequests.Load(),
		LatencyP50Ms:       p50,
		LatencyP95Ms:       p95,
		LatencyP99Ms:       p99,
		SampleCount:        count,
		AuditDropped:       auditDropped,
	}
}

func (t *Telemetry) RenderPrometheus(auditDropped uint64, circuitState string) string {
	s := t.Snapshot(auditDropped)
	cbVal := 0
	if circuitState == "OPEN" {
		cbVal = 1
	} else if circuitState == "HALF_OPEN" {
		cbVal = 2
	}
	return fmt.Sprintf(`# HELP crystal_http_requests_total Total permintaan HTTP yang dilayani gateway.
# TYPE crystal_http_requests_total counter
crystal_http_requests_total %d
# HELP crystal_scoring_requests_total Total permintaan penilaian kredit.
# TYPE crystal_scoring_requests_total counter
crystal_scoring_requests_total %d
# HELP crystal_cache_hits_total Jumlah permintaan scoring dilayani dari cache.
# TYPE crystal_cache_hits_total counter
crystal_cache_hits_total %d
# HELP crystal_cache_misses_total Jumlah permintaan scoring diteruskan ke layanan ML gRPC.
# TYPE crystal_cache_misses_total counter
crystal_cache_misses_total %d
# HELP crystal_lane_requests_total Jumlah permintaan per lane canary.
# TYPE crystal_lane_requests_total counter
crystal_lane_requests_total{lane="champion"} %d
crystal_lane_requests_total{lane="challenger"} %d
# HELP crystal_scoring_latency_ms Latensi endpoint scoring gateway dalam milidetik.
# TYPE crystal_scoring_latency_ms gauge
crystal_scoring_latency_ms{quantile="0.50"} %.4f
crystal_scoring_latency_ms{quantile="0.95"} %.4f
crystal_scoring_latency_ms{quantile="0.99"} %.4f
# HELP crystal_audit_dropped_total Jumlah log audit yang terbuang akibat antrean penuh.
# TYPE crystal_audit_dropped_total counter
crystal_audit_dropped_total %d
# HELP crystal_ml_circuit_breaker_state Status circuit breaker gRPC (0=CLOSED, 1=OPEN, 2=HALF_OPEN).
# TYPE crystal_ml_circuit_breaker_state gauge
crystal_ml_circuit_breaker_state %d
`,
		s.TotalRequests, s.ScoringRequests, s.CacheHits, s.CacheMisses,
		s.ChampionRequests, s.ChallengerRequests,
		s.LatencyP50Ms, s.LatencyP95Ms, s.LatencyP99Ms,
		s.AuditDropped, cbVal,
	)
}
