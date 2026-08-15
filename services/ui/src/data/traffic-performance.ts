import type { TrafficItem, TrafficStatus } from "@/data/traffic"

export type TrafficPerformanceSample = {
  recorded_at: number
  visible_edges: number
  payload_bytes: number
  data_ms: number
  feature_state_ms: number
  total_ms: number
}

export type PipelinePerformanceSnapshot = {
  generated_at: string
  runtime: {
    congestion_window_seconds: number
    congestion_update_interval_seconds: number
    demo_controls_enabled: boolean
  }
  api: {
    gps_received: number
    gps_published: number
    gps_rejected: number
  }
  match: {
    raw_consumed: number
    matched: number
    unmatched: number
    traffic_eligible: number
  }
  congestion: {
    consumed: number
    used: number
    buckets_flushed: number
    tile38_updates: number
    tile38_failed: number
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
