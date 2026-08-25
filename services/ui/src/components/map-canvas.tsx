import { useEffect, useRef, useState } from "react"
import maplibregl, { type FilterSpecification, type GeoJSONSource } from "maplibre-gl"
import { Protocol } from "pmtiles"

import { CITIES, type CityId } from "@/data/cities"
import type { MapMatchResult } from "@/data/map-match"
import {
  syntheticTrafficItems,
  type TrafficPerformanceSample,
} from "@/data/traffic-performance"
import {
  effectiveTrafficState,
  queryManagerTraffic,
  queryTraffic,
  type TrafficItem,
	type TrafficVehicleType,
} from "@/data/traffic"

type MapCanvasProps = {
  city: CityId
  mapMatchResult: MapMatchResult | null
  showGraph?: boolean
  showTrafficDetails?: boolean
  showTrafficLegend?: boolean
  focus?: [number, number] | null
  trafficRefreshToken?: string | number | null
  trafficMode?: "live" | "synthetic" | "off"
  trafficDemoVariant?: "default" | "congestion"
  trafficRefreshMs?: number
	trafficVehicleType?: TrafficVehicleType
  trafficTraversalKeys?: readonly number[] | null
  trafficOverrideItems?: readonly TrafficItem[] | null
  trafficOverlayItems?: readonly TrafficOverlayItem[] | null
  trafficCacheMs?: number
  prioritizeInteraction?: boolean
  autoPan?: boolean
  onTrafficPerformanceSample?: (sample: TrafficPerformanceSample) => void
  debugPoints?: DebugMapPoint[]
}

type TrafficOverlayItem = {
  item: TrafficItem
  coordinates: readonly [number, number][]
}

export type DebugMapPoint = {
  row: number
  longitude: number
  latitude: number
  decision: "accepted" | "filtered" | "rejected"
  reason: string
  driverID?: string
  color?: string
  pointRadius?: number
}

const EMPTY_DEBUG_POINTS: DebugMapPoint[] = []

const MAP_STYLE = "https://tiles.openfreemap.org/styles/liberty"
const DEFAULT_ZOOM = 13.5
const GRAPH_SOURCE_ID = "city-graph"
const GRAPH_OVERVIEW_LAYER_ID = "city-graph-overview"
const GRAPH_DIRECTION_CASING_LAYER_ID = "city-graph-direction-casing"
const GRAPH_DIRECTION_LAYER_ID = "city-graph-direction"
const TRAFFIC_CASING_LAYER_ID = "city-traffic-casing"
const TRAFFIC_LAYER_ID = "city-traffic"
const TRAFFIC_OVERLAY_SOURCE_ID = "traffic-demo-overlay"
const TRAFFIC_OVERLAY_CASING_LAYER_ID = "traffic-demo-overlay-casing"
const TRAFFIC_OVERLAY_LAYER_ID = "traffic-demo-overlay-line"
const GRAPH_SOURCE_LAYER = "graph_edges"
const GRAPH_ARCHIVE_NAMES: Record<CityId, string> = {
  hanoi: "hanoi-vietnam-20260730-motorcycle-v1.pmtiles",
  hochiminh: "hochiminh-vietnam-20260730-motorcycle-v1.pmtiles",
}
const RAW_MATCH_SOURCE_ID = "map-match-raw"
const MATCHED_ROUTE_SOURCE_ID = "map-match-route"
const RAW_POINT_SOURCE_ID = "map-match-raw-points"
const SNAPPED_POINT_SOURCE_ID = "map-match-snapped-points"
const SNAP_LINK_SOURCE_ID = "map-match-snap-links"
const DEBUG_POINT_SOURCE_ID = "pipeline-debug-points"
const DEBUG_POINT_LAYER_ID = "pipeline-debug-point-circles"

const GRAPH_FORWARD_COLOR = "#2563eb"
const GRAPH_REVERSE_COLOR = "#f97316"
const GRAPH_CENTERLINE_COLOR = "#22c55e"
const SNAP_LINK_COLOR = "#eab308"
const TRAFFIC_REFRESH_MS = 30_000
const TRAFFIC_QUERY_CHUNK_SIZE = 2000
const TRAFFIC_CACHE_MAX_ITEMS = 20_000
const TRAFFIC_REQUEST_TIMEOUT_MS = 8_000
const FEATURE_STATE_BATCH_SIZE = 300
const TRAFFIC_QUERY_CONCURRENCY = 4

const PERFORMANCE_CAMERA_STOPS: Array<[number, number]> = [
  [105.8342, 21.0278],
  [105.8435, 21.0282],
  [105.8525, 21.0322],
  [105.8168, 21.0195],
  [105.875, 21.0295],
  [105.8075, 21.0435],
]

const MAJOR_ROAD_CLASSES = ["motorway", "trunk"]
const PRIMARY_ROAD_CLASSES = [...MAJOR_ROAD_CLASSES, "motorway_link", "trunk_link", "primary"]
const SECONDARY_ROAD_CLASSES = [...PRIMARY_ROAD_CLASSES, "primary_link", "secondary"]
const ALL_ROAD_CLASSES = [...SECONDARY_ROAD_CLASSES, "secondary_link", "tertiary", "tertiary_link"]

function visibleRoadClasses(zoom: number) {
  if (zoom < 10) return MAJOR_ROAD_CLASSES
  if (zoom < 12) return PRIMARY_ROAD_CLASSES
  if (zoom < 14) return SECONDARY_ROAD_CLASSES
  return ALL_ROAD_CLASSES
}

function graphRoadClassFilter(zoom: number): FilterSpecification {
  return ["match", ["get", "road_class"], visibleRoadClasses(zoom), true, false]
}

function visibleTrafficRoadClasses(zoom: number) {
  if (zoom < 11) return MAJOR_ROAD_CLASSES
  if (zoom < 13) return PRIMARY_ROAD_CLASSES
  if (zoom < 15) return SECONDARY_ROAD_CLASSES
  return ALL_ROAD_CLASSES
}

function trafficRoadClassFilter(zoom: number): FilterSpecification {
  return ["match", ["get", "road_class"], visibleTrafficRoadClasses(zoom), true, false]
}

function applyRoadClassFilters(map: maplibregl.Map) {
  const graphFilter = graphRoadClassFilter(map.getZoom())
  for (const layerId of [
    GRAPH_OVERVIEW_LAYER_ID,
    GRAPH_DIRECTION_CASING_LAYER_ID,
    GRAPH_DIRECTION_LAYER_ID,
  ]) {
    if (map.getLayer(layerId)) map.setFilter(layerId, graphFilter)
  }

  const trafficFilter = trafficRoadClassFilter(map.getZoom())
  for (const layerId of [TRAFFIC_CASING_LAYER_ID, TRAFFIC_LAYER_ID]) {
    if (map.getLayer(layerId)) map.setFilter(layerId, trafficFilter)
  }
}

function addTrafficLayers(map: maplibregl.Map, visible: boolean) {
  map.addLayer({
    id: TRAFFIC_CASING_LAYER_ID,
    type: "line",
    source: GRAPH_SOURCE_ID,
    "source-layer": GRAPH_SOURCE_LAYER,
    minzoom: 8,
    paint: {
      "line-color": "#ffffff",
      "line-width": ["interpolate", ["linear"], ["zoom"], 8, 1.4, 12, 2.8, 16, 6, 18, 8],
      "line-offset": ["interpolate", ["linear"], ["zoom"], 8, 0, 13, 0, 16, 3, 18, 5],
      "line-opacity": visible ? 0.82 : 0,
    },
  })
  map.addLayer({
    id: TRAFFIC_LAYER_ID,
    type: "line",
    source: GRAPH_SOURCE_ID,
    "source-layer": GRAPH_SOURCE_LAYER,
    minzoom: 8,
    paint: {
      "line-color": [
        "match",
        ["feature-state", "display_traffic_status"],
        "UNKNOWN", "#22c55e",
        "FREE", "#22c55e",
        "MODERATE", "#facc15",
        "SLOW", "#ef4444",
        "CONGESTED", "#991b1b",
        "#22c55e",
      ],
      "line-width": [
        "interpolate", ["linear"], ["zoom"],
        8, ["match", ["feature-state", "display_traffic_status"], "UNKNOWN", 1, "MODERATE", 1.4, "SLOW", 2.2, "CONGESTED", 2.8, 0.8],
        12, ["match", ["feature-state", "display_traffic_status"], "UNKNOWN", 2, "MODERATE", 3, "SLOW", 4.5, "CONGESTED", 5.5, 1.8],
        16, ["match", ["feature-state", "display_traffic_status"], "UNKNOWN", 4, "MODERATE", 5.5, "SLOW", 7, "CONGESTED", 8.5, 4.5],
        18, ["match", ["feature-state", "display_traffic_status"], "UNKNOWN", 6, "MODERATE", 7.5, "SLOW", 9, "CONGESTED", 11, 6.5],
      ],
      "line-offset": ["interpolate", ["linear"], ["zoom"], 8, 0, 13, 0, 16, 3, 18, 5],
      "line-opacity": visible ? 0.96 : 0,
    },
  })
}

function trafficOverlayCollection(items: readonly TrafficOverlayItem[]): GeoJSON.FeatureCollection {
  return {
    type: "FeatureCollection",
    features: items.map((overlay) => {
      const effective = effectiveTrafficState(overlay.item)
      return {
        type: "Feature",
        properties: {
          traversal_key: overlay.item.traversal_key,
          traffic_status: effective.traffic_status,
        },
        geometry: {
          type: "LineString",
          coordinates: overlay.coordinates.map(([lng, lat]) => [lng, lat]),
        },
      }
    }),
  }
}

function addTrafficOverlayLayer(map: maplibregl.Map, items: readonly TrafficOverlayItem[]) {
  map.addSource(TRAFFIC_OVERLAY_SOURCE_ID, { type: "geojson", data: trafficOverlayCollection(items) })
  map.addLayer({
    id: TRAFFIC_OVERLAY_CASING_LAYER_ID,
    type: "line",
    source: TRAFFIC_OVERLAY_SOURCE_ID,
    paint: {
      "line-color": "#ffffff",
      "line-width": ["interpolate", ["linear"], ["zoom"], 12, 8, 16, 12, 18, 15],
      "line-opacity": 0.95,
    },
  })
  map.addLayer({
    id: TRAFFIC_OVERLAY_LAYER_ID,
    type: "line",
    source: TRAFFIC_OVERLAY_SOURCE_ID,
    paint: {
      "line-color": [
        "match",
        ["get", "traffic_status"],
        "FREE", "#22c55e",
        "MODERATE", "#facc15",
        "SLOW", "#ef4444",
        "CONGESTED", "#991b1b",
        "#22c55e",
      ],
      "line-width": ["interpolate", ["linear"], ["zoom"], 12, 5, 16, 8, 18, 10],
      "line-opacity": 0.98,
    },
  })
}

const EMPTY_FEATURE_COLLECTION: GeoJSON.FeatureCollection = {
  type: "FeatureCollection",
  features: [],
}

function addMapMatchLayers(map: maplibregl.Map) {
  map.addSource(RAW_MATCH_SOURCE_ID, { type: "geojson", data: EMPTY_FEATURE_COLLECTION })
  map.addSource(MATCHED_ROUTE_SOURCE_ID, { type: "geojson", data: EMPTY_FEATURE_COLLECTION })
  map.addSource(RAW_POINT_SOURCE_ID, { type: "geojson", data: EMPTY_FEATURE_COLLECTION })
  map.addSource(SNAPPED_POINT_SOURCE_ID, { type: "geojson", data: EMPTY_FEATURE_COLLECTION })
  map.addSource(SNAP_LINK_SOURCE_ID, { type: "geojson", data: EMPTY_FEATURE_COLLECTION })

  map.addLayer({
    id: "map-match-raw-line",
    type: "line",
    source: RAW_MATCH_SOURCE_ID,
    paint: { "line-color": "#d946ef", "line-width": 4, "line-dasharray": [1.5, 1.5], "line-opacity": 0.9 },
  })
  map.addLayer({
    id: "map-match-route-line",
    type: "line",
    source: MATCHED_ROUTE_SOURCE_ID,
    paint: { "line-color": "#10b981", "line-width": 6, "line-opacity": 0.95 },
  })
  map.addLayer({
    id: "map-match-snap-links",
    type: "line",
    source: SNAP_LINK_SOURCE_ID,
    paint: {
      "line-color": SNAP_LINK_COLOR,
      "line-width": 2,
      "line-dasharray": [1, 1],
      "line-opacity": 0.9,
    },
  })
  map.addLayer({
    id: "map-match-raw-point-circles",
    type: "circle",
    source: RAW_POINT_SOURCE_ID,
    paint: { "circle-radius": 5, "circle-color": "#ffffff", "circle-stroke-color": "#a21caf", "circle-stroke-width": 2 },
  })
  map.addLayer({
    id: "map-match-snapped-point-circles",
    type: "circle",
    source: SNAPPED_POINT_SOURCE_ID,
    paint: { "circle-radius": 4, "circle-color": "#10b981", "circle-stroke-color": "#052e24", "circle-stroke-width": 1.5 },
  })
}

function debugPointCollection(points: readonly DebugMapPoint[]): GeoJSON.FeatureCollection {
  return {
    type: "FeatureCollection",
    features: points.map((point) => ({
      type: "Feature",
      properties: {
        row: point.row,
        decision: point.decision,
        reason: point.reason,
        driver_id: point.driverID ?? "",
        color: point.color ?? null,
        point_radius: point.pointRadius ?? null,
      },
      geometry: { type: "Point", coordinates: [point.longitude, point.latitude] },
    })),
  }
}

function addDebugPointLayer(map: maplibregl.Map, points: readonly DebugMapPoint[]) {
  map.addSource(DEBUG_POINT_SOURCE_ID, { type: "geojson", data: debugPointCollection(points) })
  map.addLayer({
    id: DEBUG_POINT_LAYER_ID,
    type: "circle",
    source: DEBUG_POINT_SOURCE_ID,
    paint: {
      "circle-radius": ["coalesce", ["get", "point_radius"], ["interpolate", ["linear"], ["zoom"], 12, 3.5, 16, 6]],
      "circle-color": [
        "coalesce",
        ["get", "color"],
        [
          "match", ["get", "reason"],
          "matching_candidate", "#22c55e",
          "lifecycle_control", "#f59e0b",
          ["match", ["get", "decision"], "accepted", "#22c55e", "filtered", "#ef4444", "#94a3b8"],
        ],
      ],
      "circle-stroke-color": [
        "match", ["get", "decision"],
        "filtered", "#ef4444",
        "rejected", "#64748b",
        "#ffffff",
      ],
      "circle-stroke-width": ["match", ["get", "decision"], "filtered", 2.5, 1.5],
      "circle-opacity": ["match", ["get", "decision"], "filtered", 0.48, 0.94],
    },
  })
}

function createDebugMarkers(map: maplibregl.Map, points: readonly DebugMapPoint[]) {
  return points.map((point) => {
    const element = document.createElement("button")
    const markerBorder = point.decision === "filtered"
      ? "3px solid #ef4444"
      : point.reason === "lifecycle_control"
        ? "3px solid #f59e0b"
        : "2px solid #ffffff"
    element.type = "button"
    element.setAttribute("aria-label", `${point.driverID ?? "GPS"}, dòng ${point.row}, ${point.reason}`)
    Object.assign(element.style, {
      width: "14px",
      height: "14px",
      padding: "0",
      borderRadius: "9999px",
      border: markerBorder,
      backgroundColor: point.color ?? "#94a3b8",
      boxShadow: "0 1px 5px rgba(15, 23, 42, 0.8)",
      cursor: "pointer",
      opacity: point.decision === "filtered" ? "0.62" : "0.96",
    })
    const popup = document.createElement("div")
    popup.className = "grid gap-1 text-xs"
    popup.textContent = `${point.driverID ? `${point.driverID} · ` : ""}Dòng ${point.row} · ${point.decision} · ${point.reason}`
    return new maplibregl.Marker({ element })
      .setLngLat([point.longitude, point.latitude])
      .setPopup(new maplibregl.Popup({ closeButton: true, maxWidth: "320px" }).setDOMContent(popup))
      .addTo(map)
  })
}

function setGeoJSON(map: maplibregl.Map, sourceId: string, data: GeoJSON.GeoJSON) {
  const source = map.getSource(sourceId) as GeoJSONSource | undefined
  source?.setData(data)
}

function displayMapMatchResult(map: maplibregl.Map, result: MapMatchResult) {
  setGeoJSON(map, RAW_MATCH_SOURCE_ID, { type: "Feature", properties: {}, geometry: result.raw })
  setGeoJSON(
    map,
    MATCHED_ROUTE_SOURCE_ID,
    result.matched
      ? { type: "Feature", properties: {}, geometry: result.matched }
      : EMPTY_FEATURE_COLLECTION,
  )
  setGeoJSON(map, RAW_POINT_SOURCE_ID, {
    type: "FeatureCollection",
    features: result.points.map((point) => ({
      type: "Feature",
      properties: { point_index: point.point_index },
      geometry: { type: "Point", coordinates: point.raw },
    })),
  })
  setGeoJSON(map, SNAPPED_POINT_SOURCE_ID, {
    type: "FeatureCollection",
    features: result.points.flatMap((point) => point.snapped ? [{
      type: "Feature" as const,
      properties: { point_index: point.point_index, traversal_key: point.traversal_key },
      geometry: { type: "Point" as const, coordinates: point.snapped },
    }] : []),
  })
  setGeoJSON(map, SNAP_LINK_SOURCE_ID, {
    type: "FeatureCollection",
    features: result.points.flatMap((point) => point.snapped ? [{
      type: "Feature" as const,
      properties: { point_index: point.point_index, snap_distance_m: point.snap_distance_m },
      geometry: {
        type: "LineString" as const,
        coordinates: [point.raw, point.snapped],
      },
    }] : []),
  })

  const bounds = new maplibregl.LngLatBounds()
  for (const coordinate of result.raw.coordinates) bounds.extend(coordinate)
  if (!bounds.isEmpty()) map.fitBounds(bounds, { padding: 90, maxZoom: 17, duration: 700 })
}

function applyVietnameseWaterLabels(map: maplibregl.Map) {
  const vietnameseWaterName = [
    "coalesce",
    ["get", "name:vi"],
    ["get", "name_vi"],
    "",
  ]

  for (const layer of map.getStyle().layers) {
    if (layer.type !== "symbol" || !/(water.*name|ocean|marine|sea)/i.test(layer.id)) continue
    map.setLayoutProperty(layer.id, "text-field", vietnameseWaterName)
  }
}

function visibleTraversalKeys(map: maplibregl.Map) {
  const keys = new Set<number>()
  const roadClasses = new Set(visibleTrafficRoadClasses(map.getZoom()))
  for (const feature of map.querySourceFeatures(GRAPH_SOURCE_ID, { sourceLayer: GRAPH_SOURCE_LAYER })) {
    if (!roadClasses.has(String(feature.properties?.road_class))) continue
    const key = Number(feature.id)
    if (Number.isSafeInteger(key) && key >= 0) keys.add(key)
  }
  return [...keys]
}

function trafficKeyChunks(keys: number[]) {
  const chunks: number[][] = []
  for (let index = 0; index < keys.length; index += TRAFFIC_QUERY_CHUNK_SIZE) {
    chunks.push(keys.slice(index, index + TRAFFIC_QUERY_CHUNK_SIZE))
  }
  return chunks
}

async function queryTrafficChunks(
  city: CityId,
  vehicleType: TrafficVehicleType,
  keys: number[],
  signal: AbortSignal,
  includeManagerFields: boolean,
) {
  const chunks = trafficKeyChunks(keys)
  const items: TrafficItem[] = []
  for (let start = 0; start < chunks.length; start += TRAFFIC_QUERY_CONCURRENCY) {
    if (signal.aborted) return items
    const responses = await Promise.all(
      chunks.slice(start, start + TRAFFIC_QUERY_CONCURRENCY).map((chunk) => (includeManagerFields ? queryManagerTraffic : queryTraffic)(
        city,
        vehicleType,
        chunk,
        signal,
      )),
    )
    for (const response of responses) items.push(...response)
  }
  return items
}

function trafficRoadName(properties: maplibregl.MapGeoJSONFeature["properties"] | null | undefined) {
  const candidates = [
    properties?.["name:vi"],
    properties?.name_vi,
    properties?.name,
    properties?.road_name,
    properties?.street_name,
    properties?.ref,
  ]
  const roadName = candidates.find((candidate) => typeof candidate === "string" && candidate.trim() !== "")
  return typeof roadName === "string" ? roadName : "Chưa có tên"
}

function trafficPopupContent(item: TrafficItem, roadName: string) {
  const effective = effectiveTrafficState(item)
  const container = document.createElement("div")
  container.className = "grid gap-1 text-xs"
  const rows: Array<[string, string]> = [
    ["Tên đường", roadName],
    ["Traversal", String(item.traversal_key)],
    ["Loại xe", item.vehicle_type === "car" ? "Ô tô" : "Xe máy"],
    ["Trạng thái", effective.traffic_status],
    ["Tốc độ hiện tại", item.current_speed == null ? "—" : `${(item.current_speed * 3.6).toFixed(1)} km/h`],
    ["Số tài xế", item.driver_count == null ? "—" : String(item.driver_count)],
  ]
  for (const [label, value] of rows) {
    const row = document.createElement("div")
    const labelElement = document.createElement("strong")
    labelElement.textContent = `${label}: `
    row.append(labelElement, value)
    container.append(row)
  }
  return container
}

function changedTrafficItems(
  previous: ReadonlyMap<number, TrafficItem>,
  next: Iterable<TrafficItem>,
) {
  const changed: TrafficItem[] = []
  for (const item of next) {
    const oldItem = previous.get(item.traversal_key)
    if (!oldItem) {
      changed.push(item)
      continue
    }
    const oldState = effectiveTrafficState(oldItem)
    const nextState = effectiveTrafficState(item)
    if (oldState.traffic_status !== nextState.traffic_status || oldState.ratio !== nextState.ratio) {
      changed.push(item)
    }
  }
  return changed
}

async function applyTrafficFeatureStates(
  map: maplibregl.Map,
  items: readonly TrafficItem[],
  signal: AbortSignal,
) {
  for (let start = 0; start < items.length; start += FEATURE_STATE_BATCH_SIZE) {
    if (signal.aborted) return
    const end = Math.min(start + FEATURE_STATE_BATCH_SIZE, items.length)
    for (let index = start; index < end; index++) {
      const item = items[index]
      const effective = effectiveTrafficState(item)
      map.setFeatureState(
        { source: GRAPH_SOURCE_ID, sourceLayer: GRAPH_SOURCE_LAYER, id: item.traversal_key },
        {
          display_traffic_status: effective.traffic_status,
          display_ratio: effective.ratio,
        },
      )
    }
    if (end < items.length) {
      await new Promise<void>((resolve) => window.setTimeout(resolve, 0))
    }
  }
}

export function MapCanvas({
  city,
  mapMatchResult,
  showGraph = true,
  showTrafficDetails = false,
  showTrafficLegend = true,
  focus = null,
  trafficRefreshToken = null,
  trafficMode = "live",
  trafficDemoVariant = "default",
  trafficRefreshMs = TRAFFIC_REFRESH_MS,
  trafficVehicleType = "bike",
  trafficTraversalKeys = null,
  trafficOverrideItems = null,
  trafficOverlayItems = null,
  trafficCacheMs = 0,
  prioritizeInteraction = false,
  autoPan = false,
  onTrafficPerformanceSample,
  debugPoints = EMPTY_DEBUG_POINTS,
}: MapCanvasProps) {
  const focusLongitude = focus?.[0] ?? null
  const focusLatitude = focus?.[1] ?? null
  const containerRef = useRef<HTMLDivElement>(null)
  const mapRef = useRef<maplibregl.Map | null>(null)
  const cityRef = useRef(city)
  const focusRef = useRef(focus)
  const debugPointsRef = useRef(debugPoints)
  const debugMarkersRef = useRef<maplibregl.Marker[]>([])
  const loadedRef = useRef(false)
  const trafficItemsRef = useRef(new Map<number, TrafficItem>())
  const refreshTrafficRef = useRef<() => void>(() => {})
  const cancelTrafficRef = useRef<() => void>(() => {})
  const performanceSampleRef = useRef(onTrafficPerformanceSample)
	const trafficVehicleTypeRef = useRef(trafficVehicleType)
  const trafficDemoVariantRef = useRef(trafficDemoVariant)
  const trafficTraversalKeysRef = useRef(trafficTraversalKeys)
  const trafficOverrideItemsRef = useRef(trafficOverrideItems)
  const trafficOverlayItemsRef = useRef(trafficOverlayItems)
  cityRef.current = city
  performanceSampleRef.current = onTrafficPerformanceSample
	debugPointsRef.current = debugPoints
	trafficVehicleTypeRef.current = trafficVehicleType
  trafficDemoVariantRef.current = trafficDemoVariant
  trafficTraversalKeysRef.current = trafficTraversalKeys
  trafficOverrideItemsRef.current = trafficOverrideItems
  trafficOverlayItemsRef.current = trafficOverlayItems
  const [mapFailed, setMapFailed] = useState(false)
  const [trafficError, setTrafficError] = useState("")
  const [trafficCounts, setTrafficCounts] = useState({ UNKNOWN: 0, FREE: 0, MODERATE: 0, SLOW: 0, CONGESTED: 0 })

  useEffect(() => {
    if (!containerRef.current || mapRef.current) return

    const protocol = new Protocol()
    maplibregl.addProtocol("pmtiles", protocol.tile)

    const graphArchiveUrl = new URL(
      `${import.meta.env.BASE_URL}${GRAPH_ARCHIVE_NAMES[city]}`,
      window.location.origin,
    ).href
    const map = new maplibregl.Map({
      container: containerRef.current,
      style: MAP_STYLE,
      center: focusRef.current ?? CITIES[city].center,
      zoom: focusRef.current ? 16 : DEFAULT_ZOOM,
      attributionControl: false,
      renderWorldCopies: false,
      ...(prioritizeInteraction ? {
        pixelRatio: Math.min(window.devicePixelRatio || 1, 2),
        maxPitch: 0,
        dragRotate: false,
        touchPitch: false,
        pitchWithRotate: false,
      } : {}),
    })
    mapRef.current = map
    map.addControl(new maplibregl.NavigationControl({ showCompass: false }), "bottom-right")
    map.addControl(new maplibregl.AttributionControl({ compact: true }), "bottom-right")

    let disposed = false
    let trafficAbortController: AbortController | null = null
    let trafficRefreshTimer: number | null = null
    let trafficRefreshInterval: number | null = null
    let performanceCameraInterval: number | null = null
    const syntheticTick = Math.floor(Date.now() / 30_000)
    const trafficCache = new Map<string, { item: TrafficItem; expiresAt: number }>()

    function setTrafficOpacity(visible: boolean) {
      if (!map.getLayer(TRAFFIC_LAYER_ID)) return
      map.setPaintProperty(TRAFFIC_CASING_LAYER_ID, "line-opacity", 0)
      map.setPaintProperty(TRAFFIC_LAYER_ID, "line-opacity", visible ? 0.96 : 0)
    }

    async function refreshTraffic() {
      if (disposed || !loadedRef.current) {
        setTrafficOpacity(false)
        return
      }
      if (trafficMode === "off") {
        setTrafficOpacity(false)
        setTrafficError("")
        return
      }
      const totalStarted = performance.now()
      const restrictedTraversalKeys = trafficTraversalKeysRef.current
      const traversalKeys = restrictedTraversalKeys
        ? [...new Set(restrictedTraversalKeys.filter((key) => Number.isSafeInteger(key) && key >= 0))]
        : visibleTraversalKeys(map)
      if (traversalKeys.length === 0) {
        setTrafficOpacity(false)
        return
      }

      trafficAbortController?.abort()
      const controller = new AbortController()
      trafficAbortController = controller
      cancelTrafficRef.current = () => controller.abort()
      let timedOut = false
      const requestTimeout = window.setTimeout(() => {
        timedOut = true
        controller.abort()
      }, TRAFFIC_REQUEST_TIMEOUT_MS)
      try {
        const dataStarted = performance.now()
        let items: TrafficItem[]
        if (trafficMode === "synthetic") {
          if (trafficDemoVariantRef.current === "congestion") {
            items = traversalKeys.map((traversalKey) => ({
              traversal_key: traversalKey,
              vehicle_type: trafficVehicleTypeRef.current,
              traffic_status: "CONGESTED" as const,
              current_speed: 1.4,
              reference_speed: 13.8889,
              ratio: 0.1,
              score: 0.9,
              driver_count: 20,
              data_sufficient: true,
              minimum_driver_count: 15,
              window_seconds: 300,
              update_interval_seconds: 30,
              updated_at: Date.now(),
            }))
          } else {
            items = syntheticTrafficItems(traversalKeys, syntheticTick, Date.now()).map((item) => ({
              ...item,
              vehicle_type: trafficVehicleTypeRef.current,
            }))
          }
        } else {
          const overrideItems = trafficOverrideItemsRef.current ?? []
          const overrideByKey = new Map(overrideItems.map((item) => [item.traversal_key, item]))
          const now = Date.now()
          const vehicleType = trafficVehicleTypeRef.current
          const cachedItems: TrafficItem[] = []
          const missingKeys: number[] = []

          for (const traversalKey of traversalKeys) {
            if (overrideByKey.has(traversalKey)) continue
            const cacheKey = `${showTrafficDetails ? "manager" : "public"}:${vehicleType}:${traversalKey}`
            const cached = trafficCache.get(cacheKey)
            if (trafficCacheMs > 0 && cached && cached.expiresAt > now) {
              trafficCache.delete(cacheKey)
              trafficCache.set(cacheKey, cached)
              cachedItems.push(cached.item)
            } else {
              if (cached) trafficCache.delete(cacheKey)
              missingKeys.push(traversalKey)
            }
          }

          const missingRequest = missingKeys.length > 0
            ? queryTrafficChunks(cityRef.current, vehicleType, missingKeys, controller.signal, showTrafficDetails)
            : Promise.resolve<TrafficItem[]>([])

          if (cachedItems.length > 0) {
            const immediateItems = new Map(trafficItemsRef.current)
            for (const item of cachedItems) immediateItems.set(item.traversal_key, item)
            const changedCachedItems = changedTrafficItems(trafficItemsRef.current, cachedItems)
            await applyTrafficFeatureStates(map, changedCachedItems, controller.signal)
            if (controller.signal.aborted || disposed) return
            trafficItemsRef.current = immediateItems
            setTrafficOpacity(true)
          }

          const fetchedItems = await missingRequest
          if (trafficCacheMs > 0) {
            const expiresAt = now + trafficCacheMs
            for (const item of fetchedItems) {
              const cacheKey = `${showTrafficDetails ? "manager" : "public"}:${vehicleType}:${item.traversal_key}`
              trafficCache.delete(cacheKey)
              trafficCache.set(cacheKey, { item, expiresAt })
            }
            while (trafficCache.size > TRAFFIC_CACHE_MAX_ITEMS) {
              const oldestKey = trafficCache.keys().next().value
              if (oldestKey == null) break
              trafficCache.delete(oldestKey)
            }
          }
          items = [...overrideByKey.values()].concat(cachedItems, fetchedItems)
        }
        const dataMS = performance.now() - dataStarted
        if (disposed || controller.signal.aborted) return

        const nextItems = new Map<number, TrafficItem>()
        const nextCounts = { UNKNOWN: 0, FREE: 0, MODERATE: 0, SLOW: 0, CONGESTED: 0 }
        for (const item of items) {
          nextItems.set(item.traversal_key, item)
          nextCounts[effectiveTrafficState(item).traffic_status]++
        }
        const clearedItems: TrafficItem[] = [...trafficItemsRef.current.values()]
          .filter((item) => !nextItems.has(item.traversal_key))
          .map((item) => ({
            traversal_key: item.traversal_key,
            vehicle_type: item.vehicle_type,
            traffic_status: "UNKNOWN" as const,
          }))
        if (showTrafficLegend) setTrafficCounts(nextCounts)
        const featureStateStarted = performance.now()
        const changedItems = changedTrafficItems(trafficItemsRef.current, nextItems.values())
        await applyTrafficFeatureStates(map, clearedItems.concat(changedItems), controller.signal)
        if (disposed || controller.signal.aborted) return
        const featureStateMS = performance.now() - featureStateStarted
        trafficItemsRef.current = nextItems
        setTrafficOpacity(true)
        setTrafficError("")
        performanceSampleRef.current?.({
          recorded_at: Date.now(),
          visible_edges: nextItems.size,
          payload_bytes: JSON.stringify(items).length,
          data_ms: dataMS,
          feature_state_ms: featureStateMS,
          total_ms: performance.now() - totalStarted,
        })
      } catch (error) {
        if (disposed || (controller.signal.aborted && !timedOut)) return
        setTrafficError(timedOut
          ? "Máy chủ phản hồi chậm, bản đồ đang giữ dữ liệu giao thông gần nhất"
          : error instanceof Error ? error.message : "Không tải được dữ liệu giao thông")
        if (trafficItemsRef.current.size === 0) setTrafficOpacity(false)
      } finally {
        window.clearTimeout(requestTimeout)
      }
    }

    function scheduleTrafficRefresh() {
      if (trafficRefreshTimer != null) window.clearTimeout(trafficRefreshTimer)
      trafficRefreshTimer = window.setTimeout(() => void refreshTraffic(), 250)
    }
    refreshTrafficRef.current = scheduleTrafficRefresh

    map.on("load", () => {
      applyVietnameseWaterLabels(map)
      map.addSource(GRAPH_SOURCE_ID, {
        type: "vector",
        url: `pmtiles://${graphArchiveUrl}`,
        attribution: "© OpenStreetMap contributors",
      })
      if (showGraph) {
        map.addLayer({
          id: GRAPH_OVERVIEW_LAYER_ID,
          type: "line",
          source: GRAPH_SOURCE_ID,
          "source-layer": GRAPH_SOURCE_LAYER,
          minzoom: 8,
          paint: {
            "line-color": GRAPH_CENTERLINE_COLOR,
            "line-width": ["interpolate", ["linear"], ["zoom"], 8, 0.4, 12, 1, 16, 2, 18, 3],
            "line-opacity": ["interpolate", ["linear"], ["zoom"], 8, 0.45, 12, 0.65, 16, 0.9],
          },
        })
        map.addLayer({
          id: GRAPH_DIRECTION_CASING_LAYER_ID,
          type: "line",
          source: GRAPH_SOURCE_ID,
          "source-layer": GRAPH_SOURCE_LAYER,
          minzoom: 13.5,
          paint: {
            "line-color": "#f8fafc",
            "line-width": ["interpolate", ["linear"], ["zoom"], 13.5, 2, 16, 4, 18, 5.5],
            "line-offset": ["interpolate", ["linear"], ["zoom"], 13.5, 0.7, 16, 3, 18, 5],
            "line-opacity": 0.92,
          },
        })
        map.addLayer({
          id: GRAPH_DIRECTION_LAYER_ID,
          type: "line",
          source: GRAPH_SOURCE_ID,
          "source-layer": GRAPH_SOURCE_LAYER,
          minzoom: 13.5,
          paint: {
            "line-color": [
              "case",
              ["==", ["get", "forward"], true],
              GRAPH_FORWARD_COLOR,
              GRAPH_REVERSE_COLOR,
            ],
            "line-width": ["interpolate", ["linear"], ["zoom"], 13.5, 0.8, 16, 2, 18, 3.5],
            "line-offset": ["interpolate", ["linear"], ["zoom"], 13.5, 0.7, 16, 3, 18, 5],
            "line-opacity": 0.95,
          },
        })
      }
      addTrafficLayers(map, false)
      addTrafficOverlayLayer(map, trafficOverlayItemsRef.current ?? [])
      applyRoadClassFilters(map)
      addMapMatchLayers(map)
      addDebugPointLayer(map, debugPointsRef.current)
      debugMarkersRef.current = createDebugMarkers(map, debugPointsRef.current)
      loadedRef.current = true
      if (focusRef.current) {
        map.jumpTo({ center: focusRef.current, zoom: 16 })
      }
      setMapFailed(false)

      map.on("zoomend", () => {
        applyRoadClassFilters(map)
        scheduleTrafficRefresh()
      })
      map.on("movestart", () => trafficAbortController?.abort())
      map.on("moveend", scheduleTrafficRefresh)
      map.once("idle", scheduleTrafficRefresh)
      trafficRefreshInterval = window.setInterval(scheduleTrafficRefresh, trafficRefreshMs)

      if (autoPan) {
        let cameraStop = 0
        performanceCameraInterval = window.setInterval(() => {
          cameraStop = (cameraStop + 1) % PERFORMANCE_CAMERA_STOPS.length
          map.easeTo({ center: PERFORMANCE_CAMERA_STOPS[cameraStop], duration: 1_200 })
        }, 5_000)
      }

      if (showTrafficDetails) {
        map.on("mouseenter", TRAFFIC_LAYER_ID, () => { map.getCanvas().style.cursor = "pointer" })
        map.on("mouseleave", TRAFFIC_LAYER_ID, () => { map.getCanvas().style.cursor = "" })
        map.on("click", TRAFFIC_LAYER_ID, (event) => {
          const feature = event.features?.[0]
          const traversalKey = Number(feature?.id)
          const item = trafficItemsRef.current.get(traversalKey)
          if (!item) return
          new maplibregl.Popup({ closeButton: true, maxWidth: "320px" })
            .setLngLat(event.lngLat)
            .setDOMContent(trafficPopupContent(item, trafficRoadName(feature?.properties)))
            .addTo(map)
        })
        map.on("mouseenter", TRAFFIC_OVERLAY_LAYER_ID, () => { map.getCanvas().style.cursor = "pointer" })
        map.on("mouseleave", TRAFFIC_OVERLAY_LAYER_ID, () => { map.getCanvas().style.cursor = "" })
        map.on("click", TRAFFIC_OVERLAY_LAYER_ID, (event) => {
          const traversalKey = Number(event.features?.[0]?.properties?.traversal_key)
          const item = trafficOverlayItemsRef.current?.find((overlay) => overlay.item.traversal_key === traversalKey)?.item
          if (!item) return
          const graphFeature = map.queryRenderedFeatures(event.point, { layers: [TRAFFIC_LAYER_ID] })
            .find((feature) => Number(feature.id) === traversalKey)
          new maplibregl.Popup({ closeButton: true, maxWidth: "320px" })
            .setLngLat(event.lngLat)
            .setDOMContent(trafficPopupContent(item, trafficRoadName(graphFeature?.properties)))
            .addTo(map)
        })
      }
      map.on("mouseenter", DEBUG_POINT_LAYER_ID, () => { map.getCanvas().style.cursor = "pointer" })
      map.on("mouseleave", DEBUG_POINT_LAYER_ID, () => { map.getCanvas().style.cursor = "" })
      map.on("click", DEBUG_POINT_LAYER_ID, (event) => {
        const feature = event.features?.[0]
        if (!feature) return
        const properties = feature.properties ?? {}
        const container = document.createElement("div")
        container.className = "grid gap-1 text-xs"
        const decision = String(properties.decision ?? "")
        const decisionLabel = {
          accepted: "Được tiếp nhận",
          filtered: "Bị lọc",
          rejected: "Lỗi CSV",
        }[decision] ?? decision
        container.textContent = `${properties.driver_id ? `${properties.driver_id} · ` : ""}Dòng ${properties.row} · ${decisionLabel} · ${properties.reason}`
        new maplibregl.Popup({ closeButton: true, maxWidth: "320px" })
          .setLngLat(event.lngLat)
          .setDOMContent(container)
          .addTo(map)
      })
    })
    map.on("error", () => setMapFailed(true))

    return () => {
      disposed = true
      cancelTrafficRef.current()
      for (const marker of debugMarkersRef.current) marker.remove()
      debugMarkersRef.current = []
      if (trafficRefreshTimer != null) window.clearTimeout(trafficRefreshTimer)
      if (trafficRefreshInterval != null) window.clearInterval(trafficRefreshInterval)
      if (performanceCameraInterval != null) window.clearInterval(performanceCameraInterval)
      loadedRef.current = false
      refreshTrafficRef.current = () => {}
      cancelTrafficRef.current = () => {}
      map.remove()
      mapRef.current = null
      maplibregl.removeProtocol("pmtiles")
    }
  }, [autoPan, city, prioritizeInteraction, showGraph, showTrafficDetails, showTrafficLegend, trafficCacheMs, trafficMode, trafficRefreshMs])

  useEffect(() => {
    const nextFocus: [number, number] | null = focusLongitude == null || focusLatitude == null
      ? null
      : [focusLongitude, focusLatitude]
    focusRef.current = nextFocus
    const map = mapRef.current
    if (!map || !loadedRef.current || !nextFocus) return
    map.flyTo({ center: nextFocus, zoom: 16, duration: 700 })
  }, [focusLatitude, focusLongitude])

  useEffect(() => {
    if (trafficRefreshToken == null) return
    refreshTrafficRef.current()
  }, [trafficRefreshToken])

	useEffect(() => {
		cancelTrafficRef.current()
    const map = mapRef.current
    const clearedItems: TrafficItem[] = [...trafficItemsRef.current.values()].map((item) => ({
      traversal_key: item.traversal_key,
      vehicle_type: item.vehicle_type,
      traffic_status: "UNKNOWN" as const,
    }))
    if (map && loadedRef.current && clearedItems.length > 0) {
      const controller = new AbortController()
      void applyTrafficFeatureStates(map, clearedItems, controller.signal)
    }
		trafficItemsRef.current.clear()
		if (showTrafficLegend) setTrafficCounts({ UNKNOWN: 0, FREE: 0, MODERATE: 0, SLOW: 0, CONGESTED: 0 })
		refreshTrafficRef.current()
	}, [showTrafficLegend, trafficOverrideItems, trafficTraversalKeys, trafficVehicleType])

  useEffect(() => {
    const map = mapRef.current
    if (!map || !loadedRef.current) return
    const source = map.getSource(TRAFFIC_OVERLAY_SOURCE_ID) as GeoJSONSource | undefined
    source?.setData(trafficOverlayCollection(trafficOverlayItems ?? []))
  }, [trafficOverlayItems])

  useEffect(() => {
    const map = mapRef.current
    if (!map || !loadedRef.current || !mapMatchResult) return
    displayMapMatchResult(map, mapMatchResult)
  }, [mapMatchResult])

  useEffect(() => {
    debugPointsRef.current = debugPoints
    const map = mapRef.current
    if (!map || !loadedRef.current) return
    for (const marker of debugMarkersRef.current) marker.remove()
    debugMarkersRef.current = createDebugMarkers(map, debugPoints)
    setGeoJSON(map, DEBUG_POINT_SOURCE_ID, debugPointCollection(debugPoints))
    if (debugPoints.length === 0) return
    const bounds = new maplibregl.LngLatBounds()
    for (const point of debugPoints) bounds.extend([point.longitude, point.latitude])
    if (!bounds.isEmpty()) map.fitBounds(bounds, { padding: 70, maxZoom: 16, duration: 600 })
  }, [debugPoints])

  return (
    <div className="absolute inset-0">
      <div ref={containerRef} className="h-full w-full" aria-label="Bản đồ giao thông" />

      {showGraph ? <div className="pointer-events-none absolute right-4 top-4 z-20 grid gap-2 rounded-xl border border-white/10 bg-card/90 px-3 py-2.5 text-xs shadow-xl backdrop-blur-xl">
        <span className="font-semibold text-foreground">Graph hai chiều</span>
        <span className="flex items-center gap-2 text-muted-foreground">
          <i className="h-0.5 w-6" style={{ backgroundColor: GRAPH_CENTERLINE_COLOR }} />
          Centerline thật
        </span>
        <span className="flex items-center gap-2 text-muted-foreground">
          <i className="h-0.5 w-6" style={{ backgroundColor: GRAPH_FORWARD_COLOR }} />
          Forward →
        </span>
        <span className="flex items-center gap-2 text-muted-foreground">
          <i className="h-0.5 w-6" style={{ backgroundColor: GRAPH_REVERSE_COLOR }} />
          Reverse ←
        </span>
        <span className="flex items-center gap-2 text-muted-foreground">
          <i className="w-6 border-t-2 border-dashed" style={{ borderColor: SNAP_LINK_COLOR }} />
          Raw → snapped
        </span>
      </div> : null}

      {showTrafficLegend ? <div className="pointer-events-none absolute bottom-4 left-4 z-20 flex items-center gap-3 rounded-xl border border-white/10 bg-card/90 px-3 py-2 text-xs shadow-xl backdrop-blur-xl">
        <span className="font-semibold text-foreground">Giao thông</span>
        <span className="flex items-center gap-1 text-muted-foreground"><i className="h-2.5 w-5 rounded bg-green-500" />Thoáng {trafficCounts.FREE}</span>
        <span className="flex items-center gap-1 text-muted-foreground"><i className="h-2.5 w-5 rounded bg-yellow-400" />Đông {trafficCounts.MODERATE}</span>
        <span className="flex items-center gap-1 text-muted-foreground"><i className="h-2.5 w-5 rounded bg-red-500" />Chậm {trafficCounts.SLOW}</span>
        <span className="flex items-center gap-1 text-muted-foreground"><i className="h-2.5 w-5 rounded bg-red-900" />Tắc {trafficCounts.CONGESTED}</span>
      </div> : null}

      {trafficError && !mapFailed ? (
        <div className="absolute bottom-16 left-1/2 z-20 -translate-x-1/2 rounded-xl border border-amber-500/20 bg-card/95 px-4 py-2 text-sm text-amber-200 shadow-xl">
          Dữ liệu giao thông tạm thời không khả dụng: {trafficError}
        </div>
      ) : null}

      {mapFailed ? (
        <div className="absolute bottom-4 left-1/2 z-10 -translate-x-1/2 rounded-xl border border-amber-500/20 bg-card/95 px-4 py-3 text-sm text-amber-200 shadow-xl">
          Không tải được bản đồ hoặc graph. Hãy kiểm tra kết nối và file PMTiles.
        </div>
      ) : null}
    </div>
  )
}
