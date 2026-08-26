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
	City           string       `json:"city,omitempty"`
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
	cache map[string]*Pool
}

type cityAnchor struct {
	name           string
	latitude       float64
	longitude      float64
	rushHourWeight float64
}

var cityAnchors = map[string][]cityAnchor{
	"hanoi": {
		{name: "nga-tu-so", latitude: 21.0026, longitude: 105.8195, rushHourWeight: 6},
		{name: "cau-giay", latitude: 21.0360, longitude: 105.8075, rushHourWeight: 5},
		{name: "cau-chuong-duong", latitude: 21.0392, longitude: 105.8607, rushHourWeight: 5},
		{name: "tran-duy-hung", latitude: 21.0079, longitude: 105.7993, rushHourWeight: 4},
		{name: "cua-nam", latitude: 21.0282, longitude: 105.8435, rushHourWeight: 3},
		{name: "ho-tay", latitude: 21.0580, longitude: 105.8180, rushHourWeight: 1},
	},
	"hochiminh": {
		{name: "hang-xanh", latitude: 10.8014, longitude: 106.7110, rushHourWeight: 6},
		{name: "an-suong", latitude: 10.8387, longitude: 106.6145, rushHourWeight: 6},
		{name: "cau-sai-gon", latitude: 10.7980, longitude: 106.7260, rushHourWeight: 5},
		{name: "cong-hoa", latitude: 10.8010, longitude: 106.6530, rushHourWeight: 5},
		{name: "nga-sau-phu-dong", latitude: 10.7713, longitude: 106.6923, rushHourWeight: 3},
		{name: "cau-phu-my", latitude: 10.7468, longitude: 106.7318, rushHourWeight: 1},
	},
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
		cache:      make(map[string]*Pool),
	}, nil
}

func (provider *Provider) Hanoi(ctx context.Context, routesPerVehicle int) (Pool, error) {
	return provider.City(ctx, "hanoi", routesPerVehicle)
}

func (provider *Provider) City(ctx context.Context, city string, routesPerVehicle int) (Pool, error) {
	if routesPerVehicle < 1 || routesPerVehicle > 100 {
		return Pool{}, errors.New("routes per vehicle must be from 1 to 100")
	}
	anchors, ok := cityAnchors[city]
	if !ok {
		return Pool{}, errors.New("city must be hanoi or hochiminh")
	}

	provider.mu.Lock()
	defer provider.mu.Unlock()
	if cached := provider.cache[city]; cached != nil && countVehicle(cached.Routes, "car") >= routesPerVehicle &&
		countVehicle(cached.Routes, "bike") >= routesPerVehicle {
		return clonePool(*cached, routesPerVehicle), nil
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
			anchor := anchors[index%len(anchors)]
			distanceM := 3500 + index%6*900
			seed := 10_000*index + 97*len(routes) + 42
			route, err := provider.fetchRoundTrip(
				ctx, provider.baseURLs[len(routes)%len(provider.baseURLs)], profile.profile,
				city, profile.vehicleType, anchor, distanceM, seed, index,
			)
			if err != nil {
				return Pool{}, err
			}
			routes = append(routes, route)
		}
	}

	pool := Pool{City: city, Generated: time.Now().UTC(), Routes: routes}
	provider.cache[city] = &pool
	return clonePool(pool, routesPerVehicle), nil
}

func (provider *Provider) fetchRoundTrip(
	ctx context.Context,
	baseURL string,
	profile string,
	city string,
	vehicleType string,
	anchor cityAnchor,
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
		ID:             fmt.Sprintf("%s-%s-%s-%03d", city, vehicleType, anchor.name, index),
		City:           city,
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
