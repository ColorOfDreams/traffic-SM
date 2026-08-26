package location

import (
	"strings"
	"testing"
)

func TestPrometheusMetricsExposePipelineCounters(t *testing.T) {
	snapshot := PerformanceSnapshot{
		UptimeMS:   12_500,
		API:        APIMetricsSnapshot{Received: 42, Published: 40},
		Match:      MatchMetricsSnapshot{RawConsumed: 35, Observations: 30, BufferedPoints: 3},
		Congestion: CongestionMetricsSnapshot{Consumed: 28, Tile38Updates: 9},
	}

	output := prometheusMetrics(snapshot)
	wanted := []string{
		"traffic_uptime_seconds 12.5",
		"traffic_api_gps_received_total 42",
		"traffic_api_gps_published_total 40",
		"traffic_match_raw_consumed_total 35",
		"traffic_match_buffered_points 3",
		"traffic_match_observations_total 30",
		"traffic_congestion_consumed_total 28",
		"traffic_congestion_tile38_updates_total 9",
	}
	for _, value := range wanted {
		if !strings.Contains(output, value+"\n") {
			t.Fatalf("metrics output does not contain %q:\n%s", value, output)
		}
	}
}
