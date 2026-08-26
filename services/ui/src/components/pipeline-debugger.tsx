import { useEffect, useMemo, useState } from "react"
import {
  Check,
  ChevronRight,
  CircleAlert,
  Clock3,
  FileUp,
  Filter,
  LoaderCircle,
  MapPinned,
  Play,
  Radio,
  RotateCcw,
  Route,
  Sigma,
  Upload,
  Zap,
} from "lucide-react"

import stopAndGoFixture from "../../../../data/gps-fake/e2e_cua_nam_stop_and_go_195s.csv?raw"
import stationaryFixture from "../../../../data/gps-fake/stationary_cua_nam_140s.csv?raw"
import crossWayFixture from "../../../../data/gps-fake/stationary_cua_nam_cross_way_140s.csv?raw"
import filterEffectFixture from "../../../../data/gps-fake/demo_filter_effect.csv?raw"

import { MapCanvas, type DebugMapPoint } from "@/components/map-canvas"
import {
  createE2ERun,
  getE2ERun,
  type E2EInputDecision,
  type E2ERun,
  type E2EStage,
  type E2EStageStatus,
} from "@/data/e2e-test"
import { flushCongestionNow } from "@/data/traffic-performance"

type DemoStage = E2EStage & { number: string; icon: typeof Upload }

const PRESETS = [
  {
    id: "filter-effect",
    label: "GPS có nhiễu",
    description: "Có accuracy 35 m, OFFLINE, loại xe lạ và một dòng không parse được.",
    fileName: "demo-filter-effect.csv",
    csv: filterEffectFixture,
  },
  {
    id: "stop-go",
    label: "Stop & go",
    description: "Trace 195 giây có chuyển động và dừng, dùng để xem toàn pipeline.",
    fileName: "e2e-stop-and-go.csv",
    csv: stopAndGoFixture,
  },
  {
    id: "traffic-light",
    label: "Dừng đèn đỏ",
    description: "Xe đứng yên 140 giây, minh hoạ Trip Gate và stationary anchor.",
    fileName: "stationary-traffic-light.csv",
    csv: stationaryFixture,
  },
  {
    id: "cross-way",
    label: "Gần giao lộ",
    description: "Điểm đứng gần cạnh giao nhau, minh hoạ rủi ro chọn sai segment.",
    fileName: "stationary-cross-way.csv",
    csv: crossWayFixture,
  },
] as const

const STATUS_STYLES: Record<E2EStageStatus, string> = {
  waiting: "border-border bg-muted/45 text-muted-foreground",
  processing: "border-amber-300/25 bg-amber-300/10 text-amber-200",
  complete: "border-primary/25 bg-primary/10 text-primary",
  failed: "border-red-300/25 bg-red-300/10 text-red-200",
}

function stageStatusIcon(status: E2EStageStatus) {
  if (status === "complete") return <Check className="h-3.5 w-3.5" />
  if (status === "failed") return <CircleAlert className="h-3.5 w-3.5" />
  if (status === "processing") return <LoaderCircle className="h-3.5 w-3.5 animate-spin" />
  return <Clock3 className="h-3.5 w-3.5" />
}

function sourceStage(run: E2ERun): DemoStage {
  const decisions = run.debug_trace?.input_decisions ?? []
  return {
    key: "source",
    number: "01",
    icon: FileUp,
    title: "CSV nguồn",
    status: "complete",
    description: "Dữ liệu nguyên bản trước khi canonical validation thay đổi hoặc loại bất kỳ dòng nào.",
    count: decisions.length,
    details: { rows_observed: decisions.length },
  }
}

function displayStages(run: E2ERun | null): DemoStage[] {
  if (!run) {
    return [
      ["source", "CSV nguồn", FileUp],
      ["canonical", "Lọc GPS", Filter],
      ["kafka_raw", "Kafka raw", Radio],
      ["map_matching", "Map matching", Route],
      ["kafka_matched", "Matched", MapPinned],
      ["congestion", "Accumulator", Sigma],
      ["tile38", "Xuất bản", Zap],
    ].map(([key, title, icon], index) => ({
      key: String(key), title: String(title), icon: icon as typeof Upload,
      number: String(index + 1).padStart(2, "0"), status: "waiting", description: "Chưa có dữ liệu.",
    }))
  }
  const icons: Record<string, typeof Upload> = {
    input: Filter,
    kafka_raw: Radio,
    map_matching: Route,
    kafka_matched: MapPinned,
    congestion: Sigma,
    tile38: Zap,
  }
  return [sourceStage(run), ...run.stages.map((stage, index) => ({
    ...stage,
    key: stage.key === "input" ? "canonical" : stage.key,
    title: stage.key === "input" ? "Lọc GPS" : stage.title.replace(/^\d+\.\s*/, ""),
    number: String(index + 2).padStart(2, "0"),
    icon: icons[stage.key] ?? Radio,
  }))]
}

function runMapFocus(run: E2ERun | null): [number, number] | null {
  const event = run?.debug_trace?.input_decisions.find((decision) => decision.event)?.event
  return event ? [event.lng, event.lat] : null
}

function trafficRefreshToken(run: E2ERun | null) {
  const updatedAt = run?.tile38?.updated_at
  return typeof updatedAt === "string" || typeof updatedAt === "number" ? updatedAt : null
}

function decisionPoints(run: E2ERun | null, selectedKey: string): DebugMapPoint[] {
  const decisions = run?.debug_trace?.input_decisions ?? []
  const showFiltered = selectedKey === "source" || selectedKey === "canonical"
  return decisions.flatMap((decision) => {
    if (!decision.event || (!showFiltered && decision.decision !== "accepted")) return []
    return [{
      row: decision.row,
      longitude: decision.event.lng,
      latitude: decision.event.lat,
      decision: selectedKey === "source" ? "accepted" as const : decision.decision,
      reason: selectedKey === "source" ? "raw_input" : decision.reason,
    }]
  })
}

function DecisionTable({ decisions }: { decisions: E2EInputDecision[] }) {
  return (
    <div className="overflow-x-auto rounded-xl border border-border">
      <table className="w-full min-w-[760px] text-left text-xs">
        <thead className="bg-muted/55 text-[10px] uppercase tracking-wide text-muted-foreground">
          <tr>
            <th className="px-3 py-2.5">Dòng</th>
            <th className="px-3 py-2.5">Quyết định</th>
            <th className="px-3 py-2.5">Lý do</th>
            <th className="px-3 py-2.5">Accuracy</th>
            <th className="px-3 py-2.5">Speed</th>
            <th className="px-3 py-2.5">Status</th>
          </tr>
        </thead>
        <tbody>
          {decisions.slice(0, 80).map((decision) => (
            <tr key={decision.row} className="border-t border-border">
              <td className="px-3 py-2.5 font-mono">{decision.row}</td>
              <td className="px-3 py-2.5">
                <span className={`rounded-md border px-2 py-1 font-medium ${decision.decision === "accepted" ? "border-primary/25 bg-primary/10 text-primary" : decision.decision === "filtered" ? "border-red-300/25 bg-red-300/10 text-red-200" : "border-border bg-muted text-muted-foreground"}`}>
                  {decision.decision}
                </span>
              </td>
              <td className="px-3 py-2.5 font-mono text-[11px] text-muted-foreground">{decision.reason}</td>
              <td className="px-3 py-2.5 font-mono">{decision.event?.horizontal_acc ?? "—"} m</td>
              <td className="px-3 py-2.5 font-mono">{decision.event?.speed ?? "—"} m/s</td>
              <td className="px-3 py-2.5">{decision.event?.status ?? "Không parse được"}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

function KeyValueGrid({ value }: { value: Record<string, unknown> }) {
  const entries = Object.entries(value).filter(([, item]) => !Array.isArray(item) && (typeof item !== "object" || item === null))
  return (
    <dl className="grid gap-2 sm:grid-cols-2 xl:grid-cols-4">
      {entries.map(([key, item]) => (
        <div key={key} className="rounded-lg border border-border bg-background/45 px-3 py-2.5">
          <dt className="text-[9px] uppercase tracking-wide text-muted-foreground">{key.replaceAll("_", " ")}</dt>
          <dd className="mt-1 break-all font-mono text-xs">{item == null || item === "" ? "—" : String(item)}</dd>
        </div>
      ))}
    </dl>
  )
}

function StageInspector({ stage, run }: { stage: DemoStage; run: E2ERun }) {
  const decisions = run.debug_trace?.input_decisions ?? []
  const accepted = decisions.filter((item) => item.decision === "accepted").length
  const filtered = decisions.filter((item) => item.decision === "filtered").length
  const rejected = decisions.filter((item) => item.decision === "rejected").length
  const originalStage = run.stages.find((item) => (item.key === "input" ? "canonical" : item.key) === stage.key)
  const details = originalStage?.details ?? stage.details ?? {}

  if (stage.key === "source" || stage.key === "canonical") {
    return (
      <div className="grid gap-4">
        <div className="grid gap-3 sm:grid-cols-4">
          <KeyValueGrid value={{ source_rows: decisions.length, accepted, filtered, rejected }} />
        </div>
        <div className="flex flex-wrap items-center gap-4 text-[11px] text-muted-foreground">
          <span className="flex items-center gap-2"><i className="h-2.5 w-2.5 rounded-full bg-primary" />Được giữ</span>
          <span className="flex items-center gap-2"><i className="h-2.5 w-2.5 rounded-full bg-red-400" />Bị lọc</span>
          <span>Điểm không parse được vẫn có trong bảng nhưng không thể đặt lên bản đồ.</span>
        </div>
        <DecisionTable decisions={decisions} />
      </div>
    )
  }

  if (stage.key === "congestion") {
    return (
      <div className="grid gap-4 lg:grid-cols-[1fr_0.9fr]">
        <div className="rounded-xl border border-primary/20 bg-primary/[0.06] p-4">
          <div className="font-mono text-[10px] uppercase tracking-[0.18em] text-primary">Time-weighted average</div>
          <div className="mt-4 rounded-lg bg-background/70 p-4 text-center font-mono text-sm">
            weighted ratio = Σ(speed ratio × time weight) / Σ(time weight)
          </div>
          <p className="mt-3 text-xs leading-5 text-muted-foreground">Chỉ observation hợp lệ, có traversal key, reference speed và đủ điều kiện traffic mới đóng góp vào accumulator.</p>
        </div>
        <KeyValueGrid value={details as Record<string, unknown>} />
      </div>
    )
  }

  if (stage.key === "tile38") {
    return <KeyValueGrid value={(run.tile38 ?? {}) as Record<string, unknown>} />
  }

  const samples = Array.isArray((details as Record<string, unknown>).samples)
    ? (details as Record<string, unknown>).samples as unknown[]
    : []
  return (
    <div className="grid gap-4">
      <KeyValueGrid value={details as Record<string, unknown>} />
      {samples.length > 0 ? (
        <pre className="max-h-72 overflow-auto rounded-xl border border-border bg-background/55 p-4 text-[10px] leading-5 text-muted-foreground">{JSON.stringify(samples.slice(0, 8), null, 2)}</pre>
      ) : null}
    </div>
  )
}

export function PipelineDebugger() {
  const [csv, setCSV] = useState("")
  const [sourceName, setSourceName] = useState("")
  const [presetID, setPresetID] = useState("")
  const [city, setCity] = useState<"hanoi" | "hochiminh">("hanoi")
  const [driverCount, setDriverCount] = useState(5)
  const [expectedTraversalKey, setExpectedTraversalKey] = useState("")
  const [run, setRun] = useState<E2ERun | null>(null)
  const [runCity, setRunCity] = useState<"hanoi" | "hochiminh">("hanoi")
  const [selectedStage, setSelectedStage] = useState(0)
  const [submitting, setSubmitting] = useState(false)
  const [flushing, setFlushing] = useState(false)
  const [error, setError] = useState("")
  const [notice, setNotice] = useState("")

  const stages = useMemo(() => displayStages(run), [run])
  const activeStage = stages[Math.min(selectedStage, stages.length - 1)]
  const debugPoints = useMemo(() => decisionPoints(run, activeStage.key), [activeStage.key, run?.run_id])
  const matchedReady = run?.stages.some((stage) => stage.key === "kafka_matched" && stage.status === "complete") === true

  useEffect(() => {
    if (!run || run.status !== "running") return
    let cancelled = false
    let timeout = 0
    const poll = async () => {
      try {
        const next = await getE2ERun(run.run_id)
        if (cancelled) return
        setRun(next)
        setError("")
        const currentStages = displayStages(next)
        const processingIndex = currentStages.findIndex((stage) => stage.status === "processing")
        const nextWaitingIndex = currentStages.findIndex((stage) => stage.status === "waiting")
        setSelectedStage(processingIndex >= 0 ? processingIndex : nextWaitingIndex > 0 ? nextWaitingIndex - 1 : currentStages.length - 1)
        if (next.status === "running") timeout = window.setTimeout(poll, next.next_poll_ms ?? 2_000)
      } catch (pollError) {
        if (cancelled) return
        setError(pollError instanceof Error ? pollError.message : "Không đọc được trạng thái E2E")
        timeout = window.setTimeout(poll, 3_000)
      }
    }
    timeout = window.setTimeout(poll, run.next_poll_ms ?? 2_000)
    return () => {
      cancelled = true
      window.clearTimeout(timeout)
    }
  }, [run?.run_id, run?.status])

  function choosePreset(preset: typeof PRESETS[number]) {
    setCSV(preset.csv)
    setSourceName(preset.fileName)
    setPresetID(preset.id)
    setRun(null)
    setSelectedStage(0)
    setError("")
    setNotice(`Đã nạp case ${preset.label}. Bấm chạy để đưa dữ liệu qua pipeline thật.`)
  }

  async function chooseFile(file: File | null) {
    if (!file) return
    setCSV(await file.text())
    setSourceName(file.name)
    setPresetID("")
    setRun(null)
    setSelectedStage(0)
    setError("")
    setNotice("")
  }

  async function startRun() {
    setError("")
    setNotice("")
    if (!csv.trim()) {
      setError("Hãy chọn case demo hoặc tải một file CSV.")
      return
    }
    const traversalKey = expectedTraversalKey.trim()
    if (traversalKey && !/^\d+$/.test(traversalKey)) {
      setError("Traversal key phải là số nguyên dương.")
      return
    }
    setSubmitting(true)
    setRun(null)
    setSelectedStage(0)
    try {
      const created = await createE2ERun({
        csv, city, driverCount,
        expectedTraversalKey: traversalKey || undefined,
      })
      setRunCity(city)
      setRun(created)
      setSelectedStage(1)
    } catch (startError) {
      setError(startError instanceof Error ? startError.message : "Không tạo được E2E run")
    } finally {
      setSubmitting(false)
    }
  }

  async function flushNow() {
    setFlushing(true)
    setError("")
    setNotice("")
    try {
      await flushCongestionNow()
      setNotice("Đã đóng accumulator hiện tại. Đang chờ Tile38 xuất bản trạng thái mới.")
      setSelectedStage(5)
    } catch (flushError) {
      setError(flushError instanceof Error ? flushError.message : "Không flush được congestion")
    } finally {
      setFlushing(false)
    }
  }

  function reset() {
    setRun(null)
    setSelectedStage(0)
    setError("")
    setNotice("")
  }

  return (
    <div className="grid h-full min-h-0 bg-background lg:grid-cols-[330px_1fr]">
      <aside className="overflow-y-auto border-r border-border bg-card/55 p-4">
        <div>
          <div className="font-mono text-[9px] uppercase tracking-[0.2em] text-primary">Demo input</div>
          <h2 className="mt-1 text-lg font-semibold tracking-[-0.02em]">Chọn một câu chuyện dữ liệu</h2>
          <p className="mt-2 text-xs leading-5 text-muted-foreground">Mỗi case đi qua backend production pipeline; Manager chỉ thu thập bằng chứng để giải thích.</p>
        </div>

        <div className="mt-5 grid gap-2">
          {PRESETS.map((preset) => (
            <button key={preset.id} type="button" disabled={run?.status === "running"} onClick={() => choosePreset(preset)} className={`rounded-xl border p-3 text-left transition ${presetID === preset.id ? "border-primary/40 bg-primary/10" : "border-border bg-background/45 hover:border-primary/25"}`}>
              <span className="flex items-center justify-between text-sm font-semibold">
                {preset.label}
                {presetID === preset.id ? <Check className="h-4 w-4 text-primary" /> : <ChevronRight className="h-4 w-4 text-muted-foreground" />}
              </span>
              <span className="mt-1 block text-[10px] leading-4 text-muted-foreground">{preset.description}</span>
            </button>
          ))}
        </div>

        <label className="mt-3 flex cursor-pointer items-center justify-center gap-2 rounded-xl border border-dashed border-border bg-background/35 px-3 py-3 text-xs text-muted-foreground transition hover:border-primary/40 hover:text-foreground">
          <FileUp className="h-4 w-4" />
          {sourceName || "Hoặc tải CSV riêng"}
          <input type="file" accept=".csv,text/csv" className="sr-only" disabled={run?.status === "running"} onChange={(event) => void chooseFile(event.target.files?.[0] ?? null)} />
        </label>

        <div className="mt-5 grid grid-cols-2 gap-3">
          <label className="grid gap-1.5 text-xs font-medium">
            Thành phố
            <select value={city} disabled={run?.status === "running"} onChange={(event) => setCity(event.target.value as typeof city)} className="rounded-lg border border-border bg-background px-3 py-2 text-sm">
              <option value="hanoi">Hà Nội</option>
              <option value="hochiminh">TP.HCM</option>
            </select>
          </label>
          <label className="grid gap-1.5 text-xs font-medium">
            Số driver
            <input type="number" min={1} max={20} value={driverCount} disabled={run?.status === "running"} onChange={(event) => setDriverCount(event.currentTarget.valueAsNumber || 1)} className="rounded-lg border border-border bg-background px-3 py-2 text-sm" />
          </label>
        </div>
        <label className="mt-3 grid gap-1.5 text-xs font-medium">
          Expected traversal key
          <input value={expectedTraversalKey} disabled={run?.status === "running"} onChange={(event) => setExpectedTraversalKey(event.target.value)} placeholder="Để trống để tự suy ra" inputMode="numeric" className="rounded-lg border border-border bg-background px-3 py-2 text-sm" />
        </label>

        {error ? <p role="alert" className="mt-3 rounded-lg border border-red-300/20 bg-red-300/10 px-3 py-2 text-xs leading-5 text-red-200">{error}</p> : null}
        {notice ? <p role="status" className="mt-3 rounded-lg border border-primary/20 bg-primary/10 px-3 py-2 text-xs leading-5 text-primary">{notice}</p> : null}

        <div className="mt-4 grid gap-2">
          <button type="button" onClick={() => void startRun()} disabled={submitting || run?.status === "running"} className="flex items-center justify-center gap-2 rounded-xl bg-primary px-4 py-3 text-sm font-semibold text-primary-foreground disabled:opacity-45">
            {submitting ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Play className="h-4 w-4" />}
            {submitting ? "Đang gửi CSV…" : run?.status === "running" ? "Pipeline đang chạy" : "Chạy pipeline"}
          </button>
          {run?.status === "running" ? (
            <button type="button" onClick={() => void flushNow()} disabled={!matchedReady || flushing} className="flex items-center justify-center gap-2 rounded-xl border border-amber-300/25 bg-amber-300/10 px-4 py-3 text-xs font-semibold text-amber-200 disabled:opacity-40">
              {flushing ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Zap className="h-4 w-4" />}
              {matchedReady ? "Tính congestion ngay" : "Chờ matching hoàn thành"}
            </button>
          ) : null}
          {run ? <button type="button" onClick={reset} className="flex items-center justify-center gap-2 rounded-lg px-3 py-2 text-xs text-muted-foreground hover:bg-muted hover:text-foreground"><RotateCcw className="h-3.5 w-3.5" />Run mới</button> : null}
        </div>

        {run ? (
        <div className="mt-5 rounded-xl border border-border bg-background/45 p-3">
            <div className="flex items-center justify-between text-xs"><span className="text-muted-foreground">Run</span><strong className="font-mono">{run.status}</strong></div>
            <code className="mt-2 block break-all text-[9px] text-primary">{run.run_id}</code>
            <p className="mt-2 border-t border-border pt-2 text-[9px] leading-4 text-muted-foreground">Congestion dùng production window chung. Không chạy hai case đồng thời nếu cần đối chiếu chính xác driver count của riêng run.</p>
          </div>
        ) : null}
      </aside>

      <section className="min-w-0 overflow-y-auto">
        <div className="border-b border-border bg-background/95 px-4 py-3 xl:px-6">
          <div className="grid grid-cols-4 gap-2 xl:grid-cols-7">
            {stages.map((stage, index) => {
              const Icon = stage.icon
              return (
                <button key={stage.key} type="button" onClick={() => setSelectedStage(index)} className={`group min-w-0 rounded-xl border px-3 py-3 text-left transition ${index === selectedStage ? "border-primary/45 bg-primary/10" : "border-border bg-card hover:border-primary/25"}`}>
                  <span className="flex items-center justify-between gap-2">
                    <Icon className={`h-4 w-4 ${index === selectedStage ? "text-primary" : "text-muted-foreground"}`} />
                    <span className={`grid h-6 w-6 place-items-center rounded-md border ${STATUS_STYLES[stage.status]}`}>{stageStatusIcon(stage.status)}</span>
                  </span>
                  <span className="mt-3 block font-mono text-[8px] text-muted-foreground">{stage.number}</span>
                  <span className="mt-0.5 block truncate text-xs font-semibold">{stage.title}</span>
                </button>
              )
            })}
          </div>
        </div>

        <div className="grid min-h-[460px] border-b border-border xl:grid-cols-[1.35fr_0.65fr]">
          <div className="relative min-h-[460px] overflow-hidden border-b border-border xl:border-b-0 xl:border-r">
            <MapCanvas
              city={runCity}
              mapMatchResult={null}
              showGraph={activeStage.key === "map_matching" || activeStage.key === "kafka_matched"}
              showTrafficDetails
              showTrafficLegend={activeStage.key === "congestion" || activeStage.key === "tile38"}
              focus={runMapFocus(run)}
              trafficRefreshToken={trafficRefreshToken(run)}
              debugPoints={debugPoints}
            />
            <div className="pointer-events-none absolute left-4 top-4 z-20 max-w-sm rounded-xl border border-border bg-background/90 p-3 shadow-xl backdrop-blur-xl">
              <div className="font-mono text-[9px] uppercase tracking-[0.18em] text-primary">Stage {activeStage.number}</div>
              <h2 className="mt-1 text-sm font-semibold">{activeStage.title}</h2>
              <p className="mt-1 text-[10px] leading-4 text-muted-foreground">{activeStage.description}</p>
            </div>
          </div>

          <aside className="bg-card/40 p-5">
            <div className="font-mono text-[9px] uppercase tracking-[0.18em] text-primary">Ảnh hưởng xử lý</div>
            <h2 className="mt-1 text-lg font-semibold">Điều gì đã thay đổi?</h2>
            {!run ? (
              <div className="mt-8 rounded-xl border border-dashed border-border p-6 text-center">
                <Upload className="mx-auto h-7 w-7 text-primary" />
                <p className="mt-3 text-sm font-medium">Chưa có dữ liệu</p>
                <p className="mt-2 text-xs leading-5 text-muted-foreground">Chọn một case bên trái để bắt đầu câu chuyện dữ liệu.</p>
              </div>
            ) : (
              <div className="mt-5 grid gap-3">
                <div className="rounded-xl border border-border bg-background/50 p-4">
                  <div className="flex items-center justify-between text-xs"><span className="text-muted-foreground">Input stage</span><strong>{activeStage.count ?? 0}</strong></div>
                  <div className="mt-3 h-1.5 overflow-hidden rounded-full bg-muted">
                    <div className={`h-full rounded-full ${activeStage.status === "failed" ? "bg-red-400" : activeStage.status === "complete" ? "bg-primary" : "bg-amber-300"}`} style={{ width: activeStage.status === "complete" ? "100%" : activeStage.status === "processing" ? "55%" : "8%" }} />
                  </div>
                </div>
                <p className="text-xs leading-5 text-muted-foreground">Chọn stage khác trên timeline để xem cùng một run trước và sau quyết định xử lý.</p>
                {activeStage.key === "canonical" ? <p className="rounded-lg border border-red-300/20 bg-red-300/[0.07] p-3 text-xs leading-5 text-red-100">Điểm đỏ bị dừng tại canonical và không thể ảnh hưởng map matching hoặc congestion.</p> : null}
                {activeStage.key === "tile38" && run.status === "complete" ? <p className="rounded-lg border border-primary/20 bg-primary/10 p-3 text-xs leading-5 text-primary">Tile38 đã có phiên bản mới; đây là trạng thái client người dùng sẽ đọc.</p> : null}
              </div>
            )}
          </aside>
        </div>

        <div className="p-4 xl:p-6">
          <div className="mb-4 flex items-end justify-between gap-4">
            <div>
              <div className="font-mono text-[9px] uppercase tracking-[0.18em] text-primary">Stage evidence</div>
              <h2 className="mt-1 text-lg font-semibold">Bằng chứng của {activeStage.title}</h2>
            </div>
            {run ? <span className="font-mono text-[9px] text-muted-foreground">{sourceName} · {driverCount} drivers</span> : null}
          </div>
          {run ? <StageInspector stage={activeStage} run={run} /> : <div className="rounded-xl border border-dashed border-border px-5 py-10 text-center text-sm text-muted-foreground">Kết quả từng dòng, trace và accumulator sẽ xuất hiện tại đây.</div>}
        </div>
      </section>
    </div>
  )
}
