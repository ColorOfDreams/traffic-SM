// Command matcher-compare so sánh matched rate và latency giữa GraphHopper
// và Tile38Matcher (internal/tile38match) trên cùng một file GPS CSV, dùng
// xây trace chẩn đoán có kích thước cấu hình độc lập. Đây là công cụ thử nghiệm cho việc so sánh, không
// phải một phần của pipeline production.
package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"math"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/graphhopper"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/tile38"
	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/tile38match"
)

func main() {
	inputPath := flag.String("input", "", "path to a GPS CSV file (location-service /locations format)")
	graphHopperURLs := flag.String("graphhopper-urls", "http://localhost:8989,http://localhost:8990", "comma-separated GraphHopper base URLs")
	graphHopperProfile := flag.String("graphhopper-profile", "traffic", "GraphHopper profile")
	gpsAccuracy := flag.Float64("gps-accuracy", 6, "GPS accuracy passed to GraphHopper /match")
	tile38Address := flag.String("tile38-address", "localhost:9851", "Tile38 TCP address")
	tile38Collections := flag.String("tile38-collections",
		"hanoi_graph_edges_vietnam_20260730_motorcycle_v1,hochiminh_graph_edges_vietnam_20260730_motorcycle_v1",
		"comma-separated Tile38 collections")
	graphVersion := flag.String("graph-version", "vietnam-20260730-motorcycle-v1", "expected graph version")
	tracePointCount := flag.Int("trace-points", 7, "points per diagnostic trace")
	traceOverlap := flag.Int("trace-overlap", 0, "already-published prefix points to skip in diagnostic traces")
	maxPointGap := flag.Duration("max-point-gap", 20*time.Second, "max gap between consecutive points before a trace resets")
	maxTraces := flag.Int("max-traces", 300, "stop after this many traces; 0 means no limit")
	concurrency := flag.Int("concurrency", 8, "concurrent traces in flight per matcher")
	timeout := flag.Duration("timeout", 5*time.Second, "per-call timeout for each matcher")
	driverFilter := flag.String("driver-id", "", "if set, only load this driver_id (for inspecting one scenario, e.g. a stationary/traffic-jam run)")
	verbose := flag.Bool("verbose", false, "print per-point traversal_key comparison instead of only aggregate stats")
	tile38LoadTestRate := flag.Int("tile38-load-test-rate", 0, "if >0, skip the trace comparison and instead fire NEARBY at Tile38 at this many points/sec to check server capacity")
	tile38LoadTestDuration := flag.Duration("tile38-load-test-duration", 30*time.Second, "duration of the Tile38 load test")
	tile38LoadTestConnections := flag.Int("tile38-load-test-connections", 32, "pooled Tile38 connections used by the load test")
	tile38LoadTestQueue := flag.Int("tile38-load-test-queue", 2000, "max in-flight backlog before the load test starts dropping requests (a saturation signal)")
	flag.Parse()

	if *inputPath == "" {
		fmt.Fprintln(os.Stderr, "missing required -input argument")
		os.Exit(2)
	}

	events, err := loadEventsByDriver(*inputPath, *driverFilter)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load CSV: %v\n", err)
		os.Exit(1)
	}

	if *tile38LoadTestRate > 0 {
		var allPoints []location.CanonicalEvent
		for _, driverPoints := range events {
			allPoints = append(allPoints, driverPoints...)
		}
		err := runTile38LoadTest(allPoints, *tile38Address, strings.Split(*tile38Collections, ","), *graphVersion,
			*tile38LoadTestRate, *tile38LoadTestDuration, *tile38LoadTestConnections, *tile38LoadTestQueue)
		if err != nil {
			fmt.Fprintf(os.Stderr, "tile38 load test: %v\n", err)
			os.Exit(1)
		}
		return
	}

	traces := buildTraces(events, *tracePointCount, *traceOverlap, *maxPointGap)
	if *maxTraces > 0 && len(traces) > *maxTraces {
		traces = traces[:*maxTraces]
	}
	fmt.Printf("drivers=%d traces=%d trace_points=%d trace_overlap=%d\n", len(events), len(traces), *tracePointCount, *traceOverlap)
	if len(traces) == 0 {
		return
	}

	graphHopperClient, err := graphhopper.NewClient(graphhopper.Config{
		BaseURLs: strings.Split(*graphHopperURLs, ","), Profile: *graphHopperProfile,
		GraphVersion: *graphVersion, GPSAccuracy: *gpsAccuracy, Timeout: *timeout,
	})
	if err != nil {
		fmt.Fprintf(os.Stderr, "create GraphHopper client: %v\n", err)
		os.Exit(1)
	}

	var tile38Clients []*tile38.Client
	defer func() {
		for _, client := range tile38Clients {
			client.Close()
		}
	}()
	var tile38ClientsMutex sync.Mutex

	ghResults, err := runMatcher(traces, func(int) (location.Matcher, error) {
		return graphHopperClient, nil
	}, *concurrency, *timeout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "run GraphHopper matcher: %v\n", err)
		os.Exit(1)
	}

	t38Results, err := runMatcher(traces, func(int) (location.Matcher, error) {
		client, dialErr := tile38.Dial(*tile38Address)
		if dialErr != nil {
			return nil, dialErr
		}
		tile38ClientsMutex.Lock()
		tile38Clients = append(tile38Clients, client)
		tile38ClientsMutex.Unlock()
		return tile38match.NewClient(tile38match.Config{
			Collections: strings.Split(*tile38Collections, ","), GraphVersion: *graphVersion,
			SearchLimit: 8, MinRadiusM: 15, MaxRadiusM: 60, RadiusMultiplier: 4,
		}, client)
	}, *concurrency, *timeout)
	if err != nil {
		fmt.Fprintf(os.Stderr, "run Tile38 matcher: %v\n", err)
		os.Exit(1)
	}

	if *verbose {
		printPerPoint(traces, ghResults, t38Results)
	}
	printReport("GraphHopper", summarize(ghResults))
	printReport("Tile38", summarize(t38Results))
	printAgreement(ghResults, t38Results)
}

// printPerPoint in traversal_key của từng điểm cho cả hai matcher, dùng để
// soi một kịch bản cụ thể (ví dụ một chuỗi điểm gần như đứng yên khi tắc
// đường): nếu Tile38 nhảy traversal_key giữa các điểm gần như không di
// chuyển, đó là bằng chứng match sai; nếu nó giữ nguyên một edge trong khi
// GraphHopper cũng vậy, đó là bằng chứng match đúng.
func printPerPoint(traces []location.Trace, ghResults, t38Results []traceResult) {
	fmt.Println("\n== Per-point traversal_key ==")
	for traceIndex, trace := range traces {
		gh := ghResults[traceIndex]
		t38 := t38Results[traceIndex]
		if gh.err != nil || t38.err != nil {
			continue
		}
		ghByPointIndex := make(map[int]location.MatchedObservation, len(gh.observations))
		for _, observation := range gh.observations {
			ghByPointIndex[observation.PointIndex] = observation
		}
		t38ByPointIndex := make(map[int]location.MatchedObservation, len(t38.observations))
		for _, observation := range t38.observations {
			t38ByPointIndex[observation.PointIndex] = observation
		}
		for pointIndex := trace.OverlapPoints; pointIndex < len(trace.Points); pointIndex++ {
			point := trace.Points[pointIndex]
			ghObservation, ghOK := ghByPointIndex[pointIndex]
			t38Observation, t38OK := t38ByPointIndex[pointIndex]
			fmt.Printf("driver=%s recorded_at=%s lat=%.7f lng=%.7f gh=%s t38=%s\n",
				trace.DriverID, point.RecordedAt.Format(time.RFC3339Nano), point.Latitude, point.Longitude,
				traversalKeyText(ghOK, ghObservation), traversalKeyText(t38OK, t38Observation))
		}
	}
}

func traversalKeyText(ok bool, observation location.MatchedObservation) string {
	if !ok || !observation.Matched || observation.TraversalKey == nil {
		return "unmatched"
	}
	return fmt.Sprintf("%d", *observation.TraversalKey)
}

// runTile38LoadTest bắn NEARBY vào Tile38 theo tốc độ cố định (open-loop, giống Vegeta) để kiểm
// tra server có theo kịp tải sản xuất thật hay không - khác với so sánh trace ở trên (chỉ đo
// latency 1 request, không mô phỏng nhiều điểm/giây liên tục). "dropped" là số request không kịp
// đưa vào hàng đợi vì backlog đã đầy - đây là tín hiệu quan trọng nhất: nếu >0, Tile38 không theo
// kịp tốc độ target, bất kể latency từng request trông có vẻ ổn.
func runTile38LoadTest(points []location.CanonicalEvent, tile38Address string, collections []string, graphVersion string, ratePerSecond int, duration time.Duration, connections int, queueSize int) error {
	if len(points) == 0 {
		return fmt.Errorf("no GPS points loaded for load test")
	}

	jobs := make(chan location.CanonicalEvent, queueSize)
	var latenciesMu sync.Mutex
	var latencies []time.Duration
	var sent, dispatched, dropped, errored int64

	var waitGroup sync.WaitGroup
	for workerIndex := 0; workerIndex < connections; workerIndex++ {
		client, err := tile38.Dial(tile38Address)
		if err != nil {
			return fmt.Errorf("dial tile38 connection %d: %w", workerIndex, err)
		}
		defer client.Close()
		matcher, err := tile38match.NewClient(tile38match.Config{
			Collections: collections, GraphVersion: graphVersion,
			SearchLimit: 8, MinRadiusM: 15, MaxRadiusM: 60, RadiusMultiplier: 4,
		}, client)
		if err != nil {
			return fmt.Errorf("create tile38 matcher %d: %w", workerIndex, err)
		}

		waitGroup.Add(1)
		go func(matcher location.Matcher) {
			defer waitGroup.Done()
			for point := range jobs {
				trace := location.Trace{DriverID: "load-test", Points: []location.CanonicalEvent{point}}
				startedAt := time.Now()
				_, err := matcher.Match(context.Background(), trace)
				elapsed := time.Since(startedAt)
				atomic.AddInt64(&dispatched, 1)
				if err != nil {
					atomic.AddInt64(&errored, 1)
					continue
				}
				latenciesMu.Lock()
				latencies = append(latencies, elapsed)
				latenciesMu.Unlock()
			}
		}(matcher)
	}

	ticker := time.NewTicker(time.Second / time.Duration(ratePerSecond))
	defer ticker.Stop()
	deadline := time.Now().Add(duration)
	for pointIndex := 0; time.Now().Before(deadline); pointIndex++ {
		<-ticker.C
		sent++
		select {
		case jobs <- points[pointIndex%len(points)]:
		default:
			dropped++
		}
	}
	close(jobs)
	waitGroup.Wait()

	sort.Slice(latencies, func(i, j int) bool { return latencies[i] < latencies[j] })
	fmt.Printf("\n== Tile38 load test ==\n")
	fmt.Printf("target_rate=%d/s duration=%s connections=%d queue_size=%d\n", ratePerSecond, duration, connections, queueSize)
	fmt.Printf("sent=%d dispatched=%d dropped_queue_full=%d errors=%d\n", sent, atomic.LoadInt64(&dispatched), dropped, atomic.LoadInt64(&errored))
	fmt.Printf("latency mean=%s p50=%s p95=%s p99=%s max=%s\n",
		mean(latencies), percentile(latencies, 0.50), percentile(latencies, 0.95), percentile(latencies, 0.99), maxDuration(latencies))
	if dropped > 0 {
		fmt.Printf("CANH BAO: %d request bi drop vi hang doi day - Tile38 khong theo kip toc do %d diem/giay\n", dropped, ratePerSecond)
	}
	return nil
}

func loadEventsByDriver(path string, driverFilter string) (map[string][]location.CanonicalEvent, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()

	events := make(map[string][]location.CanonicalEvent)
	_, inputErr := location.ProcessCSV(bufio.NewReader(file), func(event location.CanonicalEvent) {
		if driverFilter != "" && event.DriverID != driverFilter {
			return
		}
		events[event.DriverID] = append(events[event.DriverID], event)
	})
	if inputErr != nil {
		return nil, fmt.Errorf("%s: %s", inputErr.Code, inputErr.Message)
	}
	return events, nil
}

// buildTraces chỉ phục vụ CLI với trace kích thước cố định. Runtime dùng
// flush interval và deferred lookahead trong internal/location.Match.
func buildTraces(eventsByDriver map[string][]location.CanonicalEvent, tracePointCount, traceOverlap int, maxPointGap time.Duration) []location.Trace {
	drivers := make([]string, 0, len(eventsByDriver))
	for driverID := range eventsByDriver {
		drivers = append(drivers, driverID)
	}
	sort.Strings(drivers)

	var traces []location.Trace
	for _, driverID := range drivers {
		var buffer []location.CanonicalEvent
		overlapPoints := 0
		for _, event := range eventsByDriver[driverID] {
			if len(buffer) > 0 {
				last := buffer[len(buffer)-1]
				if !event.RecordedAt.After(last.RecordedAt) {
					continue
				}
				if event.RecordedAt.Sub(last.RecordedAt) > maxPointGap {
					buffer = nil
					overlapPoints = 0
				}
			}
			buffer = append(buffer, event)
			if len(buffer) < tracePointCount {
				continue
			}
			points := make([]location.CanonicalEvent, tracePointCount)
			copy(points, buffer[:tracePointCount])
			traces = append(traces, location.Trace{DriverID: driverID, Points: points, OverlapPoints: overlapPoints})
			buffer = []location.CanonicalEvent{points[len(points)-1]}
			overlapPoints = traceOverlap
		}
	}
	return traces
}

type traceResult struct {
	observations []location.MatchedObservation
	err          error
	latency      time.Duration
}

// runMatcher gửi mỗi trace qua một matcher độc lập theo pool goroutine cố
// định. Mỗi worker có matcher riêng (quan trọng với Tile38: tile38.Client
// không an toàn khi nhiều goroutine dùng chung một kết nối).
func runMatcher(traces []location.Trace, newMatcher func(workerIndex int) (location.Matcher, error), concurrency int, timeout time.Duration) ([]traceResult, error) {
	results := make([]traceResult, len(traces))
	indexes := make(chan int)
	var waitGroup sync.WaitGroup

	for worker := 0; worker < concurrency; worker++ {
		matcher, err := newMatcher(worker)
		if err != nil {
			return nil, fmt.Errorf("create matcher for worker %d: %w", worker, err)
		}
		waitGroup.Add(1)
		go func(matcher location.Matcher) {
			defer waitGroup.Done()
			for index := range indexes {
				ctx, cancel := context.WithTimeout(context.Background(), timeout)
				startedAt := time.Now()
				observations, err := matcher.Match(ctx, traces[index])
				elapsed := time.Since(startedAt)
				cancel()
				results[index] = traceResult{observations: observations, err: err, latency: elapsed}
			}
		}(matcher)
	}

	for index := range traces {
		indexes <- index
	}
	close(indexes)
	waitGroup.Wait()
	return results, nil
}

type matchStats struct {
	traceCount   int
	traceErrors  int
	firstError   error
	pointCount   int
	matchedCount int
	latencies    []time.Duration
}

func summarize(results []traceResult) matchStats {
	var stats matchStats
	stats.traceCount = len(results)
	for _, result := range results {
		if result.err != nil {
			stats.traceErrors++
			if stats.firstError == nil {
				stats.firstError = result.err
			}
			continue
		}
		stats.latencies = append(stats.latencies, result.latency)
		for _, observation := range result.observations {
			stats.pointCount++
			if observation.Matched {
				stats.matchedCount++
			}
		}
	}
	sort.Slice(stats.latencies, func(i, j int) bool { return stats.latencies[i] < stats.latencies[j] })
	return stats
}

func printReport(name string, stats matchStats) {
	matchedRate := 0.0
	if stats.pointCount > 0 {
		matchedRate = 100 * float64(stats.matchedCount) / float64(stats.pointCount)
	}
	fmt.Printf("\n== %s ==\n", name)
	fmt.Printf("traces=%d errors=%d points=%d matched=%d matched_rate=%.2f%%\n",
		stats.traceCount, stats.traceErrors, stats.pointCount, stats.matchedCount, matchedRate)
	if stats.firstError != nil {
		fmt.Printf("first_error=%v\n", stats.firstError)
	}
	fmt.Printf("latency mean=%s p50=%s p95=%s p99=%s max=%s\n",
		mean(stats.latencies), percentile(stats.latencies, 0.50), percentile(stats.latencies, 0.95),
		percentile(stats.latencies, 0.99), maxDuration(stats.latencies))
}

// printAgreement so sánh traversal_key theo point_index giữa hai kết quả của
// cùng một trace. Chỉ có ý nghĩa nếu cả hai matcher dùng chung graph_version,
// vì traversal_key được suy ra từ cùng một lần export GraphHopper.
func printAgreement(ghResults, t38Results []traceResult) {
	var bothMatched, sameTraversalKey, onlyGraphHopper, onlyTile38, neitherMatched int
	for index := range ghResults {
		gh := ghResults[index]
		t38 := t38Results[index]
		if gh.err != nil || t38.err != nil {
			continue
		}
		ghByPointIndex := make(map[int]location.MatchedObservation, len(gh.observations))
		for _, observation := range gh.observations {
			ghByPointIndex[observation.PointIndex] = observation
		}
		for _, t38Observation := range t38.observations {
			ghObservation, ok := ghByPointIndex[t38Observation.PointIndex]
			if !ok {
				continue
			}
			switch {
			case ghObservation.Matched && t38Observation.Matched:
				bothMatched++
				if ghObservation.TraversalKey != nil && t38Observation.TraversalKey != nil &&
					*ghObservation.TraversalKey == *t38Observation.TraversalKey {
					sameTraversalKey++
				}
			case ghObservation.Matched:
				onlyGraphHopper++
			case t38Observation.Matched:
				onlyTile38++
			default:
				neitherMatched++
			}
		}
	}
	agreementRate := 0.0
	if bothMatched > 0 {
		agreementRate = 100 * float64(sameTraversalKey) / float64(bothMatched)
	}
	fmt.Printf("\n== Agreement (per point, cùng graph_version) ==\n")
	fmt.Printf("both_matched=%d same_traversal_key=%d agreement_rate=%.2f%% only_graphhopper=%d only_tile38=%d neither=%d\n",
		bothMatched, sameTraversalKey, agreementRate, onlyGraphHopper, onlyTile38, neitherMatched)

	// Validate Tile38 bằng những điểm GraphHopper đã match (coi là đáng tin, vì GraphHopper hầu
	// như không match sai - chỉ match ít hơn). "wrong" là Tile38 match nhưng khác edge GraphHopper
	// chọn; "missed" là Tile38 báo unmatched trong khi GraphHopper đã match được.
	trusted := bothMatched + onlyGraphHopper
	wrong := bothMatched - sameTraversalKey
	correctRate, wrongRate, missedRate := 0.0, 0.0, 0.0
	if trusted > 0 {
		correctRate = 100 * float64(sameTraversalKey) / float64(trusted)
		wrongRate = 100 * float64(wrong) / float64(trusted)
		missedRate = 100 * float64(onlyGraphHopper) / float64(trusted)
	}
	fmt.Printf("\n== Validate Tile38 theo điểm GraphHopper đã match (ground truth) ==\n")
	fmt.Printf("trusted_points=%d correct=%d (%.2f%%) wrong_edge=%d (%.2f%%) missed=%d (%.2f%%)\n",
		trusted, sameTraversalKey, correctRate, wrong, wrongRate, onlyGraphHopper, missedRate)
}

func mean(values []time.Duration) time.Duration {
	if len(values) == 0 {
		return 0
	}
	var total time.Duration
	for _, value := range values {
		total += value
	}
	return total / time.Duration(len(values))
}

func percentile(sortedValues []time.Duration, fraction float64) time.Duration {
	if len(sortedValues) == 0 {
		return 0
	}
	index := int(math.Ceil(fraction*float64(len(sortedValues)))) - 1
	if index < 0 {
		index = 0
	}
	if index >= len(sortedValues) {
		index = len(sortedValues) - 1
	}
	return sortedValues[index]
}

func maxDuration(sortedValues []time.Duration) time.Duration {
	if len(sortedValues) == 0 {
		return 0
	}
	return sortedValues[len(sortedValues)-1]
}
