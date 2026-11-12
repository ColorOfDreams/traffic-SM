package sim

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Router lấy tuyến đường giữa hai điểm.
type Router interface {
	Route(ctx context.Context, from, to LatLng, profile string) ([]LatLng, error)
}

// GraphHopperRouter gọi GET /route của GraphHopper.
type GraphHopperRouter struct {
	baseURL string
	client  *http.Client
}

func NewGraphHopperRouter(baseURL string, timeout time.Duration) *GraphHopperRouter {
	return &GraphHopperRouter{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: timeout},
	}
}

func (router *GraphHopperRouter) Route(
	ctx context.Context,
	from, to LatLng,
	profile string,
) ([]LatLng, error) {
	query := url.Values{}
	query.Add("point", fmt.Sprintf("%f,%f", from.Lat, from.Lng))
	query.Add("point", fmt.Sprintf("%f,%f", to.Lat, to.Lng))
	query.Set("profile", profile)
	query.Set("points_encoded", "false")
	query.Set("instructions", "false")
	query.Set("ch.disable", "true")

	request, err := http.NewRequestWithContext(
		ctx, http.MethodGet, router.baseURL+"/route?"+query.Encode(), nil,
	)
	if err != nil {
		return nil, err
	}
	response, err := router.client.Do(request)
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GraphHopper route returned %s", response.Status)
	}

	var body struct {
		Paths []struct {
			Points struct {
				Coordinates [][]float64 `json:"coordinates"`
			} `json:"points"`
		} `json:"paths"`
	}
	if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
		return nil, fmt.Errorf("decode route: %w", err)
	}
	if len(body.Paths) == 0 {
		return nil, fmt.Errorf("no route found")
	}
	coordinates := body.Paths[0].Points.Coordinates
	points := make([]LatLng, 0, len(coordinates))
	for _, pair := range coordinates {
		if len(pair) < 2 {
			continue
		}
		points = append(points, LatLng{Lat: pair[1], Lng: pair[0]}) // GeoJSON là [lng, lat]
	}
	if len(points) < 2 {
		return nil, fmt.Errorf("route has fewer than two points")
	}
	return points, nil
}
