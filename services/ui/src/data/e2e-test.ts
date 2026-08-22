export type E2EStageStatus = "waiting" | "processing" | "complete" | "failed"

export type E2EStage = {
  key: string
  title: string
  status: E2EStageStatus
  description: string
  count?: number
  expected?: number
  details?: Record<string, unknown>
}

export type E2ERun = {
  run_id: string
  status: "running" | "complete" | "failed" | "not_found"
  started_at: string
  driver_ids: string[]
  stages: E2EStage[]
  tile38?: Record<string, unknown>
  debug_trace?: {
    input_decisions: E2EInputDecision[]
  }
  next_poll_ms?: number
}

export type E2EInputDecision = {
  row: number
  decision: "accepted" | "filtered" | "rejected"
  reason: string
  event?: {
    driver_id: string
    lat: number
    lng: number
    horizontal_acc: number
    speed?: number | null
    speed_acc?: number | null
    vertical_acc?: number | null
    status: string
    vehicle_type?: "bike" | "car" | null
    recorded_at: string
    matching_candidate: boolean
    lifecycle_control: boolean
    speed_observation_candidate: boolean
    quality_flags?: string[]
  }
}

export type CreateE2ERunInput = {
  csv: string
  city: "hanoi" | "hochiminh"
  driverCount: number
  expectedTraversalKey?: string
  preserveSourceDrivers?: boolean
}

async function readResponse(response: Response): Promise<E2ERun> {
  const payload = (await response.json()) as E2ERun & { message?: string }
  if (!response.ok) {
    throw new Error(payload.message ?? `E2E API trả về HTTP ${response.status}`)
  }
  return payload
}

export async function createE2ERun(input: CreateE2ERunInput): Promise<E2ERun> {
  const query = new URLSearchParams({
    city: input.city,
    driver_count: String(input.driverCount),
  })
  if (input.expectedTraversalKey) {
    query.set("expected_traversal_key", input.expectedTraversalKey)
  }
  if (input.preserveSourceDrivers) {
    query.set("preserve_source_drivers", "true")
  }
  const response = await fetch(`/api/ui/e2e-test/runs?${query}`, {
    method: "POST",
    headers: { "Content-Type": "text/csv; charset=utf-8" },
    body: input.csv,
  })
  return readResponse(response)
}

export async function getE2ERun(runId: string): Promise<E2ERun> {
  const response = await fetch(`/api/ui/e2e-test/runs/${encodeURIComponent(runId)}`)
  return readResponse(response)
}
