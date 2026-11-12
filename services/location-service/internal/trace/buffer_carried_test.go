package trace

import (
	"testing"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/gps"
)

func TestBufferMarksOverlapPointsAsCarried(t *testing.T) {
	buffer, err := NewBuffer(BufferConfig{
		MaxPoints: 4, MinPoints: 2, OverlapPoints: 2, MaxDuration: time.Hour,
	})
	if err != nil {
		t.Fatal(err)
	}

	base := time.Unix(1793062800, 0).UTC()
	var traces []*Trace
	for second := 0; second < 6; second++ {
		emitted, err := buffer.Add(gps.CanonicalEvent{
			DriverID:   "7",
			RecordedAt: base.Add(time.Duration(second) * time.Second),
		})
		if err != nil {
			t.Fatal(err)
		}
		if emitted != nil {
			traces = append(traces, emitted)
		}
	}

	if len(traces) != 2 {
		t.Fatalf("got %d traces, want 2", len(traces))
	}
	if traces[0].CarriedPoints != 0 {
		t.Fatalf("first trace carried = %d, want 0", traces[0].CarriedPoints)
	}
	if traces[1].CarriedPoints != 2 {
		t.Fatalf("second trace carried = %d, want the 2 overlap points", traces[1].CarriedPoints)
	}
	if !traces[1].Points[0].RecordedAt.Equal(traces[0].Points[2].RecordedAt) {
		t.Fatal("carried points must be the tail of the previous trace")
	}
}
