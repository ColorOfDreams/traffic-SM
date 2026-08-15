import { useState } from "react"

import { CitySwitcher } from "@/components/city-switcher"
import { MapCanvas } from "@/components/map-canvas"
import { MapMatchPanel } from "@/components/map-match-panel"
import type { CityId } from "@/data/cities"
import type { MapMatchResult } from "@/data/map-match"
import type { TrafficVehicleType } from "@/data/traffic"

export function App() {
	const [trafficVehicleType, setTrafficVehicleType] = useState<TrafficVehicleType>("bike")
  return (
    <main className="relative h-dvh w-full overflow-hidden bg-background">
		<MapCanvas city="hanoi" mapMatchResult={null} showGraph={false} trafficVehicleType={trafficVehicleType} />
		<div className="absolute left-4 top-4 z-30 flex rounded-xl border border-white/10 bg-card/90 p-1 text-sm shadow-xl backdrop-blur-xl" role="group" aria-label="Loại phương tiện hiển thị">
			{(["bike", "car"] as const).map((vehicleType) => (
				<button
					key={vehicleType}
					type="button"
					onClick={() => setTrafficVehicleType(vehicleType)}
					aria-pressed={trafficVehicleType === vehicleType}
					className={`rounded-lg px-3 py-1.5 ${trafficVehicleType === vehicleType ? "bg-primary text-primary-foreground" : "text-muted-foreground"}`}
				>
					{vehicleType === "bike" ? "Xe máy" : "Ô tô"}
				</button>
			))}
		</div>
    </main>
  )
}

export function MatchingPage() {
  const [city, setCity] = useState<CityId>("hanoi")
  const [mapMatchResult, setMapMatchResult] = useState<MapMatchResult | null>(null)

  return (
    <main className="relative h-dvh w-full overflow-hidden bg-background">
      <MapCanvas city={city} mapMatchResult={mapMatchResult} showTrafficDetails />
      <CitySwitcher city={city} onChange={setCity} />
      <MapMatchPanel onResult={setMapMatchResult} />
    </main>
  )
}
