export type SimulatorScenario = "normal" | "rush_hour" | "stop_go" | "realistic"
export type SimulatorRunStatus = "running" | "completed" | "failed" | "stopped"

export type SimulatorRunInput = {
  city: "hanoi" | "hochiminh" | "all"
  driver_count: number
  duration_seconds: number
  requests_per_minute: number
  bike_percent: number
  scenario: SimulatorScenario
  seed: number
}

export type VegetaReport = {
  requests?: number
  success?: number
  rate?: number
  throughput?: number
  latencies?: {
    mean?: number
    "95th"?: number
    "99th"?: number
    max?: number
  }
}

export type SimulatorRun = {
  id: string
  status: SimulatorRunStatus
  phase: string
  input: SimulatorRunInput
  expected_points: number
  started_at: string
  finished_at?: string
  error?: string
  vegeta_report?: VegetaReport
}

async function readRun(response: Response): Promise<SimulatorRun> {
  const body = await response.text()
  let payload: (SimulatorRun & { error?: string }) | null = null
  if (body.trim()) {
    try {
      payload = JSON.parse(body) as SimulatorRun & { error?: string }
    } catch {
      throw new Error(`Simulator API trả về dữ liệu không hợp lệ (HTTP ${response.status})`)
    }
  }
  if (!response.ok) {
    throw new Error(payload?.error ?? `Simulator API trả về HTTP ${response.status}`)
  }
  if (!payload) throw new Error("Simulator API trả về phản hồi rỗng")
  return payload
}

export async function startSimulatorRun(input: SimulatorRunInput): Promise<SimulatorRun> {
  const response = await fetch("/simulator-api/runs", {
    method: "POST",
    headers: { "Content-Type": "application/json" },
    body: JSON.stringify(input),
  })
  return readRun(response)
}

export async function getCurrentSimulatorRun(signal?: AbortSignal): Promise<SimulatorRun> {
  const response = await fetch("/simulator-api/runs/current", { signal })
  return readRun(response)
}

export async function stopCurrentSimulatorRun(): Promise<SimulatorRun> {
  const response = await fetch("/simulator-api/runs/current/stop", { method: "POST" })
  return readRun(response)
}
