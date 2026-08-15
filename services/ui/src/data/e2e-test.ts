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
  next_poll_ms?: number
}

export type CreateE2ERunInput = {
  csv: string
  city: "hanoi" | "hochiminh"
  driverCount: number
  expectedTraversalKey?: string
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
