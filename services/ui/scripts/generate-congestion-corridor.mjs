import { writeFileSync } from "node:fs"
import { fileURLToPath } from "node:url"

const route = [
  [105.818361, 21.001699], [105.818743, 21.001964], [105.819090, 21.002218],
  [105.821552, 21.004044], [105.821774, 21.004228], [105.822026, 21.004492],
  [105.822109, 21.004606], [105.822195, 21.004742], [105.822322, 21.004855],
  [105.822630, 21.005494], [105.822784, 21.005831], [105.822878, 21.006011],
  [105.823197, 21.006762], [105.823828, 21.008047], [105.823972, 21.008272],
  [105.824260, 21.008823], [105.824787, 21.008971], [105.824950, 21.008966],
  [105.825125, 21.008939], [105.825240, 21.008894], [105.825731, 21.008667],
  [105.827990, 21.007661], [105.828703, 21.007328], [105.829480, 21.006978],
  [105.829711, 21.006863], [105.830619, 21.006443], [105.830784, 21.006352],
]

const header = "driver_id,t_timestamp,lat,lng,bearing,bearing_acc,horizontal_acc,speed,speed_acc,time_delta,vertical_acc,status,vehicle_type,time,timestamp,altitude,side,delta_time,distance"
const startedAtSeconds = 1787641200
const driverCount = 60

function radians(value) {
  return value * Math.PI / 180
}

function distanceMeters(from, to) {
  const earthRadius = 6_371_000
  const deltaLat = radians(to[1] - from[1])
  const deltaLng = radians(to[0] - from[0])
  const a = Math.sin(deltaLat / 2) ** 2
    + Math.cos(radians(from[1])) * Math.cos(radians(to[1])) * Math.sin(deltaLng / 2) ** 2
  return 2 * earthRadius * Math.atan2(Math.sqrt(a), Math.sqrt(1 - a))
}

function bearingDegrees(from, to) {
  const lat1 = radians(from[1])
  const lat2 = radians(to[1])
  const deltaLng = radians(to[0] - from[0])
  const y = Math.sin(deltaLng) * Math.cos(lat2)
  const x = Math.cos(lat1) * Math.sin(lat2) - Math.sin(lat1) * Math.cos(lat2) * Math.cos(deltaLng)
  return (Math.atan2(y, x) * 180 / Math.PI + 360) % 360
}

function speedForPoint(pointIndex, driverIndex) {
  const base = pointIndex < 3 ? 0.8 : pointIndex < 9 ? 1.2 : pointIndex < 16 ? 2.4 : 4.2
  return base + ((driverIndex % 5) - 2) * 0.05
}

const rows = [header]
for (let driverIndex = 1; driverIndex <= driverCount; driverIndex++) {
  const driverID = `09_congestion_corridor_60_driver-${String(driverIndex).padStart(2, "0")}`
  const jitter = ((driverIndex % 7) - 3) * 0.0000007
  for (let pointIndex = 0; pointIndex < route.length; pointIndex++) {
    const point = route[pointIndex]
    const previous = route[Math.max(0, pointIndex - 1)]
    const next = route[Math.min(route.length - 1, pointIndex + 1)]
    const elapsed = pointIndex
    const distance = pointIndex === 0 ? 0 : distanceMeters(previous, point)
    const timestamp = startedAtSeconds + elapsed
    rows.push([
      driverID,
      `00:${String(elapsed).padStart(2, "0")}.0`,
      (point[1] + jitter).toFixed(7),
      (point[0] - jitter).toFixed(7),
      bearingDegrees(previous, next).toFixed(1),
      5,
      5,
      speedForPoint(pointIndex, driverIndex).toFixed(2),
      0.5,
      elapsed,
      3,
      "IN TRIP",
      "bike",
      "8/25/2026 07:00",
      timestamp,
      10,
      "",
      elapsed,
      distance.toFixed(1),
    ].join(","))
  }
}

const output = `${rows.join("\n")}\n`
const fixturePath = fileURLToPath(new URL("../src/data/fixtures/congestion-corridor-60-driver-1620-gps.csv", import.meta.url))
const uploadPath = fileURLToPath(new URL("../../../data/kichban/09_congestion_corridor_60_driver_1620_gps.csv", import.meta.url))
writeFileSync(fixturePath, output, "utf8")
writeFileSync(uploadPath, output, "utf8")
console.log(`Generated ${rows.length - 1} GPS rows for ${driverCount} drivers`)
