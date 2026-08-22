import { useCallback, useEffect, useRef, useState } from "react"
import { Activity, ArrowLeft, Download, Gauge, Play, Square } from "lucide-react"

import { MapCanvas } from "@/components/map-canvas"
import {
  flushCongestionNow,
  getPipelinePerformance,
  type PipelinePerformanceSnapshot,
  type TrafficPerformanceSample,
} from "@/data/traffic-performance"
import {
  getCurrentSimulatorRun,
  startSimulatorRun,
  stopCurrentSimulatorRun,
  type SimulatorRun,
  type SimulatorRunInput,
  type SimulatorScenario,
} from "@/data/simulator"

type RunConfig = SimulatorRunInput & {
  traffic_refresh_ms: number
  auto_pan: boolean
  congestion_refresh_seconds: number
}

type HeapSample = { recorded_at: number; used_bytes: number }
type PerformanceWithMemory = Performance & { memory?: { usedJSHeapSize: number } }

const TERMINAL_STATUSES = new Set(["completed", "failed", "stopped"])

function percentile95(values: number[]) {
  if (values.length === 0) return 0
  const sorted = [...values].sort((left, right) => left - right)
  return sorted[Math.min(sorted.length - 1, Math.ceil(sorted.length * 0.95) - 1)]
}

function average(values: number[]) {
  if (values.length === 0) return 0
  return values.reduce((total, value) => total + value, 0) / values.length
}

function counterDelta(current: number | undefined, baseline: number | undefined) {
  return Math.max(0, (current ?? 0) - (baseline ?? 0))
}

function formatDuration(seconds: number) {
  const minutes = Math.floor(seconds / 60)
  return `${String(minutes).padStart(2, "0")}:${String(seconds % 60).padStart(2, "0")}`
}

function formatLatency(nanoseconds?: number) {
  return nanoseconds == null ? "—" : `${(nanoseconds / 1_000_000).toFixed(1)} ms`
}

function Metric({ label, value, detail }: { label: string; value: string; detail?: string }) {
  return (
    <div className="rounded-xl border border-white/10 bg-background/45 px-3 py-2.5">
      <div className="text-[11px] uppercase tracking-wide text-muted-foreground">{label}</div>
      <div className="mt-1 font-mono text-lg font-semibold text-foreground">{value}</div>
      {detail ? <div className="mt-0.5 text-xs text-muted-foreground">{detail}</div> : null}
    </div>
  )
}

export function TrafficPerformancePage({ embedded = false }: { embedded?: boolean }) {
  const [driverCount, setDriverCount] = useState(1_000)
  const [durationSeconds, setDurationSeconds] = useState(90)
  const [requestsPerMinute, setRequestsPerMinute] = useState(30)
  const [bikePercent, setBikePercent] = useState(70)
  const [scenario, setScenario] = useState<SimulatorScenario>("rush_hour")
  const [seed, setSeed] = useState(42)
  const [trafficRefreshMS, setTrafficRefreshMS] = useState(1_000)
  const [autoPan, setAutoPan] = useState(false)
  const [congestionRefreshSeconds, setCongestionRefreshSeconds] = useState(15)
  const [runConfig, setRunConfig] = useState<RunConfig | null>(null)
  const [backendRun, setBackendRun] = useState<SimulatorRun | null>(null)
  const [requestPending, setRequestPending] = useState(false)
  const [requestError, setRequestError] = useState("")
  const [measurementRunning, setMeasurementRunning] = useState(false)
  const [startedAt, setStartedAt] = useState(0)
  const [elapsedSeconds, setElapsedSeconds] = useState(0)
  const [latest, setLatest] = useState<TrafficPerformanceSample | null>(null)
  const [currentFPS, setCurrentFPS] = useState(0)
  const [longTaskSummary, setLongTaskSummary] = useState({ count: 0, duration_ms: 0 })
  const [currentHeap, setCurrentHeap] = useState<number | null>(null)
  const [pipeline, setPipeline] = useState<PipelinePerformanceSnapshot | null>(null)
  const [pipelineBaseline, setPipelineBaseline] = useState<PipelinePerformanceSnapshot | null>(null)
  const [flushPending, setFlushPending] = useState(false)
  const [lastFlushAt, setLastFlushAt] = useState(0)

  const samplesRef = useRef<TrafficPerformanceSample[]>([])
  const fpsSamplesRef = useRef<number[]>([])
  const longTasksRef = useRef<Array<{ recorded_at: number; duration_ms: number }>>([])
  const heapSamplesRef = useRef<HeapSample[]>([])
  const loadStartedRef = useRef(false)
  const flushInFlightRef = useRef(false)

  const handleTrafficSample = useCallback((sample: TrafficPerformanceSample) => {
    samplesRef.current.push(sample)
    setLatest(sample)
  }, [])

  function resetMeasurements() {
    samplesRef.current = []
    fpsSamplesRef.current = []
    longTasksRef.current = []
    heapSamplesRef.current = []
    setLatest(null)
    setCurrentFPS(0)
    setLongTaskSummary({ count: 0, duration_ms: 0 })
    setCurrentHeap(null)
    setElapsedSeconds(0)
  }

  async function startRun() {
    const input: SimulatorRunInput = {
      city: "hanoi",
      driver_count: driverCount,
      duration_seconds: durationSeconds,
      requests_per_minute: requestsPerMinute,
      bike_percent: bikePercent,
      scenario,
      seed,
    }
    const config: RunConfig = {
      ...input,
      traffic_refresh_ms: trafficRefreshMS,
      auto_pan: autoPan,
      congestion_refresh_seconds: congestionRefreshSeconds,
    }
    setRequestPending(true)
    setRequestError("")
    try {
      const baseline = await getPipelinePerformance()
      const run = await startSimulatorRun(input)
      resetMeasurements()
      loadStartedRef.current = false
      setRunConfig(config)
      setPipelineBaseline(baseline)
      setBackendRun(run)
      setStartedAt(0)
      setMeasurementRunning(false)
    } catch (error) {
      setRequestError(error instanceof Error ? error.message : "Không thể khởi động simulator")
    } finally {
      setRequestPending(false)
    }
  }

  const requestCongestionFlush = useCallback(async () => {
    if (flushInFlightRef.current) return
    flushInFlightRef.current = true
    setFlushPending(true)
    try {
      await flushCongestionNow()
      setLastFlushAt(Date.now())
      setRequestError("")
    } catch (error) {
      setRequestError(error instanceof Error ? error.message : "Không thể tính congestion ngay")
    } finally {
      flushInFlightRef.current = false
      setFlushPending(false)
    }
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    let timeoutID = 0
    const poll = async () => {
      try {
        setPipeline(await getPipelinePerformance(controller.signal))
      } catch (error) {
        if (!controller.signal.aborted) {
          setRequestError(error instanceof Error ? error.message : "Không đọc được performance pipeline")
        }
      }
      if (!controller.signal.aborted) timeoutID = window.setTimeout(poll, 1_000)
    }
    void poll()
    return () => {
      controller.abort()
      window.clearTimeout(timeoutID)
    }
  }, [])

  useEffect(() => {
    const controller = new AbortController()
    const restoreActiveRun = async () => {
      try {
        const [run, baseline] = await Promise.all([
          getCurrentSimulatorRun(controller.signal),
          getPipelinePerformance(controller.signal),
        ])
        if (controller.signal.aborted) return

        const config: RunConfig = {
          ...run.input,
          traffic_refresh_ms: trafficRefreshMS,
          auto_pan: autoPan,
          congestion_refresh_seconds: congestionRefreshSeconds,
        }
        if (run.status === "running") {
          setDriverCount(run.input.driver_count)
          setDurationSeconds(run.input.duration_seconds)
          setRequestsPerMinute(run.input.requests_per_minute)
          setBikePercent(run.input.bike_percent)
          setScenario(run.input.scenario)
          setSeed(run.input.seed)
        }
        setRunConfig(config)
        setPipelineBaseline(baseline)
        setBackendRun(run)
        if (run.status === "running" && run.phase === "running_load") {
          loadStartedRef.current = true
          const restoredStartedAt = Date.parse(run.started_at)
          setStartedAt(restoredStartedAt)
          setElapsedSeconds(Math.max(0, Math.floor((Date.now() - restoredStartedAt) / 1_000)))
          setMeasurementRunning(true)
        } else {
          setElapsedSeconds(run.input.duration_seconds)
          setMeasurementRunning(false)
        }
      } catch (error) {
        if (!controller.signal.aborted && !(error instanceof Error && error.message.includes("no performance run"))) {
          setRequestError(error instanceof Error ? error.message : "Không khôi phục được simulator đang chạy")
        }
      }
    }
    void restoreActiveRun()
    return () => controller.abort()
  }, [])

  useEffect(() => {
    if (backendRun?.status !== "running" || backendRun.phase !== "running_load" ||
      !pipeline?.runtime.demo_controls_enabled) return
    void requestCongestionFlush()
    const intervalID = window.setInterval(() => void requestCongestionFlush(), congestionRefreshSeconds * 1_000)
    return () => window.clearInterval(intervalID)
  }, [backendRun?.phase, backendRun?.status, congestionRefreshSeconds, pipeline?.runtime.demo_controls_enabled, requestCongestionFlush])

  async function stopRun() {
    setRequestPending(true)
    setRequestError("")
    try {
      const run = await stopCurrentSimulatorRun()
      setBackendRun(run)
    } catch (error) {
      setRequestError(error instanceof Error ? error.message : "Không thể dừng simulator")
    } finally {
      setRequestPending(false)
    }
  }

  useEffect(() => {
    if (!backendRun || TERMINAL_STATUSES.has(backendRun.status)) return
    let timeoutID = 0
    const controller = new AbortController()
    const poll = async () => {
      try {
        const run = await getCurrentSimulatorRun(controller.signal)
        setBackendRun(run)
        if (run.phase === "running_load" && !loadStartedRef.current) {
          loadStartedRef.current = true
          setStartedAt(Date.now())
          setMeasurementRunning(true)
        }
        if (TERMINAL_STATUSES.has(run.status)) {
          setMeasurementRunning(false)
          return
        }
      } catch (error) {
        if (!controller.signal.aborted) {
          setRequestError(error instanceof Error ? error.message : "Không đọc được trạng thái simulator")
        }
      }
      if (!controller.signal.aborted) timeoutID = window.setTimeout(poll, 2_000)
    }
    timeoutID = window.setTimeout(poll, 1_000)
    return () => {
      controller.abort()
      window.clearTimeout(timeoutID)
    }
  }, [backendRun?.id, backendRun?.status])

  useEffect(() => {
    if (!measurementRunning || !runConfig) return
    let animationFrame = 0
    let frameCount = 0
    let frameWindowStarted = performance.now()
    let longTaskObserver: PerformanceObserver | null = null

    const measureFrames = (now: number) => {
      frameCount++
      const windowDuration = now - frameWindowStarted
      if (windowDuration >= 1_000) {
        const fps = frameCount * 1_000 / windowDuration
        fpsSamplesRef.current.push(fps)
        setCurrentFPS(fps)
        frameCount = 0
        frameWindowStarted = now
      }
      animationFrame = window.requestAnimationFrame(measureFrames)
    }
    animationFrame = window.requestAnimationFrame(measureFrames)

    if (typeof PerformanceObserver !== "undefined" && PerformanceObserver.supportedEntryTypes.includes("longtask")) {
      longTaskObserver = new PerformanceObserver((list) => {
        for (const entry of list.getEntries()) {
          longTasksRef.current.push({ recorded_at: Date.now(), duration_ms: entry.duration })
        }
        setLongTaskSummary({
          count: longTasksRef.current.length,
          duration_ms: longTasksRef.current.reduce((total, task) => total + task.duration_ms, 0),
        })
      })
      longTaskObserver.observe({ type: "longtask" })
    }

    const sampleHeap = () => {
      const usedBytes = (performance as PerformanceWithMemory).memory?.usedJSHeapSize
      if (usedBytes == null) return
      heapSamplesRef.current.push({ recorded_at: Date.now(), used_bytes: usedBytes })
      setCurrentHeap(usedBytes)
    }
    sampleHeap()
    const heapInterval = window.setInterval(sampleHeap, 5_000)
    const elapsedInterval = window.setInterval(() => {
      setElapsedSeconds(Math.floor((Date.now() - startedAt) / 1_000))
    }, 1_000)

    return () => {
      window.cancelAnimationFrame(animationFrame)
      window.clearInterval(heapInterval)
      window.clearInterval(elapsedInterval)
      longTaskObserver?.disconnect()
    }
  }, [measurementRunning, runConfig, startedAt])

  const featureStateP95 = percentile95(samplesRef.current.map((sample) => sample.feature_state_ms))
  const totalP95 = percentile95(samplesRef.current.map((sample) => sample.total_ms))
  const averageFPS = average(fpsSamplesRef.current)
  const firstHeap = heapSamplesRef.current[0]?.used_bytes
  const heapGrowth = currentHeap != null && firstHeap != null ? currentHeap - firstHeap : null
  const running = backendRun?.status === "running"
  const vegeta = backendRun?.vegeta_report

  function exportReport() {
    if (!runConfig) return
    const report = {
      generated_at: new Date().toISOString(),
      config: runConfig,
      backend_run: backendRun,
      summary: {
        elapsed_seconds: elapsedSeconds,
        updates: samplesRef.current.length,
        latest_visible_edges: latest?.visible_edges ?? 0,
        feature_state_p95_ms: featureStateP95,
        total_update_p95_ms: totalP95,
        average_fps: averageFPS,
        long_task_count: longTaskSummary.count,
        long_task_duration_ms: longTaskSummary.duration_ms,
        heap_growth_bytes: heapGrowth,
      },
      traffic_samples: samplesRef.current,
      fps_samples: fpsSamplesRef.current,
      long_tasks: longTasksRef.current,
      heap_samples: heapSamplesRef.current,
    }
    const url = URL.createObjectURL(new Blob([JSON.stringify(report, null, 2)], { type: "application/json" }))
    const anchor = document.createElement("a")
    anchor.href = url
    anchor.download = `traffic-full-pipeline-${Date.now()}.json`
    anchor.click()
    URL.revokeObjectURL(url)
  }

  return (
    <main className={`${embedded ? "h-full" : "h-dvh"} overflow-y-auto bg-background`}>
      {!embedded ? <header className="border-b border-white/10 bg-card/80 backdrop-blur-xl">
        <div className="mx-auto flex max-w-[1600px] items-center justify-between gap-4 px-5 py-4">
          <div className="flex items-center gap-3">
            <a href="/matching" aria-label="Quay lại trang matching" className="rounded-lg border border-white/10 p-2 text-muted-foreground hover:bg-accent hover:text-foreground">
              <ArrowLeft size={18} />
            </a>
            <div>
              <h1 className="font-semibold">Full-pipeline traffic performance</h1>
              <p className="text-xs text-muted-foreground">Stateful GPS → Vegeta → Kafka → GraphHopper → congestion → Tile38 → MapLibre</p>
            </div>
          </div>
          <span className="rounded-full border border-amber-300/20 bg-amber-300/10 px-3 py-1 text-xs text-amber-200">
            Test collections only
          </span>
        </div>
      </header> : null}

      <div className="mx-auto grid max-w-[1600px] gap-5 p-5 xl:grid-cols-[360px_1fr]">
        <aside className="grid content-start gap-4">
          <section className="grid gap-4 rounded-2xl border border-white/10 bg-card p-5 shadow-xl">
            <div>
              <h2 className="font-semibold">Cấu hình simulator Hà Nội</h2>
              <p className="mt-1 text-xs leading-5 text-muted-foreground">Mỗi request là một GPS tick chứa đủ số driver đã chọn.</p>
            </div>
            <label className="grid gap-1.5 text-sm font-medium">Số driver
              <select disabled={running || requestPending} value={driverCount} onChange={(event) => setDriverCount(Number(event.target.value))} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 disabled:opacity-50">
                {[1000, 5000, 10000, 20000, 40000].map((value) => <option key={value} value={value}>{value.toLocaleString("vi-VN")}</option>)}
              </select>
            </label>
            <label className="grid gap-1.5 text-sm font-medium">Thời gian chạy (giây)
              <input disabled={running || requestPending} type="number" min={15} max={300} step={1} value={durationSeconds} onChange={(event) => {
                const value = event.currentTarget.valueAsNumber
                if (Number.isFinite(value)) setDurationSeconds(value)
              }} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 disabled:opacity-50" />
              <span className="text-xs font-normal text-muted-foreground">15–300 giây. Mốc tối đa 300 giây tương đương 5 phút thời gian thực.</span>
            </label>
            <label className="grid gap-1.5 text-sm font-medium">Chu kỳ GPS
              <select disabled={running || requestPending} value={requestsPerMinute} onChange={(event) => setRequestsPerMinute(Number(event.target.value))} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 disabled:opacity-50">
                <option value={12}>5 giây — 12 batch/phút</option><option value={30}>2 giây — 30 batch/phút</option><option value={60}>1 giây — stress</option>
              </select>
            </label>
            <label className="grid gap-1.5 text-sm font-medium">Tỷ lệ xe máy
              <select disabled={running || requestPending} value={bikePercent} onChange={(event) => setBikePercent(Number(event.target.value))} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 disabled:opacity-50">
                {[0, 30, 50, 70, 100].map((value) => <option key={value} value={value}>{value}% bike · {100 - value}% car</option>)}
              </select>
            </label>
            <label className="grid gap-1.5 text-sm font-medium">Kịch bản
              <select disabled={running || requestPending} value={scenario} onChange={(event) => setScenario(event.target.value as SimulatorScenario)} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 disabled:opacity-50">
                <option value="realistic">Thực tế — tốc độ riêng, dừng ngắn, GPS noise</option><option value="normal">Bình thường</option><option value="rush_hour">Giờ cao điểm — dồn xe vào hotspot</option><option value="stop_go">Stop-and-go</option>
              </select>
            </label>
            <label className="grid gap-1.5 text-sm font-medium">Seed
              <input disabled={running || requestPending} type="number" value={seed} onChange={(event) => setSeed(Number(event.target.value))} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 disabled:opacity-50" />
            </label>
            <label className="grid gap-1.5 text-sm font-medium">Traffic API refresh
              <select disabled={running || requestPending} value={trafficRefreshMS} onChange={(event) => setTrafficRefreshMS(Number(event.target.value))} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 disabled:opacity-50">
                <option value={1000}>1 giây — UI stress</option><option value={5000}>5 giây</option><option value={30000}>30 giây — production</option>
              </select>
            </label>
            <label className="grid gap-1.5 text-sm font-medium">Demo tính congestion
              <select disabled={running || requestPending} value={congestionRefreshSeconds} onChange={(event) => setCongestionRefreshSeconds(Number(event.target.value))} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 disabled:opacity-50">
                <option value={15}>Mỗi 15 giây</option><option value={30}>Mỗi 30 giây</option><option value={60}>Mỗi 1 phút</option>
              </select>
              <span className="text-xs font-normal text-muted-foreground">Window backend giữ {pipeline?.runtime.congestion_window_seconds ?? 0} giây; demo chỉ ép tính lại sớm.</span>
            </label>
            <label className="flex items-center gap-2 text-sm font-medium"><input disabled={running || requestPending} type="checkbox" checked={autoPan} onChange={(event) => setAutoPan(event.target.checked)} />Tự động di chuyển bản đồ</label>
            <div className="grid grid-cols-2 gap-2">
              <button type="button" disabled={running || requestPending} onClick={startRun} className="flex items-center justify-center gap-2 rounded-xl bg-primary px-3 py-2.5 font-semibold text-primary-foreground disabled:opacity-40"><Play size={17} /> Chạy</button>
              <button type="button" disabled={!running || requestPending} onClick={stopRun} className="flex items-center justify-center gap-2 rounded-xl border border-white/10 px-3 py-2.5 font-semibold disabled:opacity-40"><Square size={16} /> Dừng</button>
            </div>
            <button type="button" disabled={flushPending || !pipeline?.runtime.demo_controls_enabled} onClick={() => void requestCongestionFlush()} className="flex items-center justify-center gap-2 rounded-xl border border-amber-300/20 bg-amber-300/10 px-3 py-2.5 text-sm font-semibold text-amber-200 disabled:opacity-40">
              <Activity size={16} /> {flushPending ? "Đang tính congestion..." : "Tính congestion ngay"}
            </button>
            <button type="button" disabled={!runConfig} onClick={exportReport} className="flex items-center justify-center gap-2 rounded-xl border border-white/10 px-3 py-2.5 text-sm font-medium disabled:opacity-40"><Download size={16} /> Xuất JSON report</button>
            {requestError ? <p role="alert" className="rounded-lg border border-red-400/20 bg-red-400/10 p-3 text-sm text-red-200">{requestError}</p> : null}
            {backendRun?.error ? <p role="alert" className="rounded-lg border border-red-400/20 bg-red-400/10 p-3 text-sm text-red-200">{backendRun.error}</p> : null}
          </section>

          <section className="grid grid-cols-2 gap-2 rounded-2xl border border-white/10 bg-card p-3">
            <Metric label="Backend" value={backendRun?.status ?? "idle"} detail={backendRun?.phase ?? "Chưa có run"} />
            <Metric label="Thời gian" value={formatDuration(elapsedSeconds)} detail={measurementRunning ? "Đang đo" : "Đã dừng"} />
            <Metric label="Expected GPS" value={(backendRun?.expected_points ?? 0).toLocaleString("vi-VN")} />
            <Metric label="Vegeta requests" value={String(vegeta?.requests ?? 0)} detail={vegeta?.success == null ? "—" : `${(vegeta.success * 100).toFixed(1)}% success`} />
            <Metric label="Vegeta p95" value={formatLatency(vegeta?.latencies?.["95th"])} />
            <Metric label="Visible edges" value={String(latest?.visible_edges ?? 0)} />
            <Metric label="Payload" value={`${((latest?.payload_bytes ?? 0) / 1024).toFixed(1)} KB`} />
            <Metric label="Feature state" value={`${(latest?.feature_state_ms ?? 0).toFixed(1)} ms`} detail={`p95 ${featureStateP95.toFixed(1)} ms`} />
            <Metric label="Total update" value={`${(latest?.total_ms ?? 0).toFixed(1)} ms`} detail={`p95 ${totalP95.toFixed(1)} ms`} />
            <Metric label="FPS" value={currentFPS.toFixed(1)} detail={`avg ${averageFPS.toFixed(1)}`} />
            <Metric label="Long tasks" value={String(longTaskSummary.count)} detail={`${longTaskSummary.duration_ms.toFixed(0)} ms`} />
            <Metric label="JS heap" value={currentHeap == null ? "N/A" : `${(currentHeap / 1048576).toFixed(1)} MB`} detail={heapGrowth == null ? "Chromium only" : `Δ ${(heapGrowth / 1048576).toFixed(1)} MB`} />
            <Metric label="GPS → Kafka" value={counterDelta(pipeline?.api.gps_published, pipelineBaseline?.api.gps_published).toLocaleString("vi-VN")} detail={`${counterDelta(pipeline?.api.gps_rejected, pipelineBaseline?.api.gps_rejected)} rejected`} />
            <Metric label="Map matched" value={counterDelta(pipeline?.match.matched, pipelineBaseline?.match.matched).toLocaleString("vi-VN")} detail={`${counterDelta(pipeline?.match.unmatched, pipelineBaseline?.match.unmatched)} unmatched`} />
            <Metric label="Traffic eligible" value={counterDelta(pipeline?.match.traffic_eligible, pipelineBaseline?.match.traffic_eligible).toLocaleString("vi-VN")} />
            <Metric label="Congestion used" value={counterDelta(pipeline?.congestion.used, pipelineBaseline?.congestion.used).toLocaleString("vi-VN")} detail={`${counterDelta(pipeline?.congestion.buckets_flushed, pipelineBaseline?.congestion.buckets_flushed)} buckets`} />
            <Metric label="Tile38 updates" value={counterDelta(pipeline?.congestion.tile38_updates, pipelineBaseline?.congestion.tile38_updates).toLocaleString("vi-VN")} detail={`${counterDelta(pipeline?.congestion.tile38_failed, pipelineBaseline?.congestion.tile38_failed)} failed`} />
            <Metric label="Backend cadence" value={`${pipeline?.runtime.congestion_update_interval_seconds ?? 0}s`} detail={`window ${pipeline?.runtime.congestion_window_seconds ?? 0}s`} />
            <Metric label="Demo flush" value={lastFlushAt === 0 ? "Chưa" : new Date(lastFlushAt).toLocaleTimeString("vi-VN")} detail={`mỗi ${congestionRefreshSeconds}s`} />
          </section>
        </aside>

        <section className="relative min-h-[720px] overflow-hidden rounded-2xl border border-white/10 bg-card shadow-xl">
          {runConfig ? (
            <MapCanvas city="hanoi" mapMatchResult={null} showGraph={false} trafficMode="live" trafficRefreshMs={runConfig.traffic_refresh_ms} autoPan={runConfig.auto_pan} onTrafficPerformanceSample={handleTrafficSample} />
          ) : (
            <div className="flex h-full min-h-[720px] flex-col items-center justify-center px-8 text-center">
              {backendRun ? <Gauge className="text-primary" size={36} /> : <Activity className="text-primary" size={36} />}
              <h2 className="mt-4 font-semibold">Chưa chạy full-pipeline simulator</h2>
              <p className="mt-2 max-w-lg text-sm leading-6 text-muted-foreground">Chọn cấu hình rồi bấm Chạy. GPS sẽ đi qua backend thật và bản đồ chỉ đọc kết quả từ Traffic API.</p>
            </div>
          )}
        </section>
      </div>
    </main>
  )
}
