export type ReplayProgress = {
  source_rows: number
  duplicate_rows: number
  malformed_rows: number
  selected_rows: number
  sent_rows: number
  accepted_requests: number
  published_rows: number
  canonical_rejected_rows: number
  filtered_rows: number
  publish_failed_rows: number
  rejected_requests: number
  failed_rows: number
  original_drivers: number
  current_source_time?: string
  max_schedule_lag_ms: number
}

export type ReplayRun = {
  id: string
  status: "running" | "completed" | "failed" | "stopped"
  phase: "loading_sources" | "replaying_1x" | "completed" | "failed" | "stopped"
  source_start: string
  duration_seconds: number
  started_at: string
  finished_at?: string
  progress: ReplayProgress
  error?: string
}

async function replayResponse(response: Response) {
  if (!response.ok) {
    const value = await response.json().catch(() => null) as { error?: string } | null
    throw new Error(value?.error ?? `Replay API trả về ${response.status}`)
  }
  return response.json() as Promise<ReplayRun>
}

export async function startReplay(sourceStart: string, durationSeconds: number) {
  return replayResponse(await fetch("/simulator-api/replays", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify({ source_start: sourceStart, duration_seconds: durationSeconds }),
  }))
}

export async function getCurrentReplay(signal?: AbortSignal): Promise<ReplayRun | null> {
  const response = await fetch("/simulator-api/replays/current", { signal })
  if (response.status === 404) return null
  return replayResponse(response)
}

export async function stopCurrentReplay() {
  return replayResponse(await fetch("/simulator-api/replays/current/stop", { method: "POST" }))
}
