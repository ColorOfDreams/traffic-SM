package routes

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestHanoiBuildsVehicleRoutesAndCachesThem(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, request *http.Request) {
		requests.Add(1)
		query := request.URL.Query()
		if query.Get("algorithm") != "round_trip" || query.Get("points_encoded") != "false" || query.Get("ch.disable") != "true" {
			t.Errorf("unexpected query: %s", request.URL.RawQuery)
		}
		if profile := query.Get("profile"); profile != "car" && profile != "motorcycle" {
			t.Errorf("profile=%q", profile)
		}
		response.Header().Set("Content-Type", "application/json")
		fmt.Fprint(response, `{"paths":[{"distance":5000,"time":450000,"points":{"type":"LineString","coordinates":[[105.84,21.02],[105.85,21.03],[105.84,21.02]]}}]}`)
	}))
	defer server.Close()

	provider, err := NewProvider([]string{server.URL}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	first, err := provider.Hanoi(context.Background(), 2)
	if err != nil {
		t.Fatal(err)
	}
	second, err := provider.Hanoi(context.Background(), 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(first.Routes) != 4 || len(second.Routes) != 2 {
		t.Fatalf("route counts first=%d second=%d", len(first.Routes), len(second.Routes))
	}
	if requests.Load() != 4 {
		t.Fatalf("requests=%d, want 4 because second call must use cache", requests.Load())
	}
	if first.Routes[0].VehicleType != "car" || first.Routes[2].VehicleType != "bike" {
		t.Fatalf("unexpected route order: %+v", first.Routes)
	}
	first.Routes[0].Coordinates[0][0] = 0
	if second.Routes[0].Coordinates[0][0] == 0 {
		t.Fatal("cached coordinates were exposed to caller mutation")
	}
}

func TestHanoiRejectsNonClosedRoundTrip(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		fmt.Fprint(response, `{"paths":[{"distance":5000,"time":450000,"points":{"type":"LineString","coordinates":[[105.84,21.02],[105.85,21.03],[106.84,22.02]]}}]}`)
	}))
	defer server.Close()
	provider, err := NewProvider([]string{server.URL}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := provider.Hanoi(context.Background(), 1); err == nil {
		t.Fatal("expected non-closed route error")
	}
}

func TestCityBuildsAndCachesHoChiMinhSeparately(t *testing.T) {
	var requests atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(response http.ResponseWriter, _ *http.Request) {
		requests.Add(1)
		fmt.Fprint(response, `{"paths":[{"distance":5000,"time":450000,"points":{"type":"LineString","coordinates":[[106.71,10.80],[106.72,10.81],[106.71,10.80]]}}]}`)
	}))
	defer server.Close()
	provider, err := NewProvider([]string{server.URL}, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := provider.City(context.Background(), "hochiminh", 1)
	if err != nil {
		t.Fatal(err)
	}
	if pool.City != "hochiminh" || len(pool.Routes) != 2 || !strings.HasPrefix(pool.Routes[0].ID, "hochiminh-") {
		t.Fatalf("unexpected Ho Chi Minh pool: %+v", pool)
	}
	if _, err := provider.City(context.Background(), "hochiminh", 1); err != nil {
		t.Fatal(err)
	}
	if requests.Load() != 2 {
		t.Fatalf("requests=%d, want one car and one bike route before cache reuse", requests.Load())
	}
}

func TestNewProviderValidatesConfiguration(t *testing.T) {
	if _, err := NewProvider(nil, time.Second); err == nil {
		t.Fatal("expected missing URL error")
	}
	if _, err := NewProvider([]string{"not-a-url"}, time.Second); err == nil {
		t.Fatal("expected invalid URL error")
	}
}
