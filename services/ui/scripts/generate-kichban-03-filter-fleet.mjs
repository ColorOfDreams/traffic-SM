import { writeFileSync } from "node:fs"
import { fileURLToPath } from "node:url"

const centerline = [
  [105.8431500, 21.0078573],
  [105.8432500, 21.0078669],
  [105.8433500, 21.0078773],
  [105.8434500, 21.0078877],
  [105.8435500, 21.0078983],
  [105.8436500, 21.0079087],
  [105.8437500, 21.0079191],
  [105.8438500, 21.0079296],
]

const header = "driver_id,t_timestamp,lat,lng,bearing,bearing_acc,horizontal_acc,speed,speed_acc,time_delta,vertical_acc,status,vehicle_type,time,timestamp,altitude,side,delta_time,distance"
const rows = [header]
const startedAt = 1787655600

for (let driverIndex = 1; driverIndex <= 15; driverIndex++) {
  const driverID = `filter-fleet-03-${String(driverIndex).padStart(2, "0")}`
  const longitudinalShift = ((driverIndex - 8) * 1.5) / 104_000
  const laneOffsetMeters = ((driverIndex - 1) % 5) * 0.8
  const side = driverIndex % 2 === 0 ? -1 : 1
  const validOffsetMeters = 15 + ((driverIndex % 3) - 1) * 0.7
  for (let pointIndex = 0; pointIndex < centerline.length; pointIndex++) {
    const [centerLongitude, centerLatitude] = centerline[pointIndex]
    const offsetMeters = pointIndex < 4 ? laneOffsetMeters : pointIndex < 7 ? validOffsetMeters : side * 40
    const latitudeOffset = offsetMeters / 111_320
    const elapsed = pointIndex * 5
    rows.push([
      driverID,
      `00:${String(elapsed).padStart(2, "0")}.0`,
      (centerLatitude + latitudeOffset).toFixed(7),
      (centerLongitude + longitudinalShift).toFixed(7),
      84,
      5,
      pointIndex === 7 ? 40 : pointIndex >= 4 ? 15 : 5,
      pointIndex === 7 ? 5.0 : (5 + ((driverIndex + pointIndex) % 3 - 1) * 0.1).toFixed(1),
      0.5,
      elapsed === 0 ? 0 : 5,
      3,
      "IN TRIP",
      "bike",
      "8/25/2026 18:00",
      startedAt + elapsed,
      10,
      "",
      elapsed === 0 ? 0 : 5,
      elapsed === 0 ? 0 : pointIndex === 7 ? 30 : 10.5,
    ].join(","))
  }
}

const outputPath = fileURLToPath(new URL("../../../data/kichban/03_filter_fleet_15_drivers_mixed_accuracy.csv", import.meta.url))
writeFileSync(outputPath, `${rows.join("\n")}\n`, "utf8")
console.log(`Generated ${rows.length - 1} GPS rows for 15 drivers`)
