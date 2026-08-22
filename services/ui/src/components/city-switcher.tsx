import { CITIES, CITY_IDS, type CityId } from "@/data/cities"

type CitySwitcherProps = {
  city: CityId
  onChange: (city: CityId) => void
  embedded?: boolean
}

export function CitySwitcher({ city, onChange, embedded = false }: CitySwitcherProps) {
  return (
    <nav
      className={embedded
        ? "flex gap-1"
        : "absolute left-1/2 top-4 z-20 flex -translate-x-1/2 gap-1 rounded-2xl border border-white/10 bg-card/90 p-1.5 shadow-2xl backdrop-blur-xl"}
      aria-label="Chọn thành phố"
    >
      {CITY_IDS.map((cityId) => (
        <button
          key={cityId}
          type="button"
          className={`${embedded ? "rounded-lg px-3 py-2 text-xs" : "rounded-xl px-5 py-2.5 text-sm"} font-semibold transition-colors ${
            city === cityId
              ? "bg-primary text-primary-foreground"
              : "text-muted-foreground hover:bg-accent hover:text-foreground"
          }`}
          aria-pressed={city === cityId}
          onClick={() => onChange(cityId)}
        >
          {CITIES[cityId].label}
        </button>
      ))}
    </nav>
  )
}
