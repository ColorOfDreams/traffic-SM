export type CityId = "hanoi" | "hochiminh"

export type City = {
  id: CityId
  label: string
  center: [number, number]
}

export const CITIES: Record<CityId, City> = {
  hanoi: {
    id: "hanoi",
    label: "Hà Nội",
    center: [105.8432, 21.0065],
  },
  hochiminh: {
    id: "hochiminh",
    label: "Hồ Chí Minh",
    center: [106.7017, 10.7784],
  },
}

export const CITY_IDS = Object.keys(CITIES) as CityId[]
