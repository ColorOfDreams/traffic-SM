import { useEffect, useState } from "react"
import { Activity, Clock3, Play, Route, Square } from "lucide-react"

import { CitySwitcher } from "@/components/city-switcher"
import { MapCanvas } from "@/components/map-canvas"
import type { CityId } from "@/data/cities"
import { getCurrentReplay, startReplay, stopCurrentReplay, type ReplayRun } from "@/data/replay"

const terminalStatuses = new Set(["completed", "failed", "stopped"])

function number(value?: number) {
  return (value ?? 0).toLocaleString("vi-VN")
}

function sourceTime(value?: string) {
  if (!value || value.startsWith("0001-")) return "—"
  return new Date(value).toLocaleString("vi-VN", { timeZone: "Asia/Ho_Chi_Minh" })
}

function Metric({ label, value }: { label: string; value: string }) {
  return (
    <div className="rounded-xl border border-white/10 bg-background/55 px-3 py-2">
      <div className="text-[10px] uppercase tracking-wide text-muted-foreground">{label}</div>
      <div className="mt-1 font-mono text-sm font-semibold">{value}</div>
    </div>
  )
}

export function CongestionPage({ embedded = false }: { embedded?: boolean }) {
  const [city, setCity] = useState<CityId>("hanoi")
  const [sourceStart, setSourceStart] = useState("2026-07-23T08:28:00")
  const [durationSeconds, setDurationSeconds] = useState(300)
  const [run, setRun] = useState<ReplayRun | null>(null)
  const [pending, setPending] = useState(false)
  const [error, setError] = useState("")
  const running = run?.status === "running"

  useEffect(() => {
    const controller = new AbortController()
    void getCurrentReplay(controller.signal).then(setRun).catch(() => {})
    return () => controller.abort()
  }, [])

  useEffect(() => {
    if (!run || terminalStatuses.has(run.status)) return
    const controller = new AbortController()
    let timeout = 0
    const poll = async () => {
      try {
        const current = await getCurrentReplay(controller.signal)
        if (current) setRun(current)
        setError("")
        if (current && terminalStatuses.has(current.status)) return
      } catch (pollError) {
        if (!controller.signal.aborted) {
          setError(pollError instanceof Error ? pollError.message : "Không đọc được trạng thái replay")
        }
      }
      if (!controller.signal.aborted) timeout = window.setTimeout(poll, 2_000)
    }
    timeout = window.setTimeout(poll, 1_000)
    return () => {
      controller.abort()
      window.clearTimeout(timeout)
    }
  }, [run?.id, run?.status])

  async function handleStart() {
    setPending(true)
    setError("")
    try {
      if (!sourceStart) throw new Error("Hãy chọn thời điểm nguồn")
      setRun(await startReplay(`${sourceStart}+07:00`, durationSeconds))
    } catch (startError) {
      setError(startError instanceof Error ? startError.message : "Không khởi động được replay")
    } finally {
      setPending(false)
    }
  }

  async function handleStop() {
    setPending(true)
    setError("")
    try {
      setRun(await stopCurrentReplay())
    } catch (stopError) {
      setError(stopError instanceof Error ? stopError.message : "Không dừng được replay")
    } finally {
      setPending(false)
    }
  }

  const progress = run?.progress
  return (
    <main className={`relative w-full overflow-hidden bg-background ${embedded ? "h-full" : "h-dvh"}`}>
      <MapCanvas city={city} mapMatchResult={null} showGraph={false} showTrafficDetails trafficRefreshToken={run?.status ?? null} />
      <CitySwitcher city={city} onChange={setCity} />

      {!embedded ? (
        <a href="/matching" className="absolute left-4 top-4 z-20 flex items-center gap-2 rounded-xl border border-white/10 bg-card/90 px-3 py-2 text-sm shadow-xl backdrop-blur-xl hover:bg-accent">
          <Route size={16} /> Matching
        </a>
      ) : null}

      <aside className="absolute bottom-4 right-4 top-20 z-20 w-[360px] overflow-y-auto rounded-2xl border border-white/10 bg-card/95 p-4 shadow-2xl backdrop-blur-xl">
        <div className="flex items-start justify-between gap-3">
          <div>
            <h1 className="font-semibold">Congestion real-time replay</h1>
            <p className="mt-1 text-xs leading-5 text-muted-foreground">Hai file GPS nguồn thật, không sinh bằng AI → pipeline production → Tile38 → bản đồ</p>
          </div>
          <Activity className={running ? "animate-pulse text-primary" : "text-muted-foreground"} size={20} />
        </div>

        <div className="mt-5 grid gap-4">
          <label className="grid gap-1.5 text-xs font-medium">
            Thời điểm nguồn
            <input type="datetime-local" step="1" required value={sourceStart} disabled={running} onChange={(event) => setSourceStart(event.target.value)} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 text-sm outline-none focus:border-primary" />
          </label>
          <label className="grid gap-1.5 text-xs font-medium">
            Thời lượng chạy thật
            <input type="number" min={15} max={300} step={1} value={durationSeconds} disabled={running} onChange={(event) => {
              const value = event.currentTarget.valueAsNumber
              if (Number.isFinite(value)) setDurationSeconds(value)
            }} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 text-sm outline-none focus:border-primary" />
            <span className="font-normal text-muted-foreground">15–300 giây. Mặc định 300 giây, tương đương 5 phút replay thời gian thực.</span>
          </label>
          <button type="button" disabled={pending} onClick={running ? handleStop : handleStart} className={`flex items-center justify-center gap-2 rounded-xl px-4 py-2.5 text-sm font-semibold disabled:opacity-50 ${running ? "bg-red-500/90 text-white" : "bg-primary text-primary-foreground"}`}>
            {running ? <Square size={16} /> : <Play size={16} />}
            {pending ? "Đang xử lý..." : running ? "Dừng replay" : "Bắt đầu replay 1x"}
          </button>
        </div>

        {error ? <p role="alert" className="mt-4 rounded-lg border border-red-400/20 bg-red-400/10 px-3 py-2 text-xs text-red-200">{error}</p> : null}

        <div className="mt-5 flex items-center justify-between rounded-xl border border-white/10 bg-background/45 px-3 py-2.5 text-xs">
          <span className="text-muted-foreground">Trạng thái</span>
          <strong className={run?.status === "failed" ? "text-red-300" : running ? "text-amber-300" : "text-emerald-300"}>{run?.phase ?? "Chưa chạy"}</strong>
        </div>
        <div className="mt-3 flex items-center gap-2 rounded-xl border border-white/10 bg-background/45 px-3 py-2.5 text-xs">
          <Clock3 size={14} className="text-primary" />
          <span className="text-muted-foreground">Source time:</span>
          <strong>{sourceTime(progress?.current_source_time)}</strong>
        </div>
        <div className="mt-3 grid grid-cols-2 gap-2">
          <Metric label="Driver nguồn" value={number(progress?.original_drivers)} />
          <Metric label="Đã chọn" value={number(progress?.selected_rows)} />
          <Metric label="Đã gửi" value={number(progress?.sent_rows)} />
          <Metric label="Kafka raw" value={number(progress?.published_rows)} />
          <Metric label="Lọc accuracy" value={number(progress?.filtered_rows)} />
          <Metric label="Canonical reject" value={number(progress?.canonical_rejected_rows)} />
          <Metric label="Dòng trùng" value={number(progress?.duplicate_rows)} />
          <Metric label="Schedule lag max" value={`${number(progress?.max_schedule_lag_ms)} ms`} />
        </div>
        <p className="mt-4 text-[11px] leading-5 text-muted-foreground">
          Bản đồ gọi Traffic API mỗi 30 giây. Congestion tính mỗi 60 giây bằng dữ liệu trong 180 giây gần nhất; UI không tự tạo màu nếu segment chưa đủ 5 tài xế.
        </p>
      </aside>
    </main>
  )
}
