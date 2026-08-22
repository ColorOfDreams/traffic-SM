package location

import (
	"fmt"
	"net/http"
	"strings"
)

type prometheusMetric struct {
	name       string
	help       string
	metricType string
	value      any
}

func writePrometheusMetrics(responseWriter http.ResponseWriter, snapshot PerformanceSnapshot) {
	responseWriter.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	_, _ = responseWriter.Write([]byte(prometheusMetrics(snapshot)))
}

func prometheusMetrics(snapshot PerformanceSnapshot) string {
	metrics := []prometheusMetric{
		{name: "traffic_uptime_seconds", help: "Location service process uptime in seconds.", metricType: "gauge", value: float64(snapshot.UptimeMS) / 1000},
		{name: "traffic_api_requests_total", help: "Location ingestion requests received.", metricType: "counter", value: snapshot.API.Requests},
		{name: "traffic_api_gps_received_total", help: "GPS rows received by ingestion.", metricType: "counter", value: snapshot.API.Received},
		{name: "traffic_api_gps_published_total", help: "GPS events published to the raw Kafka topic.", metricType: "counter", value: snapshot.API.Published},
		{name: "traffic_api_gps_rejected_total", help: "GPS rows rejected by ingestion.", metricType: "counter", value: snapshot.API.Rejected},
		{name: "traffic_api_gps_filtered_total", help: "GPS rows filtered before Kafka.", metricType: "counter", value: snapshot.API.Filtered},
		{name: "traffic_api_kafka_publish_failed_total", help: "Raw Kafka publish failures.", metricType: "counter", value: snapshot.API.PublishFailed},
		{name: "traffic_api_latency_average_milliseconds", help: "Average ingestion request latency.", metricType: "gauge", value: snapshot.API.Latency.AverageMS},
		{name: "traffic_api_latency_max_milliseconds", help: "Maximum ingestion request latency.", metricType: "gauge", value: snapshot.API.Latency.MaxMS},
		{name: "traffic_match_raw_consumed_total", help: "Raw Kafka records consumed by map matching.", metricType: "counter", value: snapshot.Match.RawConsumed},
		{name: "traffic_match_raw_committed_total", help: "Raw Kafka records committed by map matching.", metricType: "counter", value: snapshot.Match.RawCommitted},
		{name: "traffic_match_buffered_drivers", help: "Drivers currently buffered before map matching.", metricType: "gauge", value: snapshot.Match.BufferedDrivers},
		{name: "traffic_match_buffered_points", help: "GPS points currently buffered before map matching.", metricType: "gauge", value: snapshot.Match.BufferedPoints},
		{name: "traffic_match_observations_total", help: "Matched observations published to Kafka.", metricType: "counter", value: snapshot.Match.Observations},
		{name: "traffic_match_matched_total", help: "Observations matched to the road graph.", metricType: "counter", value: snapshot.Match.Matched},
		{name: "traffic_match_unmatched_total", help: "Observations not matched to the road graph.", metricType: "counter", value: snapshot.Match.Unmatched},
		{name: "traffic_match_requests_failed_total", help: "GraphHopper matching request failures.", metricType: "counter", value: snapshot.Match.RequestsFailed},
		{name: "traffic_match_kafka_publish_failed_total", help: "Matched Kafka publish failures.", metricType: "counter", value: snapshot.Match.PublishFailed},
		{name: "traffic_match_latency_average_milliseconds", help: "Average GraphHopper matching latency.", metricType: "gauge", value: snapshot.Match.Latency.AverageMS},
		{name: "traffic_match_latency_max_milliseconds", help: "Maximum GraphHopper matching latency.", metricType: "gauge", value: snapshot.Match.Latency.MaxMS},
		{name: "traffic_congestion_consumed_total", help: "Matched observations consumed by congestion.", metricType: "counter", value: snapshot.Congestion.Consumed},
		{name: "traffic_congestion_used_total", help: "Matched observations accepted by congestion.", metricType: "counter", value: snapshot.Congestion.Used},
		{name: "traffic_congestion_flushes_total", help: "Congestion window flush attempts.", metricType: "counter", value: snapshot.Congestion.Flushes},
		{name: "traffic_congestion_flush_failed_total", help: "Congestion window flush failures.", metricType: "counter", value: snapshot.Congestion.FlushFailed},
		{name: "traffic_congestion_tile38_updates_total", help: "Traffic edge updates written to Tile38.", metricType: "counter", value: snapshot.Congestion.Tile38Updates},
		{name: "traffic_congestion_tile38_failed_total", help: "Traffic edge updates rejected by Tile38.", metricType: "counter", value: snapshot.Congestion.Tile38Failed},
		{name: "traffic_congestion_flush_latency_average_milliseconds", help: "Average congestion flush latency.", metricType: "gauge", value: snapshot.Congestion.FlushLatency.AverageMS},
		{name: "traffic_congestion_tile38_latency_average_milliseconds", help: "Average Tile38 update latency.", metricType: "gauge", value: snapshot.Congestion.Tile38Latency.AverageMS},
	}

	var output strings.Builder
	for _, metric := range metrics {
		fmt.Fprintf(&output, "# HELP %s %s\n", metric.name, metric.help)
		fmt.Fprintf(&output, "# TYPE %s %s\n", metric.name, metric.metricType)
		fmt.Fprintf(&output, "%s %v\n", metric.name, metric.value)
	}
	return output.String()
}
