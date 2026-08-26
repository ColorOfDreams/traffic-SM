import { useState } from "react"
import { LoaderCircle, Route, X } from "lucide-react"

import {
  runGraphHopperMapMatch,
  type MapMatchPointInput,
  type MapMatchResult,
} from "@/data/map-match"

type MapMatchPanelProps = {
  onResult: (result: MapMatchResult) => void
}

const SAMPLE_POINTS = `21.058971,105.745857,10
21.058871,105.745901,10
21.057928,105.746296,10
21.056283,105.747018,10
21.055638,105.747305,10`

function parsePoints(value: string): MapMatchPointInput[] {
  const baseTime = Date.now()
  const rows = value
    .split(/\r?\n/)
    .map((row) => row.trim())
    .filter(Boolean)

  if (rows.length < 2) throw new Error("Cần ít nhất 2 GPS point")

  return rows.map((row, index) => {
	const values = row.split(",").map((valuePart) => Number(valuePart.trim()))
	if (values.length < 2 || values.length > 4 || values.some((valuePart) => !Number.isFinite(valuePart))) {
	  throw new Error(`Dòng ${index + 1} phải có dạng lat,lng[,speed_mps[,elapsed_seconds]]`)
	}
	const [lat, lng, speedMps = 0, elapsedSeconds = index * 5] = values
	if (lat < -90 || lat > 90 || lng < -180 || lng > 180 || speedMps < 0 || elapsedSeconds < 0) {
	  throw new Error(`Dòng ${index + 1} có tọa độ hoặc tốc độ không hợp lệ`)
	}
	if (index > 0) {
	  const previousValues = rows[index - 1].split(",").map((valuePart) => Number(valuePart.trim()))
	  const previousElapsedSeconds = previousValues[3] ?? (index - 1) * 5
	  if (elapsedSeconds <= previousElapsedSeconds) {
		throw new Error(`Dòng ${index + 1} phải có elapsed_seconds tăng dần`)
	  }
	}
	return {
      lat,
      lng,
      speed_mps: speedMps,
	  recorded_at: new Date(baseTime + elapsedSeconds * 1_000).toISOString(),
    }
  })
}

export function MapMatchPanel({ onResult }: MapMatchPanelProps) {
  const [open, setOpen] = useState(false)
  const [driverId, setDriverId] = useState("ui-test-1")
  const [vehicleType, setVehicleType] = useState<"car" | "bike">("bike")
  const [pointText, setPointText] = useState(SAMPLE_POINTS)
  const [result, setResult] = useState<MapMatchResult | null>(null)
  const [error, setError] = useState("")
  const [loading, setLoading] = useState(false)

  async function handleSubmit(event: React.FormEvent<HTMLFormElement>) {
    event.preventDefault()
    setError("")

    try {
      const trimmedDriverId = driverId.trim()
      if (!trimmedDriverId) throw new Error("driver_id không được để trống")
      const points = parsePoints(pointText)
      setLoading(true)
      const nextResult = await runGraphHopperMapMatch({ driver_id: trimmedDriverId, vehicle_type: vehicleType, points })
      setResult(nextResult)
      onResult(nextResult)
    } catch (requestError) {
      setError(requestError instanceof Error ? requestError.message : "Không chạy được map matching")
    } finally {
      setLoading(false)
    }
  }

  if (!open) {
    return (
      <button
        type="button"
        className="absolute left-4 top-4 z-20 flex items-center gap-2 rounded-xl border border-white/10 bg-card/95 px-4 py-3 text-sm font-semibold shadow-2xl backdrop-blur-xl hover:bg-accent"
        onClick={() => setOpen(true)}
      >
        <Route size={18} />
        Map matching
      </button>
    )
  }

  return (
    <aside className="absolute bottom-4 left-4 top-4 z-20 flex w-[min(390px,calc(100vw-2rem))] flex-col overflow-hidden rounded-2xl border border-white/10 bg-card/95 shadow-2xl backdrop-blur-xl">
      <div className="flex items-center justify-between border-b border-white/10 px-5 py-4">
        <div>
          <h1 className="font-semibold">GraphHopper map matching</h1>
          <p className="mt-0.5 text-xs text-muted-foreground">Chỉ gọi API khi bấm Chạy matching</p>
        </div>
        <button
          type="button"
          className="rounded-lg p-2 text-muted-foreground hover:bg-accent hover:text-foreground"
          aria-label="Đóng bảng map matching"
          onClick={() => setOpen(false)}
        >
          <X size={18} />
        </button>
      </div>

      <form className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto p-5" onSubmit={handleSubmit}>
        <label className="grid gap-1.5 text-sm font-medium">
          Driver ID
          <input
            className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 outline-none focus:border-primary"
            value={driverId}
            onChange={(event) => setDriverId(event.target.value)}
          />
        </label>

        <label className="grid gap-1.5 text-sm font-medium">
          Loại phương tiện
          <select
            className="rounded-lg border border-white/10 bg-background/70 px-3 py-2 outline-none focus:border-primary"
            value={vehicleType}
            onChange={(event) => setVehicleType(event.target.value as "car" | "bike")}
          >
            <option value="bike">Xe máy</option>
            <option value="car">Ô tô</option>
          </select>
        </label>

        <label className="grid gap-1.5 text-sm font-medium">
          GPS points
          <textarea
            className="min-h-48 resize-y rounded-lg border border-white/10 bg-background/70 px-3 py-2 font-mono text-xs leading-6 outline-none focus:border-primary"
            value={pointText}
            spellCheck={false}
            onChange={(event) => setPointText(event.target.value)}
          />
          <span className="text-xs font-normal text-muted-foreground">
			Mỗi dòng: lat,lng[,speed_mps[,elapsed_seconds]]. Mặc định tăng 5 giây.
          </span>
        </label>

        {error ? (
          <p role="alert" className="rounded-lg border border-red-400/20 bg-red-400/10 px-3 py-2 text-sm text-red-200">
            {error}
          </p>
        ) : null}

        {result ? (
          <div className="grid grid-cols-2 gap-2 text-sm">
            <div className="rounded-lg bg-background/55 p-3">
              <div className="text-xs text-muted-foreground">GPS matched</div>
              <div className="mt-1 text-lg font-semibold text-primary">
                {result.stats.matched_point_count}/{result.stats.point_count}
              </div>
            </div>
            <div className="rounded-lg bg-background/55 p-3">
              <div className="text-xs text-muted-foreground">Độ dài tuyến</div>
              <div className="mt-1 text-lg font-semibold">{result.stats.distance_m.toFixed(1)} m</div>
            </div>
          </div>
        ) : null}

        <div className="mt-auto grid grid-cols-2 gap-3 border-t border-white/10 pt-4 text-xs text-muted-foreground">
          <span className="flex items-center gap-2"><i className="h-0.5 w-5 border-t-2 border-dashed border-fuchsia-400" />GPS raw</span>
          <span className="flex items-center gap-2"><i className="h-0.5 w-5 bg-emerald-400" />Đường matched</span>
        </div>

        <button
          type="submit"
          disabled={loading}
          className="flex items-center justify-center gap-2 rounded-xl bg-primary px-4 py-3 font-semibold text-primary-foreground hover:brightness-105 disabled:cursor-wait disabled:opacity-60"
        >
          {loading ? <LoaderCircle className="animate-spin" size={18} /> : <Route size={18} />}
          {loading ? "Đang matching..." : "Chạy matching"}
        </button>
      </form>
    </aside>
  )
}
