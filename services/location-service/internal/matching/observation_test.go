package matching

import (
	"testing"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/trace"
)

func TestFreshObservationsDropsCarriedPoints(t *testing.T) {
	observations := []MatchedObservation{
		{PointIndex: 0}, {PointIndex: 1}, {PointIndex: 2}, {PointIndex: 3},
	}

	fresh := FreshObservations(trace.Trace{CarriedPoints: 2}, observations)
	if len(fresh) != 2 || fresh[0].PointIndex != 2 || fresh[1].PointIndex != 3 {
		t.Fatalf("got %+v, want only point indexes 2 and 3", fresh)
	}

	all := FreshObservations(trace.Trace{}, observations)
	if len(all) != len(observations) {
		t.Fatalf("got %d observations, want all %d", len(all), len(observations))
	}
}
