package location

import (
	"fmt"
	"sync/atomic"
	"time"
)

var performanceDurationBounds = []time.Duration{
	time.Millisecond,
	2 * time.Millisecond,
	5 * time.Millisecond,
	10 * time.Millisecond,
	20 * time.Millisecond,
	50 * time.Millisecond,
	100 * time.Millisecond,
	200 * time.Millisecond,
	500 * time.Millisecond,
	time.Second,
	2 * time.Second,
	5 * time.Second,
	10 * time.Second,
}

type durationHistogram struct {
	count      atomic.Uint64
	sumNanos   atomic.Uint64
	maxNanos   atomic.Uint64
	cumulative []atomic.Uint64
}

type DurationHistogramSnapshot struct {
	Count     uint64            `json:"count"`
	AverageMS float64           `json:"average_ms"`
	MaxMS     float64           `json:"max_ms"`
	Buckets   map[string]uint64 `json:"cumulative_buckets_ms"`
}

type APIMetricsSnapshot struct {
	Requests                   uint64                    `json:"requests"`
	Received                   uint64                    `json:"gps_received"`
	Published                  uint64                    `json:"gps_published"`
	Rejected                   uint64                    `json:"gps_rejected"`
	Filtered                   uint64                    `json:"gps_filtered"`
	FilteredHorizontalAccuracy uint64                    `json:"gps_filtered_horizontal_accuracy"`
	PublishFailed              uint64                    `json:"kafka_publish_failed"`
	KafkaPendingPeak           uint64                    `json:"kafka_pending_peak"`
	CSVProcessingLatency       DurationHistogramSnapshot `json:"csv_processing_latency"`
	KafkaDeliveryWaitLatency   DurationHistogramSnapshot `json:"kafka_delivery_wait_latency"`
	Latency                    DurationHistogramSnapshot `json:"latency"`
}

type MatchMetricsSnapshot struct {
	RawConsumed             uint64                    `json:"raw_consumed"`
	RawCommitted            uint64                    `json:"raw_committed"`
	DecodeFailed            uint64                    `json:"decode_failed"`
	PointsAccepted          uint64                    `json:"points_accepted"`
	IgnoredNonIncreasing    uint64                    `json:"ignored_non_increasing"`
	GapResets               uint64                    `json:"gap_resets"`
	PointsDroppedOnGap      uint64                    `json:"points_dropped_on_gap"`
	DurationFlushes         uint64                    `json:"duration_flushes"`
	PointsDroppedOnDuration uint64                    `json:"points_dropped_on_duration"`
	InactiveDriversRemoved  uint64                    `json:"inactive_drivers_removed"`
	PointsDroppedInactive   uint64                    `json:"points_dropped_inactive"`
	BufferedDrivers         int64                     `json:"buffered_drivers"`
	BufferedPoints          int64                     `json:"buffered_points"`
	RetryAttempts           uint64                    `json:"retry_attempts"`
	RetryingWorkers         int64                     `json:"retrying_workers"`
	Traces                  uint64                    `json:"traces"`
	TracePoints             uint64                    `json:"trace_points"`
	RequestsFailed          uint64                    `json:"requests_failed"`
	Observations            uint64                    `json:"observations"`
	Matched                 uint64                    `json:"matched"`
	Unmatched               uint64                    `json:"unmatched"`
	TrafficEligible         uint64                    `json:"traffic_eligible"`
	PublishFailed           uint64                    `json:"kafka_publish_failed"`
	Latency                 DurationHistogramSnapshot `json:"latency"`
}

type CongestionMetricsSnapshot struct {
	Consumed              uint64                    `json:"consumed"`
	Used                  uint64                    `json:"used"`
	DecodeFailed          uint64                    `json:"decode_failed"`
	IgnoredUnmatched      uint64                    `json:"ignored_unmatched"`
	IgnoredIneligible     uint64                    `json:"ignored_ineligible"`
	IgnoredStatus         uint64                    `json:"ignored_status"`
	IgnoredSpeed          uint64                    `json:"ignored_speed"`
	IgnoredTraversalKey   uint64                    `json:"ignored_missing_traversal_key"`
	IgnoredReferenceSpeed uint64                    `json:"ignored_missing_reference_speed"`
	Flushes               uint64                    `json:"flushes"`
	FlushFailed           uint64                    `json:"flush_failed"`
	BucketsFlushed        uint64                    `json:"buckets_flushed"`
	RecordsCommitted      uint64                    `json:"records_committed"`
	Tile38Updates         uint64                    `json:"tile38_updates"`
	Tile38MissingEdges    uint64                    `json:"tile38_missing_edges"`
	Tile38Failed          uint64                    `json:"tile38_failed"`
	FlushLatency          DurationHistogramSnapshot `json:"flush_latency"`
	Tile38Latency         DurationHistogramSnapshot `json:"tile38_latency"`
}

type PerformanceRuntimeSnapshot struct {
	CongestionWindowSeconds         int64 `json:"congestion_window_seconds"`
	CongestionUpdateIntervalSeconds int64 `json:"congestion_update_interval_seconds"`
	DemoControlsEnabled             bool  `json:"demo_controls_enabled"`
}

type PerformanceSnapshot struct {
	StartedAt   time.Time                  `json:"started_at"`
	GeneratedAt time.Time                  `json:"generated_at"`
	UptimeMS    int64                      `json:"uptime_ms"`
	Runtime     PerformanceRuntimeSnapshot `json:"runtime"`
	API         APIMetricsSnapshot         `json:"api"`
	Match       MatchMetricsSnapshot       `json:"match"`
	Congestion  CongestionMetricsSnapshot  `json:"congestion"`
}

type PerformanceMetrics struct {
	startedAt time.Time
	runtime   PerformanceRuntimeSnapshot

	apiRequests                   atomic.Uint64
	apiReceived                   atomic.Uint64
	apiPublished                  atomic.Uint64
	apiRejected                   atomic.Uint64
	apiFiltered                   atomic.Uint64
	apiFilteredHorizontalAccuracy atomic.Uint64
	apiPublishFailed              atomic.Uint64
	apiKafkaPendingPeak           atomic.Uint64
	apiCSVProcessingLatency       durationHistogram
	apiKafkaDeliveryWaitLatency   durationHistogram
	apiLatency                    durationHistogram

	matchRawConsumed             atomic.Uint64
	matchRawCommitted            atomic.Uint64
	matchDecodeFailed            atomic.Uint64
	matchPointsAccepted          atomic.Uint64
	matchIgnoredNonIncreasing    atomic.Uint64
	matchGapResets               atomic.Uint64
	matchPointsDroppedOnGap      atomic.Uint64
	matchDurationFlushes         atomic.Uint64
	matchPointsDroppedOnDuration atomic.Uint64
	matchInactiveDriversRemoved  atomic.Uint64
	matchPointsDroppedInactive   atomic.Uint64
	matchBufferedDrivers         atomic.Int64
	matchBufferedPoints          atomic.Int64
	matchRetryAttempts           atomic.Uint64
	matchRetryingWorkers         atomic.Int64
	matchTraces                  atomic.Uint64
	matchTracePoints             atomic.Uint64
	matchRequestsFailed          atomic.Uint64
	matchObservations            atomic.Uint64
	matchMatched                 atomic.Uint64
	matchUnmatched               atomic.Uint64
	matchTrafficEligible         atomic.Uint64
	matchPublishFailed           atomic.Uint64
	matchLatency                 durationHistogram

	congestionConsumed              atomic.Uint64
	congestionUsed                  atomic.Uint64
	congestionDecodeFailed          atomic.Uint64
	congestionIgnoredUnmatched      atomic.Uint64
	congestionIgnoredIneligible     atomic.Uint64
	congestionIgnoredStatus         atomic.Uint64
	congestionIgnoredSpeed          atomic.Uint64
	congestionIgnoredTraversalKey   atomic.Uint64
	congestionIgnoredReferenceSpeed atomic.Uint64
	congestionFlushes               atomic.Uint64
	congestionFlushFailed           atomic.Uint64
	congestionBucketsFlushed        atomic.Uint64
	congestionRecordsCommitted      atomic.Uint64
	congestionTile38Updates         atomic.Uint64
	congestionTile38MissingEdges    atomic.Uint64
	congestionTile38Failed          atomic.Uint64
	congestionFlushLatency          durationHistogram
	congestionTile38Latency         durationHistogram
}

func (metrics *PerformanceMetrics) ConfigureRuntime(window, updateInterval time.Duration, demoControlsEnabled bool) {
	metrics.runtime = PerformanceRuntimeSnapshot{
		CongestionWindowSeconds:         int64(window / time.Second),
		CongestionUpdateIntervalSeconds: int64(updateInterval / time.Second),
		DemoControlsEnabled:             demoControlsEnabled,
	}
}

func NewPerformanceMetrics() *PerformanceMetrics {
	metrics := &PerformanceMetrics{startedAt: time.Now().UTC()}
	metrics.apiLatency.initialize()
	metrics.apiCSVProcessingLatency.initialize()
	metrics.apiKafkaDeliveryWaitLatency.initialize()
	metrics.matchLatency.initialize()
	metrics.congestionFlushLatency.initialize()
	metrics.congestionTile38Latency.initialize()
	return metrics
}

func (histogram *durationHistogram) initialize() {
	histogram.cumulative = make([]atomic.Uint64, len(performanceDurationBounds)+1)
}

func (histogram *durationHistogram) observe(duration time.Duration) {
	nanos := uint64(max(duration, 0))
	histogram.count.Add(1)
	histogram.sumNanos.Add(nanos)
	for {
		current := histogram.maxNanos.Load()
		if nanos <= current || histogram.maxNanos.CompareAndSwap(current, nanos) {
			break
		}
	}

	firstBucket := len(performanceDurationBounds)
	for index, boundary := range performanceDurationBounds {
		if duration <= boundary {
			firstBucket = index
			break
		}
	}
	for index := firstBucket; index < len(histogram.cumulative); index++ {
		histogram.cumulative[index].Add(1)
	}
}

func (histogram *durationHistogram) snapshot() DurationHistogramSnapshot {
	count := histogram.count.Load()
	averageMS := 0.0
	if count > 0 {
		averageMS = float64(histogram.sumNanos.Load()) / float64(count) / float64(time.Millisecond)
	}
	buckets := make(map[string]uint64, len(histogram.cumulative))
	for index, boundary := range performanceDurationBounds {
		buckets[fmt.Sprintf("%g", float64(boundary)/float64(time.Millisecond))] = histogram.cumulative[index].Load()
	}
	buckets["+Inf"] = histogram.cumulative[len(histogram.cumulative)-1].Load()
	return DurationHistogramSnapshot{
		Count: count, AverageMS: averageMS,
		MaxMS:   float64(histogram.maxNanos.Load()) / float64(time.Millisecond),
		Buckets: buckets,
	}
}

type apiTimings struct {
	Total             time.Duration
	CSVProcessing     time.Duration
	KafkaDeliveryWait time.Duration
	KafkaPendingPeak  int64
}

func (metrics *PerformanceMetrics) observeAPI(timings apiTimings, received, published, rejected, filtered, filteredHorizontalAccuracy, publishFailed int) {
	if metrics == nil {
		return
	}
	metrics.apiRequests.Add(1)
	metrics.apiReceived.Add(uint64(received))
	metrics.apiPublished.Add(uint64(published))
	metrics.apiRejected.Add(uint64(rejected))
	metrics.apiFiltered.Add(uint64(filtered))
	metrics.apiFilteredHorizontalAccuracy.Add(uint64(filteredHorizontalAccuracy))
	metrics.apiPublishFailed.Add(uint64(publishFailed))
	metrics.apiLatency.observe(timings.Total)
	metrics.apiCSVProcessingLatency.observe(timings.CSVProcessing)
	metrics.apiKafkaDeliveryWaitLatency.observe(timings.KafkaDeliveryWait)
	peak := uint64(max(timings.KafkaPendingPeak, 0))
	for {
		current := metrics.apiKafkaPendingPeak.Load()
		if peak <= current || metrics.apiKafkaPendingPeak.CompareAndSwap(current, peak) {
			break
		}
	}
}

func (metrics *PerformanceMetrics) observeMatch(duration time.Duration, tracePoints int, observations []MatchedObservation, err error) {
	if metrics == nil {
		return
	}
	metrics.matchTraces.Add(1)
	metrics.matchTracePoints.Add(uint64(tracePoints))
	metrics.matchLatency.observe(duration)
	if err != nil {
		metrics.matchRequestsFailed.Add(1)
		return
	}
	metrics.matchObservations.Add(uint64(len(observations)))
	for _, observation := range observations {
		if observation.Matched {
			metrics.matchMatched.Add(1)
		} else {
			metrics.matchUnmatched.Add(1)
		}
		if observation.TrafficEligible {
			metrics.matchTrafficEligible.Add(1)
		}
	}
}

func (metrics *PerformanceMetrics) Snapshot() PerformanceSnapshot {
	now := time.Now().UTC()
	return PerformanceSnapshot{
		StartedAt:   metrics.startedAt,
		GeneratedAt: now,
		UptimeMS:    now.Sub(metrics.startedAt).Milliseconds(),
		Runtime:     metrics.runtime,
		API: APIMetricsSnapshot{
			Requests: metrics.apiRequests.Load(), Received: metrics.apiReceived.Load(),
			Published: metrics.apiPublished.Load(), Rejected: metrics.apiRejected.Load(), Filtered: metrics.apiFiltered.Load(),
			FilteredHorizontalAccuracy: metrics.apiFilteredHorizontalAccuracy.Load(),
			PublishFailed:              metrics.apiPublishFailed.Load(), KafkaPendingPeak: metrics.apiKafkaPendingPeak.Load(),
			CSVProcessingLatency:     metrics.apiCSVProcessingLatency.snapshot(),
			KafkaDeliveryWaitLatency: metrics.apiKafkaDeliveryWaitLatency.snapshot(),
			Latency:                  metrics.apiLatency.snapshot(),
		},
		Match: MatchMetricsSnapshot{
			RawConsumed: metrics.matchRawConsumed.Load(), RawCommitted: metrics.matchRawCommitted.Load(),
			DecodeFailed: metrics.matchDecodeFailed.Load(), PointsAccepted: metrics.matchPointsAccepted.Load(),
			IgnoredNonIncreasing: metrics.matchIgnoredNonIncreasing.Load(),
			GapResets:            metrics.matchGapResets.Load(), PointsDroppedOnGap: metrics.matchPointsDroppedOnGap.Load(),
			DurationFlushes:         metrics.matchDurationFlushes.Load(),
			PointsDroppedOnDuration: metrics.matchPointsDroppedOnDuration.Load(),
			InactiveDriversRemoved:  metrics.matchInactiveDriversRemoved.Load(),
			PointsDroppedInactive:   metrics.matchPointsDroppedInactive.Load(),
			BufferedDrivers:         metrics.matchBufferedDrivers.Load(), BufferedPoints: metrics.matchBufferedPoints.Load(),
			RetryAttempts: metrics.matchRetryAttempts.Load(), RetryingWorkers: metrics.matchRetryingWorkers.Load(),
			Traces: metrics.matchTraces.Load(), TracePoints: metrics.matchTracePoints.Load(),
			RequestsFailed: metrics.matchRequestsFailed.Load(), Observations: metrics.matchObservations.Load(),
			Matched: metrics.matchMatched.Load(), Unmatched: metrics.matchUnmatched.Load(),
			TrafficEligible: metrics.matchTrafficEligible.Load(), PublishFailed: metrics.matchPublishFailed.Load(),
			Latency: metrics.matchLatency.snapshot(),
		},
		Congestion: CongestionMetricsSnapshot{
			Consumed: metrics.congestionConsumed.Load(), Used: metrics.congestionUsed.Load(),
			DecodeFailed:          metrics.congestionDecodeFailed.Load(),
			IgnoredUnmatched:      metrics.congestionIgnoredUnmatched.Load(),
			IgnoredIneligible:     metrics.congestionIgnoredIneligible.Load(),
			IgnoredStatus:         metrics.congestionIgnoredStatus.Load(),
			IgnoredSpeed:          metrics.congestionIgnoredSpeed.Load(),
			IgnoredTraversalKey:   metrics.congestionIgnoredTraversalKey.Load(),
			IgnoredReferenceSpeed: metrics.congestionIgnoredReferenceSpeed.Load(),
			Flushes:               metrics.congestionFlushes.Load(), FlushFailed: metrics.congestionFlushFailed.Load(),
			BucketsFlushed:     metrics.congestionBucketsFlushed.Load(),
			RecordsCommitted:   metrics.congestionRecordsCommitted.Load(),
			Tile38Updates:      metrics.congestionTile38Updates.Load(),
			Tile38MissingEdges: metrics.congestionTile38MissingEdges.Load(),
			Tile38Failed:       metrics.congestionTile38Failed.Load(),
			FlushLatency:       metrics.congestionFlushLatency.snapshot(),
			Tile38Latency:      metrics.congestionTile38Latency.snapshot(),
		},
	}
}
