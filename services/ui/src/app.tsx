import { useState } from "react"

import { CitySwitcher } from "@/components/city-switcher"
import { MapCanvas } from "@/components/map-canvas"
import { MapMatchPanel } from "@/components/map-match-panel"
import type { CityId } from "@/data/cities"
import type { MapMatchResult } from "@/data/map-match"
import type { TrafficVehicleType } from "@/data/traffic"

export function App() {
  const [city, setCity] = useState<CityId>("hanoi")
  const [trafficVehicleType, setTrafficVehicleType] = useState<TrafficVehicleType>("bike")
  return (
    <main className="relative h-dvh w-full overflow-hidden bg-background">
      <MapCanvas
        city={city}
        mapMatchResult={null}
        showGraph={false}
        showTrafficLegend={false}
        trafficVehicleType={trafficVehicleType}
        trafficCacheMs={30_000}
        prioritizeInteraction
      />
      <div className="absolute left-1/2 top-4 z-30 flex max-w-[calc(100%-2rem)] -translate-x-1/2 items-center gap-1 rounded-xl border border-border bg-card/92 p-1 shadow-xl backdrop-blur-xl">
        <CitySwitcher city={city} onChange={setCity} embedded />
        <span className="mx-1 h-5 w-px bg-border" aria-hidden="true" />
        <div className="flex gap-1" role="group" aria-label="Loại phương tiện hiển thị">
          {(["bike", "car"] as const).map((vehicleType) => (
            <button
              key={vehicleType}
              type="button"
              onClick={() => setTrafficVehicleType(vehicleType)}
              aria-pressed={trafficVehicleType === vehicleType}
              className={`rounded-lg px-3 py-2 text-xs font-semibold transition-colors ${trafficVehicleType === vehicleType ? "bg-primary text-primary-foreground" : "text-muted-foreground hover:bg-accent hover:text-foreground"}`}
            >
              {vehicleType === "bike" ? "Xe máy" : "Ô tô"}
            </button>
          ))}
        </div>
      </div>
    </main>
  )
}

export function MatchingPage({ embedded = false }: { embedded?: boolean }) {
  const [city, setCity] = useState<CityId>("hanoi")
  const [mapMatchResult, setMapMatchResult] = useState<MapMatchResult | null>(null)

  return (
    <main className={`relative w-full overflow-hidden bg-background ${embedded ? "h-full" : "h-dvh"}`}>
      <MapCanvas city={city} mapMatchResult={mapMatchResult} showTrafficDetails />
      <CitySwitcher city={city} onChange={setCity} />
      <MapMatchPanel onResult={setMapMatchResult} />
    </main>
  )
}
