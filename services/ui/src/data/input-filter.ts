import type { E2EInputDecision } from "@/data/e2e-test"
import bridgeScenarioFixture from "../../../../data/gps-fake/demo_10_drivers_bridge.csv?raw"
import congestionPrimaryFixture from "@/data/fixtures/congestion-corridor-60-driver-1620-gps.csv?raw"

export type InputFilterPreview = {
  stats: {
    received: number
    accepted: number
    matching_candidates: number
    lifecycle_controls: number
    filtered: number
    rejected: number
    filtered_horizontal_accuracy: number
  }
  decisions: E2EInputDecision[]
}

export const bridgeScenarioCSV = bridgeScenarioFixture
export const congestionPrimaryCSV = congestionPrimaryFixture

export async function previewInputFilter(csv: string, signal?: AbortSignal): Promise<InputFilterPreview> {
  const response = await fetch("/api/ui/input-filter/preview", {
    method: "POST",
    headers: { "Content-Type": "text/csv; charset=utf-8" },
    body: csv,
    signal,
  })
  const responseText = await response.text()
  let payload: (InputFilterPreview & { message?: string }) | null = null
  try {
    payload = JSON.parse(responseText) as InputFilterPreview & { message?: string }
  } catch {
    if (!response.ok) {
      if (response.status === 404) {
        throw new Error("Location Service đang dùng phiên bản cũ. Hãy khởi động lại service rồi thử lại.")
      }
      throw new Error(response.status >= 500
        ? "Location Service chưa sẵn sàng. Hãy khởi động service rồi thử lại."
        : `Location Service không xử lý được yêu cầu (HTTP ${response.status}).`)
    }
    throw new Error("Location Service trả về dữ liệu không đúng định dạng.")
  }
  if (!response.ok) {
    throw new Error(payload.message ?? `HTTP ${response.status}`)
  }
  return payload
}
