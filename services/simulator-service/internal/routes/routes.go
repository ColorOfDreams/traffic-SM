package routes

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Coordinate [2]float64

type Template struct {
	ID             string       `json:"id"`
	VehicleType    string       `json:"vehicle_type"`
	DistanceM      float64      `json:"distance_m"`
	DurationMS     int64        `json:"duration_ms"`
	RushHourWeight float64      `json:"rush_hour_weight,omitempty"`
	Coordinates    []Coordinate `json:"coordinates"`
}

type Pool struct {
	City      string     `json:"city"`
	Generated time.Time  `json:"generated_at"`
	Routes    []Template `json:"routes"`
}

type Provider struct {
	baseURLs   []string
	httpClient *http.Client

	mu    sync.Mutex
	cache *Pool
}

type hanoiAnchor struct {
	name           string
	latitude       float64
	longitude      float64
	rushHourWeight float64
}

var hanoiAnchors = []hanoiAnchor{
	{name: "cua-nam", latitude: 21.0282, longitude: 105.8435, rushHourWeight: 5},
	{name: "ba-dinh", latitude: 21.0368, longitude: 105.8342, rushHourWeight: 2},
	{name: "hai-ba-trung", latitude: 21.0195, longitude: 105.8525, rushHourWeight: 4},
	{name: "dong-da", latitude: 21.0195, longitude: 105.8168, rushHourWeight: 5},
	{name: "long-bien", latitude: 21.0435, longitude: 105.8750, rushHourWeight: 3},
	{name: "cau-giay", latitude: 21.0360, longitude: 105.8075, rushHourWeight: 6},
}

func NewProvider(baseURLs []string, timeout time.Duration) (*Provider, error) {
	cleaned := make([]string, 0, len(baseURLs))
	for _, baseURL := range baseURLs {
		baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if baseURL == "" {
			continue
		}
		parsed, err := url.Parse(baseURL)
		if err != nil || parsed.Scheme == "" || parsed.Host == "" {
			return nil, fmt.Errorf("invalid GraphHopper URL %q", baseURL)
		}
		cleaned = append(cleaned, baseURL)
	}
	if len(cleaned) == 0 {
		return nil, errors.New("at least one GraphHopper URL is required")
	}
	if timeout <= 0 {
		return nil, errors.New("GraphHopper timeout must be positive")
	}
	return &Provider{
		baseURLs:   cleaned,
		httpClient: &http.Client{Timeout: timeout},
	}, nil
}

func (provider *Provider) Hanoi(ctx context.Context, routesPerVehicle int) (Pool, error) {
	if routesPerVehicle < 1 || routesPerVehicle > 100 {
		return Pool{}, errors.New("routes per vehicle must be from 1 to 100")
	}

	provider.mu.Lock()
	defer provider.mu.Unlock()
	if provider.cache != nil && countVehicle(provider.cache.Routes, "car") >= routesPerVehicle &&
		countVehicle(provider.cache.Routes, "bike") >= routesPerVehicle {
		return clonePool(*provider.cache, routesPerVehicle), nil
	}

	routes := make([]Template, 0, routesPerVehicle*2)
	profiles := []struct {
		vehicleType string
		profile     string
	}{
		{vehicleType: "car", profile: "car"},
		{vehicleType: "bike", profile: "motorcycle"},
	}
	for _, profile := range profiles {
		for index := 0; index < routesPerVehicle; index++ {
			anchor := hanoiAnchors[index%len(hanoiAnchors)]
			distanceM := 3500 + index%6*900
			seed := 10_000*index + 97*len(routes) + 42
			route, err := provider.fetchRoundTrip(
				ctx, provider.baseURLs[len(routes)%len(provider.baseURLs)], profile.profile,
				profile.vehicleType, anchor, distanceM, seed, index,
			)
			if err != nil {
				return Pool{}, err
			}
			routes = append(routes, route)
		}
	}

	pool := Pool{City: "hanoi", Generated: time.Now().UTC(), Routes: routes}
	provider.cache = &pool
	return clonePool(pool, routesPerVehicle), nil
}

func (provider *Provider) fetchRoundTrip(
	ctx context.Context,
	baseURL string,
	profile string,
	vehicleType string,
	anchor hanoiAnchor,
	distanceM int,
	seed int,
	index int,
) (Template, error) {
	query := url.Values{}
	query.Set("profile", profile)
	query.Set("point", strconv.FormatFloat(anchor.latitude, 'f', 6, 64)+","+
		strconv.FormatFloat(anchor.longitude, 'f', 6, 64))
	query.Set("algorithm", "round_trip")
	query.Set("round_trip.distance", strconv.Itoa(distanceM))
	query.Set("round_trip.seed", strconv.Itoa(seed))
	query.Set("points_encoded", "false")
	query.Set("ch.disable", "true")

	request, err := http.NewRequestWithContext(ctx, http.MethodGet, baseURL+"/route?"+query.Encode(), nil)
	if err != nil {
		return Template{}, err
	}
	response, err := provider.httpClient.Do(request)
	if err != nil {
		return Template{}, fmt.Errorf("generate %s route %d: %w", vehicleType, index, err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return Template{}, fmt.Errorf("generate %s route %d: GraphHopper returned HTTP %d", vehicleType, index, response.StatusCode)
	}

	var payload struct {
		Paths []struct {
			Distance float64 `json:"distance"`
			Time     int64   `json:"time"`
			Points   struct {
				Type        string       `json:"type"`
				Coordinates []Coordinate `json:"coordinates"`
			} `json:"points"`
		} `json:"paths"`
	}
	decoder := json.NewDecoder(response.Body)
	if err := decoder.Decode(&payload); err != nil {
		return Template{}, fmt.Errorf("decode %s route %d: %w", vehicleType, index, err)
	}
	if len(payload.Paths) == 0 {
		return Template{}, fmt.Errorf("generate %s route %d: GraphHopper returned no path", vehicleType, index)
	}
	path := payload.Paths[0]
	if path.Points.Type != "LineString" || len(path.Points.Coordinates) < 3 || path.Distance <= 0 || path.Time <= 0 {
		return Template{}, fmt.Errorf("generate %s route %d: GraphHopper returned an invalid path", vehicleType, index)
	}
	if distanceMeters(path.Points.Coordinates[0], path.Points.Coordinates[len(path.Points.Coordinates)-1]) > 30 {
		return Template{}, fmt.Errorf("generate %s route %d: round trip is not closed", vehicleType, index)
	}

	return Template{
		ID:             fmt.Sprintf("hanoi-%s-%s-%03d", vehicleType, anchor.name, index),
		VehicleType:    vehicleType,
		DistanceM:      path.Distance,
		DurationMS:     path.Time,
		RushHourWeight: anchor.rushHourWeight,
		Coordinates:    append([]Coordinate(nil), path.Points.Coordinates...),
	}, nil
}

func countVehicle(routes []Template, vehicleType string) int {
	count := 0
	for _, route := range routes {
		if route.VehicleType == vehicleType {
			count++
		}
	}
	return count
}

func clonePool(source Pool, routesPerVehicle int) Pool {
	result := Pool{City: source.City, Generated: source.Generated}
	counts := map[string]int{"car": 0, "bike": 0}
	for _, route := range source.Routes {
		if counts[route.VehicleType] >= routesPerVehicle {
			continue
		}
		clone := route
		clone.Coordinates = append([]Coordinate(nil), route.Coordinates...)
		result.Routes = append(result.Routes, clone)
		counts[route.VehicleType]++
	}
	return result
}

func distanceMeters(left Coordinate, right Coordinate) float64 {
	const earthRadiusM = 6_371_000.0
	leftLatitude := left[1] * math.Pi / 180
	rightLatitude := right[1] * math.Pi / 180
	deltaLatitude := (right[1] - left[1]) * math.Pi / 180
	deltaLongitude := (right[0] - left[0]) * math.Pi / 180
	a := math.Sin(deltaLatitude/2)*math.Sin(deltaLatitude/2) +
		math.Cos(leftLatitude)*math.Cos(rightLatitude)*math.Sin(deltaLongitude/2)*math.Sin(deltaLongitude/2)
	return earthRadiusM * 2 * math.Atan2(math.Sqrt(a), math.Sqrt(1-a))
}
