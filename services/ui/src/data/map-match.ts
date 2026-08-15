export type MapMatchPointInput = {
  lat: number
  lng: number
  recorded_at: string
  speed_mps: number
}

export type MapMatchPoint = {
  point_index: number
  recorded_at: string
  raw: [number, number]
  matched: boolean
  snapped: [number, number] | null
  snap_distance_m: number | null
  traversal_key: number | null
  traffic_eligible: boolean
}

export type LineStringGeometry = {
  type: "LineString"
  coordinates: [number, number][]
}

export type MapMatchResult = {
  driver_id: string
  raw: LineStringGeometry
  matched: LineStringGeometry | null
  points: MapMatchPoint[]
  stats: {
    point_count: number
    matched_point_count: number
    distance_m: number
    duration_ms: number
    original_distance_m: number
  }
}

export type MapMatchRequest = {
  driver_id: string
  vehicle_type: "car" | "bike"
  points: MapMatchPointInput[]
}

export async function runGraphHopperMapMatch(
  request: MapMatchRequest,
  signal?: AbortSignal,
): Promise<MapMatchResult> {
  const response = await fetch("/api/ui/map-match/graphhopper", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(request),
    signal,
  })

  const payload = (await response.json()) as MapMatchResult | { message?: string }
  if (!response.ok) {
    throw new Error("message" in payload && payload.message ? payload.message : `HTTP ${response.status}`)
  }
  return payload as MapMatchResult
}
