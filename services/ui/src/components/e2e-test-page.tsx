import { useEffect, useState } from "react"
import {
  ArrowLeft,
  Check,
  CircleAlert,
  Clock3,
  FileUp,
  LoaderCircle,
  Play,
  Radio,
  Zap,
} from "lucide-react"

import { MapCanvas } from "@/components/map-canvas"
import {
  createE2ERun,
  getE2ERun,
  type E2ERun,
  type E2EStage,
  type E2EStageStatus,
} from "@/data/e2e-test"
import { flushCongestionNow } from "@/data/traffic-performance"

const STATUS_LABELS: Record<E2EStageStatus, string> = {
  waiting: "Đang chờ",
  processing: "Đang xử lý",
  complete: "Hoàn thành",
  failed: "Thất bại",
}

const STATUS_STYLES: Record<E2EStageStatus, string> = {
  waiting: "border-white/10 bg-white/5 text-muted-foreground",
  processing: "border-amber-300/25 bg-amber-300/10 text-amber-200",
  complete: "border-emerald-300/25 bg-emerald-300/10 text-emerald-200",
  failed: "border-red-300/25 bg-red-300/10 text-red-200",
}

function StatusIcon({ status }: { status: E2EStageStatus }) {
  if (status === "complete") return <Check size={16} />
  if (status === "failed") return <CircleAlert size={16} />
  if (status === "processing") return <LoaderCircle className="animate-spin" size={16} />
  return <Clock3 size={16} />
}

function text(value: unknown): string {
  if (value === null || value === undefined || value === "") return "—"
  if (typeof value === "boolean") return value ? "true" : "false"
  return String(value)
}

function ObjectGrid({ value }: { value: Record<string, unknown> }) {
  const entries = Object.entries(value).filter(([, item]) => !Array.isArray(item) && typeof item !== "object")
  if (entries.length === 0) return null
  return (
    <dl className="mt-4 grid gap-2 sm:grid-cols-2 xl:grid-cols-3">
      {entries.map(([key, item]) => (
        <div key={key} className="rounded-lg border border-white/8 bg-background/45 px-3 py-2">
          <dt className="text-[11px] uppercase tracking-wide text-muted-foreground">{key.replaceAll("_", " ")}</dt>
          <dd className="mt-1 break-all font-mono text-xs text-foreground">{text(item)}</dd>
        </div>
      ))}
    </dl>
  )
}

function SamplesTable({ samples, kind }: { samples: unknown[]; kind: "raw" | "matched" }) {
  if (samples.length === 0) return null
  return (
    <details className="mt-4 rounded-lg border border-white/10 bg-background/35">
      <summary className="cursor-pointer px-3 py-2 text-xs font-medium text-muted-foreground hover:text-foreground">
        Xem {Math.min(samples.length, 12)} message mẫu
      </summary>
      <div className="overflow-x-auto border-t border-white/10">
        <table className="w-full min-w-[720px] text-left font-mono text-xs">
          <thead className="text-muted-foreground">
            <tr>
              <th className="px-3 py-2">driver_id</th>
              {kind === "raw" ? (
                <>
                  <th className="px-3 py-2">recorded_at</th>
                  <th className="px-3 py-2">lat, lng</th>
                  <th className="px-3 py-2">speed</th>
                  <th className="px-3 py-2">horizontal_acc</th>
                </>
              ) : (
                <>
                  <th className="px-3 py-2">point</th>
                  <th className="px-3 py-2">speed_mps</th>
                  <th className="px-3 py-2">match_status</th>
                  <th className="px-3 py-2">matched</th>
                  <th className="px-3 py-2">traversal_key</th>
                </>
              )}
            </tr>
          </thead>
          <tbody>
            {samples.map((sample, index) => {
              const row = sample as Record<string, unknown>
              return (
                <tr key={`${text(row.driver_id)}-${index}`} className="border-t border-white/8">
                  <td className="max-w-64 truncate px-3 py-2" title={text(row.driver_id)}>{text(row.driver_id)}</td>
                  {kind === "raw" ? (
                    <>
                      <td className="px-3 py-2">{text(row.recorded_at)}</td>
                      <td className="px-3 py-2">{text(row.lat)}, {text(row.lng)}</td>
                      <td className="px-3 py-2">{text(row.speed)}</td>
                      <td className="px-3 py-2">{text(row.horizontal_acc)}</td>
                    </>
                  ) : (
                    <>
                      <td className="px-3 py-2">{text(row.point_index)}</td>
                      <td className="px-3 py-2">{text(row.speed_mps)}</td>
                      <td className="px-3 py-2">{text(row.match_status)}</td>
                      <td className="px-3 py-2">{text(row.matched)}</td>
                      <td className="px-3 py-2">{text(row.traversal_key)}</td>
                    </>
                  )}
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </details>
  )
}

function StageDetails({ stage }: { stage: E2EStage }) {
  const details = stage.details
  if (!details) return null
  const samples = Array.isArray(details.samples) ? details.samples : []
  const traversals = details.traversals as Record<string, unknown> | undefined
  return (
    <>
      <ObjectGrid value={details} />
      {stage.key === "kafka_raw" ? <SamplesTable samples={samples} kind="raw" /> : null}
      {stage.key === "kafka_matched" ? <SamplesTable samples={samples} kind="matched" /> : null}
      {traversals ? (
        <details className="mt-4 rounded-lg border border-white/10 bg-background/35">
          <summary className="cursor-pointer px-3 py-2 text-xs font-medium text-muted-foreground hover:text-foreground">
            Xem phân bố traversal
          </summary>
          <pre className="overflow-x-auto border-t border-white/10 p-3 text-xs text-foreground">
            {JSON.stringify(traversals, null, 2)}
          </pre>
        </details>
      ) : null}
    </>
  )
}

function StageCard({ stage, last }: { stage: E2EStage; last: boolean }) {
  return (
    <article className="relative grid grid-cols-[36px_1fr] gap-3">
      {!last ? <div className="absolute bottom-[-24px] left-[17px] top-9 w-px bg-border" /> : null}
      <div className={`z-10 flex h-9 w-9 items-center justify-center rounded-full border ${STATUS_STYLES[stage.status]}`}>
        <StatusIcon status={stage.status} />
      </div>
      <div className="rounded-xl border border-white/10 bg-card p-4 shadow-lg shadow-black/10">
        <div className="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h2 className="font-semibold">{stage.title}</h2>
            <p className="mt-1 max-w-3xl text-sm leading-6 text-muted-foreground">{stage.description}</p>
          </div>
          <div className="flex items-center gap-2">
            {stage.expected !== undefined ? (
              <span className="font-mono text-xs text-muted-foreground">{stage.count ?? 0}/{stage.expected}</span>
            ) : null}
            <span className={`rounded-full border px-2.5 py-1 text-xs font-medium ${STATUS_STYLES[stage.status]}`}>
              {STATUS_LABELS[stage.status]}
            </span>
          </div>
        </div>
        <StageDetails stage={stage} />
      </div>
    </article>
  )
}

function runMapFocus(run: E2ERun): [number, number] | null {
  const rawStage = run.stages.find((stage) => stage.key === "kafka_raw")
  const samples = rawStage?.details?.samples
  if (!Array.isArray(samples) || samples.length === 0) return null
  const first = samples[0] as Record<string, unknown>
  const latitude = Number(first.lat)
  const longitude = Number(first.lng)
  if (!Number.isFinite(latitude) || !Number.isFinite(longitude)) return null
  if (latitude < -90 || latitude > 90 || longitude < -180 || longitude > 180) return null
  return [longitude, latitude]
}

function runTrafficRefreshToken(run: E2ERun) {
  const updatedAt = run.tile38?.updated_at
  return typeof updatedAt === "string" || typeof updatedAt === "number" ? updatedAt : null
}

function TestTrafficMap({ run, city }: { run: E2ERun; city: "hanoi" | "hochiminh" }) {
  return (
    <article className="rounded-xl border border-white/10 bg-card p-4 shadow-lg shadow-black/10">
      <div>
        <h2 className="font-semibold">Traffic overlay của run</h2>
        <p className="mt-1 text-sm leading-6 text-muted-foreground">
          Bản đồ tự focus theo GPS đầu vào và refresh ngay khi Tile38 ghi kết quả mới. Bấm edge màu để xem overall, car và bike.
        </p>
      </div>
      <div className="relative mt-4 h-[440px] overflow-hidden rounded-xl border border-white/10">
        <MapCanvas
          city={city}
          mapMatchResult={null}
          showGraph={false}
          showTrafficDetails
          focus={runMapFocus(run)}
          trafficRefreshToken={runTrafficRefreshToken(run)}
        />
      </div>
    </article>
  )
}

type E2ETestPageProps = {
  showTrafficMap?: boolean
  embedded?: boolean
}

export function E2ETestPage({ showTrafficMap = false, embedded = false }: E2ETestPageProps) {
  const [file, setFile] = useState<File | null>(null)
  const [driverCount, setDriverCount] = useState(5)
  const [city, setCity] = useState<"hanoi" | "hochiminh">("hanoi")
  const [expectedTraversalKey, setExpectedTraversalKey] = useState("")
  const [run, setRun] = useState<E2ERun | null>(null)
  const [runCity, setRunCity] = useState<"hanoi" | "hochiminh">("hanoi")
  const [submitting, setSubmitting] = useState(false)
  const [flushing, setFlushing] = useState(false)
  const [flushMessage, setFlushMessage] = useState("")
  const [error, setError] = useState("")

  useEffect(() => {
    if (!run || run.status !== "running") return
    let cancelled = false
    let timeoutId: number | undefined

    async function poll() {
      try {
        const nextRun = await getE2ERun(run!.run_id)
        if (cancelled) return
        setRun(nextRun)
        setError("")
        if (nextRun.status === "running") {
          timeoutId = window.setTimeout(poll, nextRun.next_poll_ms ?? 2_000)
        }
      } catch (pollError) {
        if (cancelled) return
        setError(pollError instanceof Error ? pollError.message : "Không đọc được trạng thái E2E")
        timeoutId = window.setTimeout(poll, 3_000)
      }
    }

    timeoutId = window.setTimeout(poll, run.next_poll_ms ?? 2_000)
    return () => {
      cancelled = true
      if (timeoutId !== undefined) window.clearTimeout(timeoutId)
    }
  }, [run?.run_id, run?.status])

  async function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError("")
    if (!file) {
      setError("Hãy chọn một file CSV GPS trước khi chạy")
      return
    }
    const trimmedTraversalKey = expectedTraversalKey.trim()
    if (trimmedTraversalKey && !/^\d+$/.test(trimmedTraversalKey)) {
      setError("Expected traversal key phải là số nguyên dương")
      return
    }

    setSubmitting(true)
    setFlushMessage("")
    setRun(null)
    try {
      const csv = await file.text()
      const created = await createE2ERun({
        csv,
        city,
        driverCount,
        expectedTraversalKey: trimmedTraversalKey || undefined,
      })
      if (showTrafficMap) setRunCity(city)
      setRun(created)
    } catch (submitError) {
      setError(submitError instanceof Error ? submitError.message : "Không tạo được E2E run")
    } finally {
      setSubmitting(false)
    }
  }

  async function handleFlush() {
    setFlushing(true)
    setError("")
    setFlushMessage("")
    try {
      await flushCongestionNow()
      setFlushMessage("Đã yêu cầu đóng accumulator và xuất bản congestion. Manager đang tiếp tục theo dõi Tile38.")
    } catch (flushError) {
      setError(flushError instanceof Error ? flushError.message : "Không tính được congestion ngay")
    } finally {
      setFlushing(false)
    }
  }

  const matchedReady = run?.stages.some((stage) => stage.key === "kafka_matched" && stage.status === "complete") === true

  return (
    <main className={`${embedded ? "h-full" : "h-dvh"} overflow-y-auto bg-background`}>
      {!embedded ? <header className="border-b border-white/10 bg-card/70 backdrop-blur-xl">
        <div className="mx-auto flex max-w-7xl items-center justify-between gap-4 px-5 py-4">
          <div className="flex items-center gap-3">
            <a href="/matching" aria-label="Quay lại trang matching" className="rounded-lg border border-white/10 p-2 text-muted-foreground hover:bg-accent hover:text-foreground">
              <ArrowLeft size={18} />
            </a>
            <div>
              <h1 className="font-semibold">{showTrafficMap ? "Congestion traffic test" : "End-to-end traffic pipeline"}</h1>
              <p className="text-xs text-muted-foreground">
                {showTrafficMap ? "Kiểm tra màu congestion từ dữ liệu chạy thật" : "Theo dõi dữ liệu thật từ CSV đến Tile38"}
              </p>
            </div>
          </div>
          {run ? (
            <div className="text-right">
              <div className="flex items-center justify-end gap-2 text-xs text-muted-foreground">
                {run.status === "running" ? <Radio className="text-amber-300" size={14} /> : run.status === "complete" ? <Check className="text-emerald-300" size={14} /> : <CircleAlert className="text-red-300" size={14} />}
                {run.status === "running" ? "Đang theo dõi" : run.status === "complete" ? "Pipeline hoàn thành" : "Pipeline thất bại"}
              </div>
              <code className="mt-1 block text-xs">{run.run_id}</code>
            </div>
          ) : null}
        </div>
      </header> : null}

      <div className="mx-auto grid max-w-7xl gap-8 px-5 py-8 lg:grid-cols-[320px_1fr]">
        <aside>
          <form onSubmit={handleSubmit} className="grid gap-5 rounded-2xl border border-white/10 bg-card p-5 shadow-xl lg:sticky lg:top-8">
            <div>
              <h2 className="font-semibold">Input chạy thử</h2>
              <p className="mt-1 text-xs leading-5 text-muted-foreground">CSV được đưa qua canonical, Kafka, GraphHopper và congestion thật.</p>
            </div>

            <label className="grid gap-2 text-sm font-medium">
              File GPS CSV
              <span className="flex min-h-24 cursor-pointer flex-col items-center justify-center rounded-xl border border-dashed border-white/15 bg-background/40 px-4 text-center hover:border-primary/60">
                <FileUp className="mb-2 text-primary" size={22} />
                <span className="max-w-full truncate text-xs">{file?.name ?? "Chọn file CSV"}</span>
                <input type="file" accept=".csv,text/csv" className="sr-only" onChange={(event) => setFile(event.target.files?.[0] ?? null)} />
              </span>
            </label>

            <label className="grid gap-1.5 text-sm font-medium">
              Thành phố
              <select value={city} onChange={(event) => setCity(event.target.value as "hanoi" | "hochiminh")} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 outline-none focus:border-primary">
                <option value="hanoi">Hà Nội</option>
                <option value="hochiminh">TP. Hồ Chí Minh</option>
              </select>
            </label>

            <label className="grid gap-1.5 text-sm font-medium">
              Số driver
              <input type="number" min={1} max={20} value={driverCount} onChange={(event) => setDriverCount(event.currentTarget.valueAsNumber || 1)} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 outline-none focus:border-primary" />
              <span className="text-xs font-normal text-muted-foreground">Dùng 5 driver để đủ ngưỡng công bố congestion.</span>
            </label>

            <label className="grid gap-1.5 text-sm font-medium">
              Expected traversal key
              <input inputMode="numeric" placeholder="Để trống để tự suy ra" value={expectedTraversalKey} onChange={(event) => setExpectedTraversalKey(event.target.value)} className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 outline-none focus:border-primary" />
            </label>

            {error ? <p role="alert" className="rounded-lg border border-red-300/20 bg-red-300/10 px-3 py-2 text-sm text-red-200">{error}</p> : null}

            <button type="submit" disabled={submitting || run?.status === "running"} className="flex items-center justify-center gap-2 rounded-xl bg-primary px-4 py-3 font-semibold text-primary-foreground hover:brightness-105 disabled:cursor-wait disabled:opacity-50">
              {submitting ? <LoaderCircle className="animate-spin" size={18} /> : <Play size={18} />}
              {submitting ? "Đang gửi CSV..." : run?.status === "running" ? "Pipeline đang chạy" : "Chạy end-to-end"}
            </button>

            {showTrafficMap && run?.status === "running" ? (
              <button
                type="button"
                disabled={!matchedReady || flushing}
                onClick={() => void handleFlush()}
                className="flex items-center justify-center gap-2 rounded-xl border border-amber-300/25 bg-amber-300/10 px-4 py-3 text-sm font-semibold text-amber-200 disabled:cursor-not-allowed disabled:opacity-40"
              >
                {flushing ? <LoaderCircle className="animate-spin" size={17} /> : <Zap size={17} />}
                {flushing ? "Đang tính congestion..." : matchedReady ? "Tính congestion ngay" : "Chờ map matching hoàn thành"}
              </button>
            ) : null}

            {flushMessage ? <p role="status" className="rounded-lg border border-primary/20 bg-primary/10 px-3 py-2 text-xs leading-5 text-primary">{flushMessage}</p> : null}
          </form>
        </aside>

        <section aria-live="polite">
          {run ? (
            <div className="grid gap-6">
              {showTrafficMap ? <TestTrafficMap run={run} city={runCity} /> : null}
              {run.stages.map((stage, index) => <StageCard key={stage.key} stage={stage} last={index === run.stages.length - 1} />)}
            </div>
          ) : (
            <div className="flex min-h-[420px] flex-col items-center justify-center rounded-2xl border border-dashed border-white/10 bg-card/35 px-8 text-center">
              <Radio className="text-primary" size={32} />
              <h2 className="mt-4 font-semibold">Chưa có E2E run</h2>
              <p className="mt-2 max-w-md text-sm leading-6 text-muted-foreground">Chọn fixture GPS ở bên trái. Trang này sẽ tự polling và giải thích từng điểm dữ liệu đi qua đâu, không cần mở Kafka UI.</p>
            </div>
          )}
        </section>
      </div>
    </main>
  )
}

export function TrafficTestPage() {
  return <E2ETestPage showTrafficMap />
}
