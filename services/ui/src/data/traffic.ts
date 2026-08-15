import type { CityId } from "@/data/cities"

export type TrafficStatus = "FREE" | "MODERATE" | "SLOW" | "CONGESTED"
export type TrafficVehicleType = "car" | "bike"

export type TrafficItem = {
  traversal_key: number
	vehicle_type: TrafficVehicleType
  traffic_status: TrafficStatus
  raw_traffic_status?: TrafficStatus
  current_speed?: number
  reference_speed?: number
  ratio?: number
  score?: number
  driver_count?: number
  updated_at?: number
  status_updated_at?: number
  last_sufficient_at?: number
  fallback_step?: number
  data_sufficient?: boolean
  minimum_driver_count?: number
  window_seconds?: number
  update_interval_seconds?: number
}

export type EffectiveTrafficState = {
  traffic_status: TrafficStatus
  ratio?: number
  score?: number
}

export function effectiveTrafficState(item: TrafficItem): EffectiveTrafficState {
	const measuredRatio = item.ratio != null && Number.isFinite(item.ratio)
		? Math.min(1, Math.max(0, item.ratio))
    : undefined
  const measuredScore = measuredRatio != null
    ? 1 - measuredRatio
		: item.score != null && Number.isFinite(item.score)
			? Math.min(1, Math.max(0, item.score))
      : undefined
	return {
		traffic_status: item.traffic_status,
		ratio: measuredRatio,
		score: measuredScore,
	}
}

type TrafficQueryResponse = {
  items: TrafficItem[]
}

export async function queryTraffic(
  city: CityId,
	vehicleType: TrafficVehicleType,
  traversalKeys: number[],
  signal: AbortSignal,
): Promise<TrafficItem[]> {
  const response = await fetch("/api/ui/traffic/query", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ city, vehicle_type: vehicleType, traversal_keys: traversalKeys }),
    signal,
  })
  if (!response.ok) {
    const error = await response.json().catch(() => null) as { message?: string } | null
    throw new Error(error?.message ?? `Không tải được traffic (${response.status})`)
  }
  const result = await response.json() as TrafficQueryResponse
  return result.items
}
