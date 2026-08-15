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
  queryTraffic,
  type TrafficItem,
	type TrafficVehicleType,
} from "@/data/traffic"

type MapCanvasProps = {
  city: CityId
  mapMatchResult: MapMatchResult | null
  showGraph?: boolean
  showTrafficDetails?: boolean
  focus?: [number, number] | null
  trafficRefreshToken?: string | number | null
  trafficMode?: "live" | "synthetic"
  trafficRefreshMs?: number
	trafficVehicleType?: TrafficVehicleType
  autoPan?: boolean
  onTrafficPerformanceSample?: (sample: TrafficPerformanceSample) => void
}

const MAP_STYLE = "https://tiles.openfreemap.org/styles/liberty"
const DEFAULT_ZOOM = 13.5
const GRAPH_SOURCE_ID = "city-graph"
const GRAPH_OVERVIEW_LAYER_ID = "city-graph-overview"
const GRAPH_DIRECTION_CASING_LAYER_ID = "city-graph-direction-casing"
const GRAPH_DIRECTION_LAYER_ID = "city-graph-direction"
const TRAFFIC_CASING_LAYER_ID = "city-traffic-casing"
const TRAFFIC_LAYER_ID = "city-traffic"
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

const GRAPH_FORWARD_COLOR = "#2563eb"
const GRAPH_REVERSE_COLOR = "#f97316"
const GRAPH_CENTERLINE_COLOR = "#22c55e"
const SNAP_LINK_COLOR = "#eab308"
const TRAFFIC_REFRESH_MS = 30_000
const TRAFFIC_QUERY_CHUNK_SIZE = 2000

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

function addTrafficLayers(map: maplibregl.Map) {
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
      "line-opacity": 0,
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
        "FREE", "#22c55e",
        "MODERATE", "#facc15",
        "SLOW", "#ef4444",
        "CONGESTED", "#991b1b",
        "#22c55e",
      ],
      "line-width": [
        "interpolate", ["linear"], ["zoom"],
        8, ["match", ["feature-state", "display_traffic_status"], "MODERATE", 1.4, "SLOW", 2.2, "CONGESTED", 2.8, 0.8],
        12, ["match", ["feature-state", "display_traffic_status"], "MODERATE", 3, "SLOW", 4.5, "CONGESTED", 5.5, 1.8],
        16, ["match", ["feature-state", "display_traffic_status"], "MODERATE", 5.5, "SLOW", 7, "CONGESTED", 8.5, 4.5],
        18, ["match", ["feature-state", "display_traffic_status"], "MODERATE", 7.5, "SLOW", 9, "CONGESTED", 11, 6.5],
      ],
      "line-offset": ["interpolate", ["linear"], ["zoom"], 8, 0, 13, 0, 16, 3, 18, 5],
      "line-opacity": 0,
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

function trafficPopupContent(item: TrafficItem) {
  const effective = effectiveTrafficState(item)
  const container = document.createElement("div")
  container.className = "grid gap-1 text-xs"
  const rows: Array<[string, string]> = [
    ["Traversal", String(item.traversal_key)],
	["Vehicle", item.vehicle_type === "car" ? "Ô tô" : "Xe máy"],
    ["Published status", effective.traffic_status],
    ["Raw status", item.raw_traffic_status ?? "—"],
    ["Current speed", item.current_speed == null ? "Cold-start" : `${(item.current_speed * 3.6).toFixed(1)} km/h`],
    ["Reference speed", item.reference_speed == null ? "—" : `${(item.reference_speed * 3.6).toFixed(1)} km/h`],
    ["Displayed ratio", effective.ratio == null ? "—" : effective.ratio.toFixed(3)],
    ["Measured ratio", item.ratio == null ? "—" : item.ratio.toFixed(3)],
    ["Drivers", item.driver_count == null ? "—" : String(item.driver_count)],
	["Minimum drivers", item.minimum_driver_count == null ? "—" : String(item.minimum_driver_count)],
	["Window / calculation", item.window_seconds == null || item.update_interval_seconds == null ? "—" : `${item.window_seconds}s / ${item.update_interval_seconds}s`],
	["Data sufficient", item.data_sufficient == null ? "—" : item.data_sufficient ? "Có" : "Không — fallback"],
	["Fallback step", item.fallback_step == null ? "—" : String(item.fallback_step)],
	["Updated", item.updated_at == null ? "Cold-start" : new Date(item.updated_at).toLocaleString("vi-VN")],
	["Status updated", item.status_updated_at == null ? "—" : new Date(item.status_updated_at).toLocaleString("vi-VN")],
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

function applyTrafficFeatureStates(
  map: maplibregl.Map,
  items: Iterable<TrafficItem>,
) {
  for (const item of items) {
    const effective = effectiveTrafficState(item)
    map.setFeatureState(
      { source: GRAPH_SOURCE_ID, sourceLayer: GRAPH_SOURCE_LAYER, id: item.traversal_key },
      {
        ...item,
        display_traffic_status: effective.traffic_status,
        display_ratio: effective.ratio,
      },
    )
  }
}

export function MapCanvas({
  city,
  mapMatchResult,
  showGraph = true,
  showTrafficDetails = false,
  focus = null,
  trafficRefreshToken = null,
  trafficMode = "live",
  trafficRefreshMs = TRAFFIC_REFRESH_MS,
	trafficVehicleType = "bike",
  autoPan = false,
  onTrafficPerformanceSample,
}: MapCanvasProps) {
  const focusLongitude = focus?.[0] ?? null
  const focusLatitude = focus?.[1] ?? null
  const containerRef = useRef<HTMLDivElement>(null)
  const mapRef = useRef<maplibregl.Map | null>(null)
  const cityRef = useRef(city)
  const focusRef = useRef(focus)
  const loadedRef = useRef(false)
  const trafficItemsRef = useRef(new Map<number, TrafficItem>())
  const refreshTrafficRef = useRef<() => void>(() => {})
  const performanceSampleRef = useRef(onTrafficPerformanceSample)
	const trafficVehicleTypeRef = useRef(trafficVehicleType)
  cityRef.current = city
  performanceSampleRef.current = onTrafficPerformanceSample
	trafficVehicleTypeRef.current = trafficVehicleType
  const [mapFailed, setMapFailed] = useState(false)
  const [trafficError, setTrafficError] = useState("")
  const [trafficCounts, setTrafficCounts] = useState({ FREE: 0, MODERATE: 0, SLOW: 0, CONGESTED: 0 })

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
    })
    mapRef.current = map
    map.addControl(new maplibregl.NavigationControl({ showCompass: false }), "bottom-right")
    map.addControl(new maplibregl.AttributionControl({ compact: true }), "bottom-right")

    let disposed = false
    let trafficAbortController: AbortController | null = null
    let trafficRefreshTimer: number | null = null
    let trafficRefreshInterval: number | null = null
    let performanceCameraInterval: number | null = null
    let syntheticTick = 0

    function setTrafficOpacity(visible: boolean) {
      if (!map.getLayer(TRAFFIC_LAYER_ID)) return
      map.setPaintProperty(TRAFFIC_CASING_LAYER_ID, "line-opacity", visible ? 0.82 : 0)
      map.setPaintProperty(TRAFFIC_LAYER_ID, "line-opacity", visible ? 0.96 : 0)
    }

    async function refreshTraffic() {
      if (disposed || !loadedRef.current) {
        setTrafficOpacity(false)
        return
      }
      const totalStarted = performance.now()
      applyTrafficFeatureStates(map, trafficItemsRef.current.values())
      const traversalKeys = visibleTraversalKeys(map)
      if (traversalKeys.length === 0) return

      trafficAbortController?.abort()
      const controller = new AbortController()
      trafficAbortController = controller
      try {
        const dataStarted = performance.now()
        let items: TrafficItem[]
        if (trafficMode === "synthetic") {
          syntheticTick++
          items = syntheticTrafficItems(traversalKeys, syntheticTick, Date.now()).map((item) => ({
			...item,
			vehicle_type: trafficVehicleTypeRef.current,
		  }))
        } else {
          const chunks = trafficKeyChunks(traversalKeys)
          const responses = await Promise.all(
            chunks.map((keys) => queryTraffic(cityRef.current, trafficVehicleTypeRef.current, keys, controller.signal)),
          )
          items = responses.flat()
        }
        const dataMS = performance.now() - dataStarted
        if (disposed || controller.signal.aborted) return

        const nextItems = new Map<number, TrafficItem>()
        const nextCounts = { FREE: 0, MODERATE: 0, SLOW: 0, CONGESTED: 0 }
        for (const item of items) {
          nextItems.set(item.traversal_key, item)
          nextCounts[effectiveTrafficState(item).traffic_status]++
        }
        trafficItemsRef.current = nextItems
        setTrafficCounts(nextCounts)
        const featureStateStarted = performance.now()
        applyTrafficFeatureStates(map, nextItems.values())
        const featureStateMS = performance.now() - featureStateStarted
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
        if (controller.signal.aborted || disposed) return
        setTrafficError(error instanceof Error ? error.message : "Không tải được dữ liệu giao thông")
        if (trafficItemsRef.current.size === 0) setTrafficOpacity(false)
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
      addTrafficLayers(map)
      applyRoadClassFilters(map)
      addMapMatchLayers(map)
      loadedRef.current = true
      setMapFailed(false)

      map.on("zoomend", () => {
        applyRoadClassFilters(map)
        scheduleTrafficRefresh()
      })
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
            .setDOMContent(trafficPopupContent(item))
            .addTo(map)
        })
      }
    })
    map.on("error", () => setMapFailed(true))

    return () => {
      disposed = true
      trafficAbortController?.abort()
      if (trafficRefreshTimer != null) window.clearTimeout(trafficRefreshTimer)
      if (trafficRefreshInterval != null) window.clearInterval(trafficRefreshInterval)
      if (performanceCameraInterval != null) window.clearInterval(performanceCameraInterval)
      loadedRef.current = false
      refreshTrafficRef.current = () => {}
      map.remove()
      mapRef.current = null
      maplibregl.removeProtocol("pmtiles")
    }
  }, [autoPan, city, showGraph, showTrafficDetails, trafficMode, trafficRefreshMs])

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
		trafficItemsRef.current.clear()
		setTrafficCounts({ FREE: 0, MODERATE: 0, SLOW: 0, CONGESTED: 0 })
		refreshTrafficRef.current()
	}, [trafficVehicleType])

  useEffect(() => {
    const map = mapRef.current
    if (!map || !loadedRef.current || !mapMatchResult) return
    displayMapMatchResult(map, mapMatchResult)
  }, [mapMatchResult])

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

      <div className="pointer-events-none absolute bottom-4 left-4 z-20 flex items-center gap-3 rounded-xl border border-white/10 bg-card/90 px-3 py-2 text-xs shadow-xl backdrop-blur-xl">
        <span className="font-semibold text-foreground">Giao thông</span>
        <span className="flex items-center gap-1 text-muted-foreground"><i className="h-2.5 w-5 rounded bg-green-500" />Thoáng {trafficCounts.FREE}</span>
        <span className="flex items-center gap-1 text-muted-foreground"><i className="h-2.5 w-5 rounded bg-yellow-400" />Đông {trafficCounts.MODERATE}</span>
        <span className="flex items-center gap-1 text-muted-foreground"><i className="h-2.5 w-5 rounded bg-red-500" />Chậm {trafficCounts.SLOW}</span>
        <span className="flex items-center gap-1 text-muted-foreground"><i className="h-2.5 w-5 rounded bg-red-900" />Tắc {trafficCounts.CONGESTED}</span>
      </div>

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
