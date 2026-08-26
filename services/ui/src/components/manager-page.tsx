import { useEffect, useMemo, useState } from "react"
import {
  Activity,
  Car,
  CheckCircle2,
  CircleDot,
  FileUp,
  Filter,
  Gauge,
  LoaderCircle,
  MapPinned,
  MousePointer2,
  RefreshCw,
  Route,
  Settings2,
  Wrench,
  X,
} from "lucide-react"

import { CitySwitcher } from "@/components/city-switcher"
import { MapCanvas, type DebugMapPoint } from "@/components/map-canvas"
import type { CityId } from "@/data/cities"
import { createE2ERun, getE2ERun, type E2ERun } from "@/data/e2e-test"
import { bridgeScenarioCSV, congestionPrimaryCSV, previewInputFilter, type InputFilterPreview } from "@/data/input-filter"
import { runGraphHopperMapMatch, type MapMatchRequest, type MapMatchResult } from "@/data/map-match"
import { getManagerTrafficSnapshot, type ManagerTrafficSnapshot, type TrafficItem, type TrafficVehicleType } from "@/data/traffic"
import { flushCongestionNow } from "@/data/traffic-performance"

type MapMatchingTab = "sample" | "csv"
type InputFilterTab = "upload" | "sample"
type CongestionTab = "upload" | "sample"
type InputFilterScope = "all" | "single"
type ManagerTool = "map-matching" | "input-filter" | "congestion" | "simulator" | null

const DRIVER_COLORS = [
  "#38bdf8", "#f472b6", "#a78bfa", "#34d399", "#fbbf24",
  "#fb7185", "#22d3ee", "#c084fc", "#a3e635", "#fb923c",
] as const

const DRIVER_SCENARIO_LABELS: Record<string, string> = {
  "bridge-driver-01": "Xe máy · cầu vượt",
  "bridge-driver-02": "Xe máy · đường gom",
  "bridge-driver-03": "Xe máy · tuyến song song",
  "bridge-driver-04": "Xe máy · đổi hướng",
  "bridge-driver-05": "Xe máy · GPS nhiễu nhẹ",
  "bridge-driver-06": "Ô tô · cầu vượt",
  "bridge-driver-07": "Ô tô · đường gom",
  "bridge-driver-08": "Ô tô · tuyến song song",
  "bridge-driver-09": "Ô tô · đổi hướng",
  "bridge-driver-10": "Ca khó · GPS bị lọc",
}

const HARD_MAP_MATCH_DRIVER_ID = "bridge-driver-10"
const BRIDGE_SCENARIO_FOCUS: [number, number] = [105.8202, 21.0028]

function driverColor(driverID: string, driverIDs: readonly string[]) {
  const index = Math.max(0, driverIDs.indexOf(driverID))
  return DRIVER_COLORS[index % DRIVER_COLORS.length]
}

const CSV_COLUMNS = [
  "driver_id", "t_timestamp", "lat", "lng", "bearing", "bearing_acc", "horizontal_acc", "speed", "speed_acc",
  "time_delta", "vertical_acc", "status", "vehicle_type", "time", "timestamp", "altitude", "side", "delta_time", "distance",
] as const

const FILTER_REASON_LABELS: Record<string, string> = {
  matching_candidate: "Đủ điều kiện đi Map Matching",
  lifecycle_control: "ONLINE → kết thúc chuyến, chuyển sang Trip Gate",
  status_not_in_trip: "Trạng thái không phải IN TRIP nên bị lọc",
  trip_gate_cancelled_before_start: "Trip Gate hủy vì tài xế chuyển ONLINE trước khi chuyến được xác nhận",
  unknown_vehicle_type: "Loại xe không hỗ trợ",
  invalid_horizontal_accuracy: "Horizontal accuracy không hợp lệ",
  horizontal_accuracy_above_20m: "Horizontal accuracy vượt 20 m",
  speed_accuracy_above_5mps: "Speed accuracy vượt 5 m/s",
  vertical_accuracy_above_30m: "Vertical accuracy vượt 30 m",
  malformed_csv_row: "Dòng CSV không hợp lệ",
}

function filterDecisionLabel(decision: InputFilterPreview["decisions"][number]) {
  if (decision.reason === "matching_candidate") return "MAP MATCH"
  if (decision.reason === "lifecycle_control") return "TRIP GATE"
  if (decision.decision === "filtered") return "LỌC"
  if (decision.decision === "rejected") return "LỖI CSV"
  return "GIỮ"
}

function matchingRequestFromFilterPreview(preview: InputFilterPreview, driverID: string): MapMatchRequest {
  const events = preview.decisions
    .filter((decision) => decision.reason === "matching_candidate" && decision.event?.driver_id === driverID)
    .flatMap((decision) => decision.event ? [decision.event] : [])
    .sort((left, right) => left.recorded_at.localeCompare(right.recorded_at))

  if (events.length < 5) throw new Error(`${driverID} chỉ còn ${events.length} điểm hợp lệ, chưa đủ 5 điểm để Map Matching`)
  const vehicleType = events[0].vehicle_type
  if (vehicleType !== "bike" && vehicleType !== "car") throw new Error(`${driverID} không có vehicle_type hợp lệ`)

  return {
    driver_id: driverID,
    vehicle_type: vehicleType,
    points: events.map((event) => ({
      lat: event.lat,
      lng: event.lng,
      speed_mps: event.speed ?? 0,
      recorded_at: event.recorded_at,
    })),
  }
}

function congestionMetadataFromPreview(preview: InputFilterPreview) {
  const events = preview.decisions
    .filter((decision) => decision.reason === "matching_candidate" && decision.event)
    .flatMap((decision) => decision.event ? [decision.event] : [])
  if (events.length === 0) throw new Error("CSV không còn GPS hợp lệ để chạy Congestion")

  const pointsByDriver = new Map<string, number>()
  const vehicleTypes = new Set<TrafficVehicleType>()
  for (const event of events) {
    pointsByDriver.set(event.driver_id, (pointsByDriver.get(event.driver_id) ?? 0) + 1)
    if (event.vehicle_type === "bike" || event.vehicle_type === "car") vehicleTypes.add(event.vehicle_type)
  }
  if (pointsByDriver.size > 60) throw new Error("Mỗi lần demo Congestion chỉ nhận tối đa 60 tài xế")
  const shortDriver = [...pointsByDriver].find(([, pointCount]) => pointCount < 5)
  if (shortDriver) throw new Error(`${shortDriver[0]} chỉ có ${shortDriver[1]} GPS hợp lệ; mỗi tài xế cần ít nhất 5 điểm`)
  if (vehicleTypes.size !== 1) throw new Error("Một file Congestion chỉ được chứa một loại phương tiện")

  return {
    driverCount: pointsByDriver.size,
    pointCount: events.length,
    vehicleType: [...vehicleTypes][0],
    focus: [events[0].lng, events[0].lat] as [number, number],
  }
}

function parseCSVLine(line: string) {
  const fields: string[] = []
  let value = ""
  let quoted = false
  for (let index = 0; index < line.length; index++) {
    const character = line[index]
    if (character === '"') {
      if (quoted && line[index + 1] === '"') {
        value += '"'
        index++
      } else {
        quoted = !quoted
      }
    } else if (character === "," && !quoted) {
      fields.push(value.trim())
      value = ""
    } else {
      value += character
    }
  }
  if (quoted) throw new Error("CSV có dấu nháy kép chưa đóng")
  fields.push(value.trim())
  return fields
}

function parseSourceRecordedAt(timeText: string, traceTimestamp: string) {
  const dateMatch = timeText.match(/^(\d{1,2})\/(\d{1,2})\/(\d{4})\s+(\d{1,2}):(\d{2})$/)
  if (!dateMatch) throw new Error(`time "${timeText}" phải có dạng M/D/YYYY H:mm`)
  const traceMatch = traceTimestamp.match(/^(\d{2}):(\d{2}(?:\.\d+)?)$/)
  if (!traceMatch) throw new Error(`t_timestamp "${traceTimestamp}" phải có dạng MM:SS.s`)

  const [, monthText, dayText, yearText, hourText, minuteText] = dateMatch
  const month = Number(monthText)
  const day = Number(dayText)
  const year = Number(yearText)
  const hour = Number(hourText)
  const baseMinute = Number(minuteText)
  const traceMinute = Number(traceMatch[1])
  const traceSeconds = Number(traceMatch[2])
  if (month < 1 || month > 12 || day < 1 || day > 31 || hour > 23 || baseMinute > 59 || traceMinute > 59 || traceSeconds >= 60) {
    throw new Error("time hoặc t_timestamp nằm ngoài miền hợp lệ")
  }

  let minuteOffset = 0
  if (traceMinute !== baseMinute) {
    if (traceMinute !== (baseMinute + 1) % 60) throw new Error("t_timestamp phải cùng phút hoặc hơn time đúng một phút")
    minuteOffset = 1
  }
  const utcMilliseconds = Date.UTC(year, month - 1, day, hour - 7, baseMinute) + minuteOffset * 60_000 + Math.round(traceSeconds * 1_000)
  return new Date(utcMilliseconds).toISOString()
}

function normalizeVehicleType(value: string): TrafficVehicleType | null {
  const normalized = value.trim().toLowerCase()
  if (["bike", "motorbike", "motorcycle", "scooter"].includes(normalized)) return "bike"
  if (["car", "car_sharing", "partner", "truck", "bus"].includes(normalized)) return "car"
  return null
}

function requestFromProductionCSV(csv: string): MapMatchRequest {
  const lines = csv.replace(/^\uFEFF/, "").split(/\r?\n/).map((line) => line.trim()).filter(Boolean)
  if (lines.length === 0) throw new Error("File CSV đang trống")
  const header = parseCSVLine(lines[0])
  if (header.length !== CSV_COLUMNS.length || CSV_COLUMNS.some((column, index) => header[index] !== column)) {
    throw new Error("Header CSV không đúng schema 19 cột của hệ thống")
  }

  const rows = lines.slice(1).map(parseCSVLine)
  if (rows.length < 5 || rows.length > 10) throw new Error("File phải chứa từ 5 đến 10 GPS point")
  const indexes = Object.fromEntries(CSV_COLUMNS.map((column, index) => [column, index])) as Record<(typeof CSV_COLUMNS)[number], number>
  const driverIDs = new Set<string>()
  const vehicleTypes = new Set<TrafficVehicleType>()

  const points = rows.map((row, index) => {
    const rowNumber = index + 2
    if (row.length !== CSV_COLUMNS.length) throw new Error(`Dòng ${rowNumber} không đủ 19 cột`)
    const driverID = row[indexes.driver_id].trim()
    if (!driverID) throw new Error(`Dòng ${rowNumber}: driver_id đang trống`)
    driverIDs.add(driverID)
    if (row[indexes.status].trim().toUpperCase() !== "IN TRIP") throw new Error(`Dòng ${rowNumber}: status phải là IN TRIP`)
    const vehicleType = normalizeVehicleType(row[indexes.vehicle_type])
    if (!vehicleType) throw new Error(`Dòng ${rowNumber}: vehicle_type không hợp lệ`)
    vehicleTypes.add(vehicleType)

    const lat = Number(row[indexes.lat])
    const lng = Number(row[indexes.lng])
    const speedValue = Number(row[indexes.speed])
    if (!Number.isFinite(lat) || lat < -90 || lat > 90 || !Number.isFinite(lng) || lng < -180 || lng > 180) {
      throw new Error(`Dòng ${rowNumber}: lat/lng không hợp lệ`)
    }
    return {
      lat,
      lng,
      speed_mps: Number.isFinite(speedValue) && speedValue >= 0 ? speedValue : 0,
      recorded_at: parseSourceRecordedAt(row[indexes.time], row[indexes.t_timestamp]),
    }
  })

  if (driverIDs.size !== 1) throw new Error("Mỗi file Map Matching chỉ được chứa một driver_id")
  if (vehicleTypes.size !== 1) throw new Error("Các dòng trong file phải cùng một loại xe")
  return { driver_id: [...driverIDs][0], vehicle_type: [...vehicleTypes][0], points }
}

function VehicleSwitcher({ value, onChange }: { value: TrafficVehicleType; onChange: (value: TrafficVehicleType) => void }) {
  return <div className="flex gap-1" role="group" aria-label="Chọn loại phương tiện">{(["bike", "car"] as const).map((type) => <button key={type} type="button" onClick={() => onChange(type)} aria-pressed={value === type} className={`flex items-center gap-1.5 rounded-lg px-3 py-2 text-xs font-semibold ${value === type ? "bg-emerald-300 text-emerald-950" : "bg-slate-800 text-slate-300"}`}>{type === "bike" ? <Settings2 className="h-3.5 w-3.5" /> : <Car className="h-3.5 w-3.5" />}{type === "bike" ? "Xe máy" : "Ô tô"}</button>)}</div>
}

export function ManagerPage({ initialTool = null }: { initialTool?: ManagerTool }) {
  const [city, setCity] = useState<CityId>("hanoi")
  const [vehicleType, setVehicleType] = useState<TrafficVehicleType>("bike")
  const [toolsOpen, setToolsOpen] = useState(false)
  const [activeTool, setActiveTool] = useState<ManagerTool>(initialTool)
  const [tab, setTab] = useState<MapMatchingTab>("sample")
  const [filterTab, setFilterTab] = useState<InputFilterTab>("sample")
  const [congestionTab, setCongestionTab] = useState<CongestionTab>("sample")
  const [filterScope, setFilterScope] = useState<InputFilterScope>("all")
  const [selectedFilterDriverID, setSelectedFilterDriverID] = useState("")
  const [csvRequest, setCSVRequest] = useState<MapMatchRequest | null>(null)
  const [csvFileName, setCSVFileName] = useState("")
  const [result, setResult] = useState<MapMatchResult | null>(null)
  const [filterPreview, setFilterPreview] = useState<InputFilterPreview | null>(null)
  const [filterCSV, setFilterCSV] = useState("")
  const [filterFileName, setFilterFileName] = useState("")
  const [focus, setFocus] = useState<[number, number] | null>(null)
  const [error, setError] = useState("")
  const [loading, setLoading] = useState(false)
  const [trafficRefreshToken, setTrafficRefreshToken] = useState(0)
  const [congestionRun, setCongestionRun] = useState<E2ERun | null>(null)
  const [congestionRunning, setCongestionRunning] = useState(false)
  const [congestionMessage, setCongestionMessage] = useState("")
  const [congestionCSV, setCongestionCSV] = useState("")
  const [congestionFileName, setCongestionFileName] = useState("")
  const [congestionPreview, setCongestionPreview] = useState<InputFilterPreview | null>(null)
  const [congestionRunVehicleType, setCongestionRunVehicleType] = useState<TrafficVehicleType>("bike")
  const [simulatorSnapshot, setSimulatorSnapshot] = useState<ManagerTrafficSnapshot>({ items: [] })
  const [simulatorLoading, setSimulatorLoading] = useState(false)
  const [simulatorReloadToken, setSimulatorReloadToken] = useState(0)
  const [simulatorMessage, setSimulatorMessage] = useState("")

  useEffect(() => {
    if (activeTool !== "simulator") return
    const controller = new AbortController()
    setSimulatorLoading(true)
    setSimulatorMessage("")
    setError("")
    void getManagerTrafficSnapshot(city, vehicleType, controller.signal).then((snapshot) => {
      if (controller.signal.aborted) return
      setSimulatorSnapshot(snapshot)
      setSimulatorMessage(`Đã đọc ${snapshot.items.length.toLocaleString("vi-VN")} đoạn có dữ liệu từ Tile38`)
      if (snapshot.focus) setFocus(snapshot.focus)
    }).catch((snapshotError) => {
      if (!controller.signal.aborted) setError(snapshotError instanceof Error ? snapshotError.message : "Không đọc được dữ liệu Simulator từ Tile38")
    }).finally(() => {
      if (!controller.signal.aborted) setSimulatorLoading(false)
    })
    return () => {
      controller.abort()
    }
  }, [activeTool, city, simulatorReloadToken, vehicleType])

  useEffect(() => {
    const runID = congestionRun?.run_id
    if (!runID || !congestionRunning) return
    const activeRunID = runID
    let cancelled = false
    let timeoutID: number | undefined

    async function poll() {
      try {
        const nextRun = await getE2ERun(activeRunID)
        if (cancelled) return
        setCongestionRun(nextRun)
        if (nextRun.status === "failed") {
          setCongestionRunning(false)
          setError("Pipeline Congestion thất bại trước khi xuất bản Tile38")
          return
        }
        const matchedStage = nextRun.stages.find((stage) => stage.key === "kafka_matched")
        if (matchedStage?.status === "complete") {
          setCongestionMessage(`${matchedStage.count}/${matchedStage.expected} điểm đã qua GraphHopper · đang tính Congestion`)
          let finalRun = nextRun
          for (let attempt = 0; !cancelled && attempt < 20; attempt++) {
            await flushCongestionNow()
            if (cancelled) return
            finalRun = await getE2ERun(activeRunID)
            if (finalRun.status === "complete") break
            await new Promise((resolve) => window.setTimeout(resolve, 150))
          }
          setCongestionRun(finalRun)
          setCongestionRunning(false)
          const prefix = `${congestionRunVehicleType}_`
          const tileStatus = typeof finalRun.tile38?.[`${prefix}traffic_status`] === "string" ? finalRun.tile38[`${prefix}traffic_status`] as string : ""
          const driverCount = typeof finalRun.tile38?.[`${prefix}driver_count`] === "number" ? finalRun.tile38[`${prefix}driver_count`] as number : 0
          const minimumDrivers = typeof finalRun.tile38?.[`${prefix}minimum_driver_count`] === "number" ? finalRun.tile38[`${prefix}minimum_driver_count`] as number : 0
          const dataSufficient = finalRun.tile38?.[`${prefix}data_sufficient`] === 1
          if (!dataSufficient) {
            setCongestionMessage(`Đã xác định đoạn đường nhưng chưa đủ dữ liệu: ${driverCount}/${minimumDrivers || "?"} tài xế`)
            setTrafficRefreshToken((token) => token + 1)
            return
          }
          if (!tileStatus) {
            setError("Congestion đã tính nhưng UI chưa đọc được trạng thái từ Tile38 cho traversal đã chọn")
            setCongestionMessage("")
            return
          }
          setCongestionMessage(`Đã cập nhật Tile38: ${tileStatus} · ${driverCount} tài xế`)
          setTrafficRefreshToken((token) => token + 1)
          return
        }
        if (Date.now() - new Date(nextRun.started_at).getTime() > 90_000) {
          setCongestionRunning(false)
          setError("Map Matching chưa hoàn thành sau 90 giây; chưa flush Congestion để tránh hiển thị dữ liệu thiếu")
          return
        }
        timeoutID = window.setTimeout(() => void poll(), nextRun.next_poll_ms ?? 2_000)
      } catch (pollError) {
        if (cancelled) return
        setCongestionRunning(false)
        setError(pollError instanceof Error ? pollError.message : "Không theo dõi được pipeline Congestion")
      }
    }

    timeoutID = window.setTimeout(() => void poll(), congestionRun.next_poll_ms ?? 1_000)
    return () => {
      cancelled = true
      if (timeoutID !== undefined) window.clearTimeout(timeoutID)
    }
  }, [congestionRun?.run_id, congestionRunVehicleType, congestionRunning])

  async function executeMatching(request: MapMatchRequest) {
    setLoading(true)
    setError("")
    setResult(null)
    setFilterPreview(null)
    setFocus([request.points[0].lng, request.points[0].lat])
    try {
      setResult(await runGraphHopperMapMatch(request))
    } catch (requestError) {
      setError(requestError instanceof Error ? requestError.message : "Không chạy được Map Matching")
    } finally {
      setLoading(false)
    }
  }

  async function handleInputFilterPreview(csv: string, scope: InputFilterScope = "all") {
    setLoading(true)
    setError("")
    setResult(null)
    setFilterPreview(null)
    try {
      const preview = await previewInputFilter(csv)
      setFilterPreview(preview)
      const driverIDs = [...new Set(preview.decisions.flatMap((decision) => decision.event ? [decision.event.driver_id] : []))]
      const firstDriverID = driverIDs.includes(HARD_MAP_MATCH_DRIVER_ID) ? HARD_MAP_MATCH_DRIVER_ID : (driverIDs[0] ?? "")
      setFilterScope(scope)
      setSelectedFilterDriverID(firstDriverID)
      const firstPoint = preview.decisions.find((decision) => decision.event)?.event
      if (firstPoint) setFocus([firstPoint.lng, firstPoint.lat])
    } catch (requestError) {
      setError(requestError instanceof Error ? requestError.message : "Không chạy được bộ lọc GPS")
    } finally {
      setLoading(false)
    }
  }

  async function handleFilterCSVFile(file: File | undefined) {
    setFilterCSV("")
    setFilterFileName(file?.name ?? "")
    setFilterPreview(null)
    setFocus(null)
    setError("")
    if (!file) return
    try {
      setFilterCSV(await file.text())
    } catch (fileError) {
      setError(fileError instanceof Error ? fileError.message : "Không đọc được file CSV")
    }
  }

  async function handleHardScenarioMatching() {
    setLoading(true)
    setError("")
    setResult(null)
    setFilterPreview(null)
    setCity("hanoi")
    setVehicleType("bike")
    try {
      const preview = await previewInputFilter(bridgeScenarioCSV)
      const request = matchingRequestFromFilterPreview(preview, HARD_MAP_MATCH_DRIVER_ID)
      setFocus([request.points[0].lng, request.points[0].lat])
      setResult(await runGraphHopperMapMatch(request))
    } catch (requestError) {
      setError(requestError instanceof Error ? requestError.message : "Không chạy được kịch bản Map Matching")
    } finally {
      setLoading(false)
    }
  }

  async function handleCSVFile(file: File | undefined) {
    setCSVRequest(null)
    setCSVFileName(file?.name ?? "")
    setResult(null)
    setError("")
    if (!file) return
    try {
      setCSVRequest(requestFromProductionCSV(await file.text()))
    } catch (fileError) {
      setError(fileError instanceof Error ? fileError.message : "Không đọc được file CSV")
    }
  }

  async function handleCongestionCSVFile(file: File | undefined) {
    setCongestionCSV("")
    setCongestionFileName(file?.name ?? "")
    setCongestionPreview(null)
    setCongestionRun(null)
    setCongestionMessage("")
    setError("")
    if (!file) return
    try {
      const csv = await file.text()
      const preview = await previewInputFilter(csv)
      const metadata = congestionMetadataFromPreview(preview)
      setCongestionCSV(csv)
      setCongestionPreview(preview)
      setVehicleType(metadata.vehicleType)
      setCongestionRunVehicleType(metadata.vehicleType)
      setFocus(metadata.focus)
    } catch (fileError) {
      setError(fileError instanceof Error ? fileError.message : "Không đọc được file Congestion")
    }
  }

  async function handleCongestionScenario(csv: string) {
    setError("")
    setCongestionMessage("")
    setCongestionRun(null)
    setCongestionRunning(true)
    try {
      const preview = csv === congestionCSV && congestionPreview ? congestionPreview : await previewInputFilter(csv)
      const metadata = congestionMetadataFromPreview(preview)
      const builtInScenario = csv === congestionPrimaryCSV
      if (builtInScenario) setCity("hanoi")
      setVehicleType(metadata.vehicleType)
      setCongestionRunVehicleType(metadata.vehicleType)
      setFocus(metadata.focus)
      const run = await createE2ERun({
        csv,
        city: builtInScenario ? "hanoi" : city,
        driverCount: metadata.driverCount,
        preserveSourceDrivers: true,
      })
      setCongestionRun(run)
      setCongestionMessage(
        `Đã publish ${metadata.pointCount} GPS + ${metadata.driverCount} tín hiệu kết thúc chuyến vào Kafka raw · đang chờ GraphHopper`,
      )
    } catch (requestError) {
      setCongestionRunning(false)
      setError(requestError instanceof Error ? requestError.message : "Không chạy được CSV qua pipeline Congestion")
    }
  }

  const traversalCount = result ? new Set(result.points.flatMap((point) => point.traversal_key == null ? [] : [point.traversal_key])).size : 0
  const matchedPoints = result?.points.filter((point) => point.matched) ?? []
  const averageSnapDistance = matchedPoints.length === 0
    ? 0
    : matchedPoints.reduce((total, point) => total + (point.snap_distance_m ?? 0), 0) / matchedPoints.length
  const filterDriverIDs = [...new Set(filterPreview?.decisions.flatMap((decision) => decision.event ? [decision.event.driver_id] : []) ?? [])]
  const visibleFilterDecisions = filterPreview?.decisions.filter((decision) => (
    filterScope === "all" || !decision.event || decision.event.driver_id === selectedFilterDriverID
  )) ?? []
  const filterDebugPoints: DebugMapPoint[] = visibleFilterDecisions.flatMap((decision) => {
    if (!decision.event) return []
    return [{
      row: decision.row,
      longitude: decision.event.lng,
      latitude: decision.event.lat,
      decision: decision.decision,
      reason: FILTER_REASON_LABELS[decision.reason] ?? decision.reason,
      driverID: decision.event.driver_id,
      color: driverColor(decision.event.driver_id, filterDriverIDs),
      pointRadius: 6,
    }]
  })
  const congestionRawStage = congestionRun?.stages.find((stage) => stage.key === "kafka_raw")
  const congestionMatchedStage = congestionRun?.stages.find((stage) => stage.key === "kafka_matched")
  const congestionPreviewEvents = congestionPreview?.decisions
    .filter((decision) => decision.reason === "matching_candidate" && decision.event)
    .flatMap((decision) => decision.event ? [decision.event] : []) ?? []
  const congestionPreviewDriverCount = new Set(congestionPreviewEvents.map((event) => event.driver_id)).size
  const congestionTile = congestionRun?.tile38
  const congestionVehiclePrefix = `${congestionRunVehicleType}_`
  const congestionTileName = typeof congestionTile?.name === "string" ? congestionTile.name : ""
  const congestionTileStatus = typeof congestionTile?.[`${congestionVehiclePrefix}traffic_status`] === "string" ? congestionTile[`${congestionVehiclePrefix}traffic_status`] as string : ""
  const congestionTileDriverCount = typeof congestionTile?.[`${congestionVehiclePrefix}driver_count`] === "number" ? congestionTile[`${congestionVehiclePrefix}driver_count`] as number : null
  const congestionTileCurrentSpeed = typeof congestionTile?.[`${congestionVehiclePrefix}current_speed`] === "number" ? congestionTile[`${congestionVehiclePrefix}current_speed`] as number : null
  const congestionTileReferenceSpeed = typeof congestionTile?.[`${congestionVehiclePrefix}reference_speed`] === "number" ? congestionTile[`${congestionVehiclePrefix}reference_speed`] as number : null
  const congestionTraversalFromRun = congestionRun?.stages
    .find((stage) => stage.key === "kafka_matched")
    ?.details?.traversals
  const congestionSelectedTraversalKey = typeof congestionTraversalFromRun === "object" && congestionTraversalFromRun !== null && "selected_traversal_key" in congestionTraversalFromRun
    ? Number((congestionTraversalFromRun as { selected_traversal_key?: unknown }).selected_traversal_key)
    : null
  const congestionTraversalCounts = typeof congestionTraversalFromRun === "object" && congestionTraversalFromRun !== null && "counts_by_traversal" in congestionTraversalFromRun
    ? (congestionTraversalFromRun as { counts_by_traversal?: unknown }).counts_by_traversal
    : null
  const congestionMatchedTraversalKeys = Array.isArray(congestionTraversalCounts)
    ? [...new Set(congestionTraversalCounts.flatMap((entry) => {
      if (typeof entry !== "object" || entry === null || !("traversal_key" in entry)) return []
      const key = Number((entry as { traversal_key?: unknown }).traversal_key)
      return Number.isSafeInteger(key) && key >= 0 ? [key] : []
    }))]
    : typeof congestionTraversalCounts === "object" && congestionTraversalCounts !== null
      ? Object.keys(congestionTraversalCounts)
        .map(Number)
        .filter((key) => Number.isSafeInteger(key) && key >= 0)
      : []
  const congestionTrafficKeys = congestionMatchedTraversalKeys.length > 0
    ? congestionMatchedTraversalKeys
    : typeof congestionSelectedTraversalKey === "number" && Number.isSafeInteger(congestionSelectedTraversalKey) && congestionSelectedTraversalKey >= 0
      ? [congestionSelectedTraversalKey]
      : []
  const congestionOverrideTraversalKey = typeof congestionSelectedTraversalKey === "number" && Number.isSafeInteger(congestionSelectedTraversalKey) && congestionSelectedTraversalKey >= 0
    ? congestionSelectedTraversalKey
    : congestionTrafficKeys[0]
  const congestionOverrideItems: TrafficItem[] = congestionTileStatus && congestionOverrideTraversalKey !== undefined
    ? [{
      traversal_key: congestionOverrideTraversalKey,
      vehicle_type: congestionRunVehicleType,
      traffic_status: congestionTileStatus as TrafficItem["traffic_status"],
      raw_traffic_status: typeof congestionTile?.[`${congestionVehiclePrefix}raw_traffic_status`] === "string" ? congestionTile[`${congestionVehiclePrefix}raw_traffic_status`] as TrafficItem["traffic_status"] : undefined,
      current_speed: congestionTileCurrentSpeed ?? undefined,
      reference_speed: congestionTileReferenceSpeed ?? undefined,
      ratio: typeof congestionTile?.[`${congestionVehiclePrefix}ratio`] === "number" ? congestionTile[`${congestionVehiclePrefix}ratio`] as number : undefined,
      score: typeof congestionTile?.[`${congestionVehiclePrefix}score`] === "number" ? congestionTile[`${congestionVehiclePrefix}score`] as number : undefined,
      driver_count: congestionTileDriverCount ?? undefined,
      minimum_driver_count: typeof congestionTile?.[`${congestionVehiclePrefix}minimum_driver_count`] === "number" ? congestionTile[`${congestionVehiclePrefix}minimum_driver_count`] as number : undefined,
      window_seconds: typeof congestionTile?.window_seconds === "number" ? congestionTile.window_seconds : undefined,
      update_interval_seconds: typeof congestionTile?.update_interval_seconds === "number" ? congestionTile.update_interval_seconds : undefined,
      data_sufficient: typeof congestionTile?.[`${congestionVehiclePrefix}data_sufficient`] === "number" ? congestionTile[`${congestionVehiclePrefix}data_sufficient`] === 1 : undefined,
      updated_at: typeof congestionTile?.[`${congestionVehiclePrefix}updated_at`] === "number" ? congestionTile[`${congestionVehiclePrefix}updated_at`] as number : undefined,
      status_updated_at: typeof congestionTile?.[`${congestionVehiclePrefix}status_updated_at`] === "number" ? congestionTile[`${congestionVehiclePrefix}status_updated_at`] as number : undefined,
    }]
    : []
  const simulatorTrafficKeys = useMemo(() => simulatorSnapshot.items.map((item) => item.traversal_key), [simulatorSnapshot.items])
  const simulatorKnownCount = simulatorSnapshot.items.length
  const simulatorSufficientCount = simulatorSnapshot.items.filter((item) => item.data_sufficient === true).length
  const simulatorDriverObservations = simulatorSnapshot.items.reduce((total, item) => total + (item.driver_count ?? 0), 0)

  function handleCityChange(nextCity: CityId) {
    setCity(nextCity)
    setResult(null)
    setFocus(null)
    setError("")
  }

  function openTool(tool: Exclude<ManagerTool, null>) {
    setActiveTool(tool)
    setToolsOpen(false)
    setError("")
    setFilterPreview(null)
    if (tool === "input-filter") {
      setCity("hanoi")
      setResult(null)
      setFocus(null)
    } else if (tool === "congestion") {
      setCity("hanoi")
      setResult(null)
      setFocus(null)
    } else if (tool === "simulator") {
      setResult(null)
      setFocus(null)
    }
  }

  return (
    <main className="relative h-dvh w-full overflow-hidden bg-slate-950 text-white">
      <MapCanvas
        city={city}
        mapMatchResult={activeTool === "map-matching" ? result : null}
        showGraph={false}
        showTrafficDetails={activeTool === "congestion" || activeTool === "simulator"}
        showTrafficLegend={false}
        trafficMode={activeTool === "congestion" || activeTool === "simulator" ? "live" : "off"}
        trafficDemoVariant="default"
        trafficTraversalKeys={activeTool === "congestion" ? congestionTrafficKeys : activeTool === "simulator" ? simulatorTrafficKeys : null}
        trafficOverrideItems={activeTool === "congestion" ? congestionOverrideItems : activeTool === "simulator" ? simulatorSnapshot.items : null}
        trafficOverlayItems={null}
        trafficRefreshMs={86_400_000}
        trafficRefreshToken={activeTool === "congestion" || activeTool === "simulator" ? trafficRefreshToken : null}
        trafficVehicleType={vehicleType}
        prioritizeInteraction
        focus={focus}
        debugPoints={activeTool === "input-filter" ? filterDebugPoints : undefined}
      />
      <div className="pointer-events-none absolute inset-x-0 top-0 z-30 h-24 bg-gradient-to-b from-slate-950/60 to-transparent" />

      <div className="absolute left-1/2 top-3 z-40 w-max max-w-[calc(100%-1.5rem)] -translate-x-1/2 sm:top-4"><div className="flex items-center gap-1 rounded-2xl bg-slate-950 p-1.5 shadow-2xl ring-1 ring-white/10"><CitySwitcher city={city} onChange={handleCityChange} embedded /><span className="mx-1 hidden h-6 w-px bg-slate-700 sm:block" /><div className="hidden sm:block"><VehicleSwitcher value={vehicleType} onChange={(nextVehicle) => { setVehicleType(nextVehicle); setResult(null) }} /></div></div></div>
      <div className="absolute right-3 top-20 z-40 sm:hidden"><div className="rounded-xl bg-slate-950 p-1.5 shadow-xl ring-1 ring-white/10"><VehicleSwitcher value={vehicleType} onChange={setVehicleType} /></div></div>

      {activeTool ? <section className="absolute bottom-[126px] left-3 top-20 z-50 w-[min(400px,calc(100%-24px))] overflow-y-auto rounded-[22px] border border-white/10 bg-slate-950/95 p-4 shadow-2xl backdrop-blur-xl sm:bottom-6 sm:left-4 sm:top-24">
        <header className="flex items-start justify-between gap-3 border-b border-white/10 pb-4">
          <div className="flex items-center gap-3">
            <span className={`grid h-10 w-10 shrink-0 place-items-center rounded-xl ${activeTool === "map-matching" ? "bg-violet-300 text-violet-950" : activeTool === "input-filter" ? "bg-amber-300 text-amber-950" : activeTool === "simulator" ? "bg-sky-300 text-sky-950" : "bg-rose-300 text-rose-950"}`}>{activeTool === "map-matching" ? <MapPinned className="h-5 w-5" /> : activeTool === "input-filter" ? <Filter className="h-5 w-5" /> : activeTool === "simulator" ? <Gauge className="h-5 w-5" /> : <Activity className="h-5 w-5" />}</span>
            <div><h1 className="text-base font-bold">{activeTool === "map-matching" ? "Map Matching" : activeTool === "input-filter" ? "Lọc GPS đầu vào" : activeTool === "simulator" ? "Simulator" : "Congestion"}</h1><p className="mt-0.5 text-[11px] text-slate-400">{activeTool === "map-matching" ? "GPS thô → tuyến đường đã khớp" : activeTool === "input-filter" ? "Case khó · cầu vượt và đường song song" : activeTool === "simulator" ? "Giám sát dữ liệu Simulator trong Tile38" : "Trạng thái từng đoạn đường tại thời điểm hiện tại"}</p></div>
          </div>
          <button type="button" onClick={() => setActiveTool(null)} className="grid h-9 w-9 shrink-0 place-items-center rounded-xl bg-slate-800 text-slate-300 transition hover:bg-slate-700" aria-label="Đóng công cụ"><X className="h-4 w-4" /></button>
        </header>

        {activeTool === "map-matching" ? <>
          <div className="mt-4 grid grid-cols-2 gap-1 rounded-xl bg-slate-900 p-1">{(["sample", "csv"] as const).map((nextTab) => <button key={nextTab} type="button" onClick={() => { setTab(nextTab); setError(""); setResult(null) }} className={`rounded-lg px-3 py-2.5 text-xs font-semibold transition ${tab === nextTab ? "bg-white text-slate-950 shadow" : "text-slate-400 hover:text-white"}`}>{nextTab === "sample" ? "Kịch bản có sẵn" : "Đưa GPS vào"}</button>)}</div>

          {tab === "sample" ? <div className="mt-4">
            <div className="rounded-2xl bg-gradient-to-br from-violet-300/15 to-sky-300/5 p-4 ring-1 ring-violet-300/20">
              <div className="flex items-center gap-2 text-xs font-bold text-violet-200"><Route className="h-4 w-4" />bridge-driver-10 · ca khó</div>
              <p className="mt-2 text-[11px] leading-5 text-slate-400">GPS chạy gần cầu vượt và đường song song. Hai điểm chất lượng kém bị lọc trước khi các điểm còn lại đi qua GraphHopper.</p>
              <div className="mt-3 grid grid-cols-3 gap-1.5 text-center text-[9px]">
                <span className="rounded-lg bg-slate-950/60 px-2 py-2 text-sky-200"><strong className="block text-sm">8</strong>GPS đầu vào</span>
                <span className="rounded-lg bg-slate-950/60 px-2 py-2 text-rose-200"><strong className="block text-sm">2</strong>bị chặn</span>
                <span className="rounded-lg bg-slate-950/60 px-2 py-2 text-emerald-200"><strong className="block text-sm">6</strong>đi Map Matching</span>
              </div>
              <p className="mt-3 text-[10px] leading-4 text-slate-500">Nguồn: demo_10_drivers_bridge.csv</p>
            </div>
            <button type="button" onClick={() => void handleHardScenarioMatching()} disabled={loading} className="mt-4 flex w-full items-center justify-center gap-2 rounded-xl bg-emerald-300 px-4 py-3.5 text-sm font-bold text-emerald-950 shadow-lg shadow-emerald-950/20 transition hover:bg-emerald-200 disabled:opacity-60">{loading ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Route className="h-4 w-4" />}{loading ? "Đang lọc và khớp tuyến..." : "Lọc và chạy Map Matching"}</button>
          </div> : <div className="mt-4">
            <label className="flex cursor-pointer flex-col items-center gap-3 rounded-2xl border border-dashed border-sky-300/35 bg-sky-300/[0.06] px-4 py-7 text-center transition hover:border-sky-300/60 hover:bg-sky-300/10"><span className="grid h-11 w-11 place-items-center rounded-xl bg-sky-300/15"><FileUp className="h-5 w-5 text-sky-300" /></span><span><strong className="block text-sm text-sky-100">Chọn file GPS CSV</strong><small className="mt-1 block text-[10px] text-slate-500">Đúng schema 19 cột · từ 5 đến 10 dòng</small></span><input type="file" accept=".csv,text/csv" className="hidden" onChange={(event) => void handleCSVFile(event.target.files?.[0])} /></label>
            {csvRequest ? <div className="mt-3 flex items-start gap-3 rounded-xl bg-emerald-300/10 p-3 ring-1 ring-emerald-300/20"><CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-300" /><div className="min-w-0 text-[11px] leading-5 text-slate-400"><div className="truncate font-semibold text-slate-100">{csvFileName}</div><div>{csvRequest.points.length} GPS point · {csvRequest.driver_id}</div><div>{csvRequest.vehicle_type === "bike" ? "Xe máy" : "Ô tô"}</div></div></div> : null}
            <button type="button" onClick={() => csvRequest && void executeMatching(csvRequest)} disabled={!csvRequest || loading} className="mt-3 flex w-full items-center justify-center gap-2 rounded-xl bg-emerald-300 px-4 py-3.5 text-sm font-bold text-emerald-950 transition hover:bg-emerald-200 disabled:cursor-not-allowed disabled:opacity-35">{loading ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Route className="h-4 w-4" />}{loading ? "Đang khớp tuyến..." : "Chạy Map Matching"}</button>
          </div>}

          {error ? <p className="mt-4 rounded-xl bg-rose-400/10 p-3 text-[11px] leading-5 text-rose-200 ring-1 ring-rose-300/20" role="alert">{error}</p> : null}
          {result ? <div className="mt-4">
            <div className="flex items-center gap-2 text-xs font-bold text-emerald-300"><CheckCircle2 className="h-4 w-4" />Hoàn tất Map Matching</div>
            <div className="mt-3 grid grid-cols-2 gap-2">
              <div className="rounded-xl bg-slate-900 p-3 ring-1 ring-white/10"><div className="text-lg font-bold text-emerald-300">{result.stats.matched_point_count}/{result.stats.point_count}</div><div className="text-[10px] text-slate-500">GPS đã matched</div></div>
              <div className="rounded-xl bg-slate-900 p-3 ring-1 ring-white/10"><div className="text-lg font-bold text-sky-300">{result.stats.distance_m.toFixed(0)} m</div><div className="text-[10px] text-slate-500">Độ dài tuyến</div></div>
              <div className="rounded-xl bg-slate-900 p-3 ring-1 ring-white/10"><div className="text-lg font-bold text-violet-300">{traversalCount}</div><div className="text-[10px] text-slate-500">Traversal segment</div></div>
              <div className="rounded-xl bg-slate-900 p-3 ring-1 ring-white/10"><div className="text-lg font-bold text-amber-300">{averageSnapDistance.toFixed(1)} m</div><div className="text-[10px] text-slate-500">Lệch trung bình</div></div>
            </div>
          </div> : <div className="mt-4 flex items-start gap-3 rounded-xl bg-slate-900/70 p-3 text-[11px] leading-5 text-slate-500"><CircleDot className="mt-0.5 h-4 w-4 shrink-0 text-violet-300" />Kết quả sẽ vẽ đồng thời GPS thô, tuyến matched và khoảng cách snap ngay trên bản đồ.</div>}
        </> : activeTool === "input-filter" ? <>
          <div className="mt-4 grid grid-cols-2 gap-1 rounded-xl bg-slate-900 p-1">{(["upload", "sample"] as const).map((nextTab) => <button key={nextTab} type="button" onClick={() => { setFilterTab(nextTab); setFilterPreview(null); setFocus(null); setError("") }} className={`rounded-lg px-3 py-2.5 text-xs font-semibold transition ${filterTab === nextTab ? "bg-white text-slate-950 shadow" : "text-slate-400 hover:text-white"}`}>{nextTab === "upload" ? "Đưa GPS vào" : "Dữ liệu mẫu"}</button>)}</div>
          {filterTab === "upload" ? <div className="mt-4">
            <label className="flex cursor-pointer flex-col items-center gap-3 rounded-2xl border border-dashed border-amber-300/35 bg-amber-300/[0.06] px-4 py-7 text-center transition hover:border-amber-300/60 hover:bg-amber-300/10"><span className="grid h-11 w-11 place-items-center rounded-xl bg-amber-300/15"><FileUp className="h-5 w-5 text-amber-300" /></span><span><strong className="block text-sm text-amber-100">Chọn file GPS CSV</strong><small className="mt-1 block text-[10px] text-slate-500">File CSV đúng schema 19 cột</small></span><input type="file" accept=".csv,text/csv" className="hidden" onChange={(event) => void handleFilterCSVFile(event.target.files?.[0])} /></label>
            {filterCSV ? <div className="mt-3 flex items-start gap-3 rounded-xl bg-emerald-300/10 p-3 ring-1 ring-emerald-300/20"><CheckCircle2 className="mt-0.5 h-4 w-4 shrink-0 text-emerald-300" /><div className="min-w-0 text-[11px] leading-5 text-slate-400"><div className="truncate font-semibold text-slate-100">{filterFileName}</div><div>Sẵn sàng kiểm tra</div></div></div> : null}
            <button type="button" onClick={() => void handleInputFilterPreview(filterCSV)} disabled={!filterCSV || loading} className="mt-3 flex w-full items-center justify-center gap-2 rounded-xl bg-amber-300 px-4 py-3.5 text-sm font-bold text-amber-950 transition hover:bg-amber-200 disabled:cursor-not-allowed disabled:opacity-35">{loading ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Filter className="h-4 w-4" />}{loading ? "Đang kiểm tra..." : "Kiểm tra file GPS"}</button>
          </div> : <div className="mt-4">
            <div className="rounded-2xl bg-gradient-to-br from-amber-300/15 to-sky-300/5 p-4 ring-1 ring-amber-300/20">
              <div className="flex items-center gap-2 text-xs font-bold text-amber-200"><Route className="h-4 w-4" />Cầu vượt và đường song song</div>
              <p className="mt-2 text-[11px] leading-5 text-slate-400">Mười tài xế, mỗi tài xế 8 GPS. Kịch bản thể hiện rõ điểm hợp lệ, điểm bị lọc và dữ liệu đi tiếp sang Map Matching.</p>
              <div className="mt-3 rounded-xl bg-slate-950/60 px-3 py-2 text-[10px] leading-4 text-slate-400"><strong className="text-slate-200">Luật production:</strong> horizontal accuracy ≤ 20 m; đồng thời kiểm tra status, loại xe, speed accuracy và vertical accuracy.</div>
            </div>
            <button type="button" onClick={() => void handleInputFilterPreview(bridgeScenarioCSV, "single")} disabled={loading} className="mt-4 flex w-full items-center justify-center gap-2 rounded-xl bg-amber-300 px-4 py-3.5 text-sm font-bold text-amber-950 transition hover:bg-amber-200 disabled:opacity-60">{loading ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Filter className="h-4 w-4" />}{loading ? "Đang lọc..." : "Chạy kịch bản lọc"}</button>
          </div>}
          {error ? <p className="mt-4 rounded-xl bg-rose-400/10 p-3 text-[11px] leading-5 text-rose-200 ring-1 ring-rose-300/20" role="alert">{error}</p> : null}
          {filterPreview ? <div className="mt-4">
            <div className="grid grid-cols-2 gap-2">
              {[["Đầu vào", filterPreview.stats.received, "text-sky-300"], ["Đi Map Matching", filterPreview.stats.matching_candidates, "text-emerald-300"], ["Đi Trip Gate", filterPreview.stats.lifecycle_controls, "text-amber-300"], ["Bị lọc", filterPreview.stats.filtered, "text-rose-300"], ["Lỗi CSV", filterPreview.stats.rejected, "text-slate-300"]].map(([label, value, color]) => <div key={label} className="rounded-xl bg-slate-900 p-2.5 text-center ring-1 ring-white/10"><div className={`text-lg font-bold ${color}`}>{value}</div><div className="text-[9px] text-slate-500">{label}</div></div>)}
            </div>
            <div className="mt-3 grid grid-cols-2 gap-1 rounded-xl bg-slate-900 p-1" role="group" aria-label="Phạm vi tài xế trên bản đồ">
              <button type="button" onClick={() => setFilterScope("all")} aria-pressed={filterScope === "all"} className={`rounded-lg px-3 py-2 text-[10px] font-semibold transition ${filterScope === "all" ? "bg-white text-slate-950" : "text-slate-400 hover:text-white"}`}>Tất cả {filterDriverIDs.length} tài xế</button>
              <button type="button" onClick={() => setFilterScope("single")} aria-pressed={filterScope === "single"} className={`rounded-lg px-3 py-2 text-[10px] font-semibold transition ${filterScope === "single" ? "bg-white text-slate-950" : "text-slate-400 hover:text-white"}`}>Một tài xế</button>
            </div>
            {filterScope === "single" ? <select value={selectedFilterDriverID} onChange={(event) => setSelectedFilterDriverID(event.target.value)} className="mt-2 w-full rounded-xl border border-white/10 bg-slate-900 px-3 py-2.5 text-xs text-slate-200 outline-none focus:border-amber-300" aria-label="Chọn tài xế">{filterDriverIDs.map((driverID) => <option key={driverID} value={driverID}>{driverID}</option>)}</select> : null}
            <div className="mt-3 grid gap-1.5">{filterDriverIDs.map((driverID) => <span key={driverID} className={`flex items-center gap-1.5 text-[9px] ${filterScope === "single" && driverID !== selectedFilterDriverID ? "opacity-30" : "text-slate-400"}`}><i className="h-2.5 w-2.5 shrink-0 rounded-full" style={{ backgroundColor: driverColor(driverID, filterDriverIDs) }} /><strong className="text-slate-300">{driverID}</strong><span className="truncate">· {DRIVER_SCENARIO_LABELS[driverID] ?? "Kịch bản upload"}</span></span>)}</div>
            <div className="mt-3 flex flex-wrap items-center gap-3 text-[9px] text-slate-400"><span className="flex items-center gap-1.5"><i className="h-3 w-3 rounded-full border border-white bg-slate-500" />Đi Map Matching</span><span className="flex items-center gap-1.5"><i className="h-3 w-3 rounded-full border-2 border-rose-400 bg-slate-500 opacity-50" />GPS lỗi bị lọc</span><span className="flex items-center gap-1.5"><i className="h-3 w-3 rounded-full border-2 border-amber-400 bg-slate-500" />ONLINE → Trip Gate</span></div>
            <div className="mt-3 max-h-56 overflow-y-auto rounded-xl bg-slate-900 ring-1 ring-white/10">{visibleFilterDecisions.map((decision) => <div key={decision.row} className="grid grid-cols-[34px_1fr_auto] items-center gap-2 border-b border-white/5 px-3 py-2.5 last:border-b-0"><span className="font-mono text-[10px] text-slate-500">#{decision.row}</span><span className="min-w-0"><span className="block truncate text-[10px] font-semibold text-slate-300">{decision.event?.driver_id ?? "Không đọc được dòng CSV"}{decision.event ? ` · ${decision.event.status} · hAcc ${decision.event.horizontal_acc} m` : ""}</span><span className="mt-0.5 block truncate text-[9px] text-slate-500">{FILTER_REASON_LABELS[decision.reason] ?? decision.reason}</span></span><span className={`rounded-md px-2 py-1 text-[8px] font-bold ${decision.reason === "matching_candidate" ? "bg-emerald-300/15 text-emerald-300" : decision.reason === "lifecycle_control" ? "bg-amber-300/15 text-amber-300" : decision.decision === "filtered" ? "bg-rose-300/15 text-rose-300" : "bg-slate-700 text-slate-300"}`}>{filterDecisionLabel(decision)}</span></div>)}</div>
            <div className="mt-3 rounded-xl border border-emerald-300/20 bg-emerald-300/[0.06] p-3 text-[10px] leading-4 text-emerald-100">Dừng tại đây. {filterPreview.stats.matching_candidates} điểm IN TRIP đủ điều kiện cho Map Matching; {filterPreview.stats.lifecycle_controls} điểm ONLINE được chuyển cho Trip Gate.</div>
          </div> : <div className="mt-4 flex items-start gap-3 rounded-xl bg-slate-900/70 p-3 text-[11px] leading-5 text-slate-500"><CircleDot className="mt-0.5 h-4 w-4 shrink-0 text-amber-300" />Chọn file CSV hoặc dữ liệu mẫu để kiểm tra. Kết quả dừng trước Map Matching.</div>}
        </> : activeTool === "simulator" ? <>
          <div className="mt-4 rounded-2xl bg-gradient-to-br from-sky-300/15 to-violet-300/5 p-4 ring-1 ring-sky-300/20">
            <div className="flex items-center gap-2 text-xs font-bold text-sky-200"><CircleDot className="h-4 w-4" />Tile38 Traffic Inspector</div>
            <p className="mt-2 text-[11px] leading-5 text-slate-400">Màn hình đọc dữ liệu Simulator trong Tile38. Đoạn chưa có dữ liệu mới được giữ ở trạng thái thông thoáng.</p>
            <div className="mt-3 grid grid-cols-3 gap-1.5 text-center text-[9px]">
              <span className="rounded-lg bg-slate-950/60 px-2 py-2 text-white"><strong className="block text-sm">{simulatorSnapshot.items.length.toLocaleString("vi-VN")}</strong>Đoạn có dữ liệu</span>
              <span className="rounded-lg bg-slate-950/60 px-2 py-2 text-emerald-200"><strong className="block text-sm">{simulatorKnownCount.toLocaleString("vi-VN")}</strong>Có trạng thái</span>
              <span className="rounded-lg bg-slate-950/60 px-2 py-2 text-sky-200"><strong className="block text-sm">{simulatorDriverObservations.toLocaleString("vi-VN")}</strong>Phiếu tài xế</span>
            </div>
          </div>
          <div className="mt-4 grid grid-cols-2 gap-2 text-[10px]">
            <div className="rounded-xl bg-slate-900 p-3 ring-1 ring-white/10"><span className="block text-slate-500">Đủ dữ liệu</span><strong className="text-base text-emerald-300">{simulatorSufficientCount.toLocaleString("vi-VN")}</strong></div>
            <div className="rounded-xl bg-slate-900 p-3 ring-1 ring-white/10"><span className="block text-slate-500">Loại phương tiện</span><strong className="text-base text-sky-300">{vehicleType === "bike" ? "Xe máy" : "Ô tô"}</strong></div>
          </div>
          <button type="button" onClick={() => setSimulatorReloadToken((token) => token + 1)} disabled={simulatorLoading} className="mt-4 flex w-full items-center justify-center gap-2 rounded-xl bg-sky-300 px-4 py-3.5 text-sm font-bold text-sky-950 disabled:opacity-50">{simulatorLoading ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <RefreshCw className="h-4 w-4" />}{simulatorLoading ? "Đang đọc Tile38..." : "Tải lại dữ liệu Simulator"}</button>
          {simulatorMessage ? <p className="mt-3 rounded-xl bg-sky-300/10 p-3 text-[10px] leading-4 text-sky-100 ring-1 ring-sky-300/20" role="status">{simulatorMessage}</p> : null}
          {error ? <p className="mt-3 rounded-xl bg-rose-400/10 p-3 text-[11px] leading-5 text-rose-200 ring-1 ring-rose-300/20" role="alert">{error}</p> : null}
          <div className="mt-3 flex items-start gap-3 rounded-xl bg-slate-900/70 p-3 text-[11px] leading-5 text-slate-500"><MousePointer2 className="mt-0.5 h-4 w-4 shrink-0 text-sky-300" /><span>Bản đồ tự tới vùng có dữ liệu. Bấm đoạn có màu để xem số tài xế đóng góp, tốc độ hiện tại, tốc độ tham chiếu và thời gian cập nhật.</span></div>
        </> : <>
          <div className="mt-4 grid grid-cols-2 gap-1 rounded-xl bg-slate-900 p-1">{(["upload", "sample"] as const).map((nextTab) => <button key={nextTab} type="button" onClick={() => { setCongestionTab(nextTab); setCongestionRun(null); setCongestionMessage(""); setError("") }} className={`rounded-lg px-3 py-2.5 text-xs font-semibold transition ${congestionTab === nextTab ? "bg-white text-slate-950 shadow" : "text-slate-400 hover:text-white"}`}>{nextTab === "upload" ? "Đưa CSV vào" : "Kịch bản có sẵn"}</button>)}</div>
          {congestionTab === "upload" ? <>
            <label className="mt-4 flex cursor-pointer flex-col items-center gap-3 rounded-2xl border border-dashed border-rose-300/35 bg-rose-300/[0.06] px-4 py-6 text-center transition hover:border-rose-300/60 hover:bg-rose-300/10"><span className="grid h-11 w-11 place-items-center rounded-xl bg-rose-300/15"><FileUp className="h-5 w-5 text-rose-300" /></span><span><strong className="block text-sm text-rose-100">Chọn file GPS CSV</strong><small className="mt-1 block text-[10px] text-slate-500">Schema production 19 cột · tối đa 60 tài xế</small></span><input type="file" accept=".csv,text/csv" className="hidden" onChange={(event) => void handleCongestionCSVFile(event.target.files?.[0])} /></label>
            {congestionPreview ? <div className="mt-3 rounded-xl bg-slate-900 p-3 ring-1 ring-white/10">
              <div className="truncate text-xs font-semibold text-slate-200">{congestionFileName}</div>
              <div className="mt-2 grid grid-cols-3 gap-2 text-center text-[9px]"><span className="rounded-lg bg-slate-950/60 p-2 text-sky-200"><strong className="block text-sm">{congestionPreview.stats.received}</strong>GPS đầu vào</span><span className="rounded-lg bg-slate-950/60 p-2 text-violet-200"><strong className="block text-sm">{congestionPreviewDriverCount}</strong>tài xế</span><span className="rounded-lg bg-slate-950/60 p-2 text-emerald-200"><strong className="block text-sm">{congestionPreviewEvents.length}</strong>GPS hợp lệ</span></div>
            </div> : null}
            <button type="button" onClick={() => void handleCongestionScenario(congestionCSV)} disabled={!congestionCSV || congestionRunning} className="mt-4 flex w-full items-center justify-center gap-2 rounded-xl bg-rose-300 px-4 py-3.5 text-sm font-bold text-rose-950 transition hover:bg-rose-200 disabled:cursor-not-allowed disabled:opacity-40">{congestionRunning ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Activity className="h-4 w-4" />}{congestionRunning ? "Đang chạy pipeline..." : "Chạy CSV → Congestion"}</button>
          </> : <>
            <div className="mt-4 rounded-2xl bg-gradient-to-br from-rose-300/15 to-amber-300/5 p-4 ring-1 ring-rose-300/20">
              <div className="flex items-center gap-2 text-xs font-bold text-rose-200"><CircleDot className="h-4 w-4" />Hành lang ùn tắc nhiều segment</div>
              <p className="mt-2 text-[11px] leading-5 text-slate-400">60 tài xế chạy trên tuyến thật qua nhiều đoạn đường liên tiếp. CSV đi qua lọc đầu vào, Kafka và GraphHopper trước khi thuật toán cập nhật Tile38.</p>
              <div className="mt-3 grid grid-cols-3 gap-1.5 text-center text-[9px]"><span className="rounded-lg bg-slate-950/60 px-2 py-2 text-sky-200"><strong className="block text-sm">1.620</strong>GPS nguồn</span><span className="rounded-lg bg-slate-950/60 px-2 py-2 text-violet-200"><strong className="block text-sm">60</strong>tài xế</span><span className="rounded-lg bg-slate-950/60 px-2 py-2 text-emerald-200"><strong className="block text-sm">15–16 đoạn</strong>liên tiếp</span></div>
            </div>
            <button type="button" onClick={() => void handleCongestionScenario(congestionPrimaryCSV)} disabled={congestionRunning} className="mt-4 flex w-full items-center justify-center gap-2 rounded-xl bg-rose-300 px-4 py-3.5 text-sm font-bold text-rose-950 transition hover:bg-rose-200 disabled:cursor-wait disabled:opacity-60">{congestionRunning ? <LoaderCircle className="h-4 w-4 animate-spin" /> : <Activity className="h-4 w-4" />}{congestionRunning ? "Đang chạy pipeline..." : "Chạy kịch bản → Congestion"}</button>
          </>}
          {congestionRun ? <div className="mt-3 rounded-xl bg-slate-900 p-3 text-[10px] leading-5 ring-1 ring-white/10">
            <div className="truncate font-mono text-[9px] text-slate-500">{congestionRun.run_id}</div>
            <div className="mt-1 flex justify-between text-slate-300"><span>Kafka raw</span><strong>{congestionRawStage?.count ?? 0}/{congestionRawStage?.expected ?? 0}</strong></div>
            <div className="flex justify-between text-slate-300"><span>GraphHopper → matched</span><strong>{congestionMatchedStage?.count ?? 0}/{congestionMatchedStage?.expected ?? 0}</strong></div>
          </div> : null}
          {congestionMessage ? <p className="mt-3 rounded-xl bg-emerald-300/10 p-3 text-[10px] leading-4 text-emerald-100 ring-1 ring-emerald-300/20" role="status">{congestionMessage}</p> : null}
          {congestionRun ? <div className="mt-3 grid grid-cols-2 gap-2 text-[10px]">
            <div className="rounded-xl bg-slate-900 p-2.5 ring-1 ring-white/10"><span className="block text-slate-500">Traversal đang đọc</span><strong className="text-slate-100">{congestionTrafficKeys[0]}</strong></div>
            <div className="rounded-xl bg-slate-900 p-2.5 ring-1 ring-white/10"><span className="block text-slate-500">Tile38 status</span><strong className="text-slate-100">{congestionTileStatus || "—"}</strong></div>
            <div className="rounded-xl bg-slate-900 p-2.5 ring-1 ring-white/10"><span className="block text-slate-500">Drivers</span><strong className="text-slate-100">{congestionTileDriverCount ?? "—"}</strong></div>
            <div className="rounded-xl bg-slate-900 p-2.5 ring-1 ring-white/10"><span className="block text-slate-500">Speed</span><strong className="text-slate-100">{congestionTileCurrentSpeed == null ? "—" : `${(congestionTileCurrentSpeed * 3.6).toFixed(1)} km/h`}</strong></div>
          </div> : null}
          {congestionTileStatus ? <div className="mt-3 rounded-xl border border-emerald-300/20 bg-slate-900 p-3 text-[10px] leading-5">
            <div className="flex items-center justify-between gap-3"><strong className="truncate text-slate-200">{congestionTileName || "Traversal đã chọn"}</strong><span className="rounded-md bg-emerald-300/15 px-2 py-0.5 font-bold text-emerald-300">{congestionTileStatus}</span></div>
            <div className="mt-1 text-slate-400">{congestionTileDriverCount ?? 0} driver · tốc độ {congestionTileCurrentSpeed?.toFixed(2) ?? "–"} / {congestionTileReferenceSpeed?.toFixed(2) ?? "–"} m/s</div>
          </div> : null}
          {error ? <p className="mt-3 rounded-xl bg-rose-400/10 p-3 text-[11px] leading-5 text-rose-200 ring-1 ring-rose-300/20" role="alert">{error}</p> : null}
          <div className="mt-5 text-[10px] font-semibold uppercase tracking-[0.14em] text-slate-500">Mức độ congestion</div>
          <div className="mt-2 overflow-hidden rounded-2xl bg-slate-900 ring-1 ring-white/10">
            {[
              ["#22c55e", "Thông thoáng", "FREE"],
              ["#facc15", "Đông", "MODERATE"],
              ["#ef4444", "Di chuyển chậm", "SLOW"],
              ["#7f1d1d", "Ùn tắc", "CONGESTED"],
            ].map(([color, label, status], index) => <div key={status} className={`flex items-center gap-3 px-3 py-3 ${index > 0 ? "border-t border-white/5" : ""}`}><i className="h-2.5 w-8 rounded-full" style={{ backgroundColor: color }} /><span className="min-w-0 flex-1 text-xs font-medium text-slate-200">{label}</span><code className="text-[9px] text-slate-600">{status}</code></div>)}
          </div>
          <button type="button" onClick={() => setTrafficRefreshToken((token) => token + 1)} className="mt-4 flex w-full items-center justify-center gap-2 rounded-xl bg-rose-300 px-4 py-3.5 text-sm font-bold text-rose-950 transition hover:bg-rose-200"><RefreshCw className="h-4 w-4" />Tải lại trạng thái hiện tại</button>
          <div className="mt-3 flex items-start gap-3 rounded-xl bg-slate-900/70 p-3 text-[11px] leading-5 text-slate-500"><MousePointer2 className="mt-0.5 h-4 w-4 shrink-0 text-sky-300" /><span>Bấm vào một đoạn đường có màu để xem traversal, tốc độ hiện tại, tốc độ tham chiếu và thời gian cập nhật.</span></div>
        </>}
      </section> : null}

      {activeTool === "map-matching" && result ? <div className="pointer-events-none absolute right-4 top-24 z-40 hidden gap-2 rounded-2xl bg-slate-950/95 p-3 text-[10px] text-slate-300 shadow-xl ring-1 ring-white/10 backdrop-blur sm:grid"><span className="flex items-center gap-2"><i className="w-7 border-t-2 border-dashed border-fuchsia-500" />GPS thô</span><span className="flex items-center gap-2"><i className="h-1 w-7 rounded bg-emerald-500" />Tuyến matched</span><span className="flex items-center gap-2"><i className="w-7 border-t-2 border-dashed border-amber-400" />Khoảng cách snap</span></div> : null}

      <div className="absolute inset-x-0 bottom-4 z-40 flex justify-center px-4 sm:bottom-6"><div className="flex items-end" style={{ gap: "2.5rem" }}>
        <div className="relative flex flex-col items-center gap-2" style={{ minWidth: "88px" }}>{toolsOpen ? <div className="absolute bottom-24 left-1/2 z-60 flex -translate-x-1/2 gap-3 rounded-[20px] border border-white/10 bg-slate-950 p-3 shadow-2xl"><button type="button" onClick={() => openTool("map-matching")} className="flex min-w-[86px] flex-col items-center gap-2 rounded-xl p-2 text-center transition hover:bg-white/5"><span className="grid h-12 w-12 place-items-center rounded-full bg-violet-300 text-violet-950"><Route className="h-5 w-5" /></span><span className="text-[10px] font-semibold text-slate-200">Map Matching</span></button><button type="button" onClick={() => openTool("input-filter")} className="flex min-w-[86px] flex-col items-center gap-2 rounded-xl p-2 text-center transition hover:bg-white/5"><span className="grid h-12 w-12 place-items-center rounded-full bg-amber-300 text-amber-950"><Filter className="h-5 w-5" /></span><span className="text-[10px] font-semibold text-slate-200">Lọc GPS</span></button><button type="button" onClick={() => openTool("congestion")} className="flex min-w-[86px] flex-col items-center gap-2 rounded-xl p-2 text-center transition hover:bg-white/5"><span className="grid h-12 w-12 place-items-center rounded-full bg-rose-300 text-rose-950"><Activity className="h-5 w-5" /></span><span className="text-[10px] font-semibold text-slate-200">Congestion</span></button></div> : null}<button type="button" onClick={() => setToolsOpen((open) => !open)} aria-expanded={toolsOpen} className={`grid place-items-center rounded-full ring-1 transition ${toolsOpen ? "bg-emerald-300 text-emerald-950 ring-emerald-200" : "bg-slate-950 text-emerald-300 ring-white/15 hover:bg-slate-900"}`} style={{ width: "68px", height: "68px" }}><Wrench className="h-6 w-6" /></button><span className="rounded-full bg-slate-950 px-3 py-1 text-[11px] font-semibold shadow-lg ring-1 ring-white/10">Công cụ</span></div>
        <div className="flex flex-col items-center gap-2" style={{ minWidth: "88px" }}><button type="button" onClick={() => openTool("simulator")} aria-label="Mở Simulator" aria-pressed={activeTool === "simulator"} className={`grid place-items-center rounded-full ring-1 transition ${activeTool === "simulator" ? "bg-sky-300 text-sky-950 ring-sky-200" : "bg-slate-950 text-sky-300 ring-white/15 hover:bg-slate-900"}`} style={{ width: "68px", height: "68px" }}><Gauge className="h-6 w-6" /></button><span className="rounded-full bg-slate-950 px-3 py-1 text-[11px] font-semibold">Simulator</span></div>
      </div></div>
    </main>
  )
}
