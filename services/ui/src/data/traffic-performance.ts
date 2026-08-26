import type { TrafficItem, TrafficStatus } from "@/data/traffic"

export type TrafficPerformanceSample = {
  recorded_at: number
  visible_edges: number
  payload_bytes: number
  data_ms: number
  feature_state_ms: number
  total_ms: number
}

export type DurationHistogramSnapshot = {
  count: number
  average_ms: number
  max_ms: number
  cumulative_buckets_ms?: Record<string, number>
}

export type PipelinePerformanceSnapshot = {
  started_at: string
  generated_at: string
  uptime_ms: number
  runtime: {
    congestion_window_seconds: number
    congestion_update_interval_seconds: number
    demo_controls_enabled: boolean
  }
  api: {
    requests: number
    gps_received: number
    gps_published: number
    gps_rejected: number
    gps_filtered: number
    gps_filtered_horizontal_accuracy: number
    kafka_publish_failed: number
    kafka_pending_peak: number
    csv_processing_latency: DurationHistogramSnapshot
    kafka_delivery_wait_latency: DurationHistogramSnapshot
    latency: DurationHistogramSnapshot
  }
  match: {
    raw_consumed: number
    raw_committed: number
    decode_failed: number
    points_accepted: number
    ignored_non_increasing: number
    gap_resets: number
    points_dropped_on_gap: number
    duration_flushes: number
    points_dropped_on_duration: number
    inactive_drivers_removed: number
    points_dropped_inactive: number
    matched: number
    unmatched: number
    traffic_eligible: number
    requests_failed: number
    retry_attempts: number
    retrying_workers: number
    buffered_drivers: number
    buffered_points: number
    kafka_publish_failed: number
    traces: number
    trace_points: number
    observations: number
    latency: DurationHistogramSnapshot
  }
  congestion: {
    consumed: number
    used: number
    decode_failed: number
    ignored_unmatched: number
    ignored_ineligible: number
    ignored_status: number
    ignored_speed: number
    ignored_missing_traversal_key: number
    ignored_missing_reference_speed: number
    flushes: number
    flush_failed: number
    buckets_flushed: number
    records_committed: number
    tile38_updates: number
    tile38_missing_edges: number
    tile38_failed: number
    flush_latency: DurationHistogramSnapshot
    tile38_latency: DurationHistogramSnapshot
  }
}

export async function getPipelinePerformance(signal?: AbortSignal): Promise<PipelinePerformanceSnapshot> {
  const response = await fetch("/api/metrics/performance", { signal })
  if (!response.ok) throw new Error(`Performance API trả về HTTP ${response.status}`)
  return response.json() as Promise<PipelinePerformanceSnapshot>
}

export async function flushCongestionNow(): Promise<void> {
  const response = await fetch("/api/demo/congestion/flush-now", { method: "POST" })
  if (!response.ok) throw new Error(`Demo congestion flush trả về HTTP ${response.status}`)
}

const SYNTHETIC_LEVELS: Array<{
  maximum: number
  status: TrafficStatus
  ratio: number
}> = [
  { maximum: 55, status: "FREE", ratio: 0.85 },
  { maximum: 75, status: "MODERATE", ratio: 0.6 },
  { maximum: 90, status: "SLOW", ratio: 0.35 },
  { maximum: 100, status: "CONGESTED", ratio: 0.1 },
]

export function syntheticTrafficItems(keys: number[], tick: number, now: number): TrafficItem[] {
  return keys.map((traversalKey) => {
    const bucket = (Math.imul(traversalKey, 2_654_435_761) + Math.imul(tick, 1_013_904_223)) >>> 0
    const percentile = bucket % 100
    const level = SYNTHETIC_LEVELS.find((candidate) => percentile < candidate.maximum) ?? SYNTHETIC_LEVELS[3]
    const currentSpeed = 13.8889 * level.ratio
    const driverCount = 3 + bucket % 18
    return {
      traversal_key: traversalKey,
		vehicle_type: "bike",
      traffic_status: level.status,
      current_speed: currentSpeed,
      reference_speed: 13.8889,
      ratio: level.ratio,
      score: 1 - level.ratio,
      driver_count: driverCount,
      updated_at: now,
    }
  })
}
