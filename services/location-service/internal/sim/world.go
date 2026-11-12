package sim

import (
	"context"
	"fmt"
	"math"
	"math/rand/v2"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/gps"
)

var vietnamZone = time.FixedZone("Asia/Ho_Chi_Minh", 7*60*60)

// Bounds giới hạn vùng sinh điểm đi/đến.
type Bounds struct {
	MinLng, MinLat, MaxLng, MaxLat float64
}

// Zone là vùng làm xe chạy chậm lại: incident (tạm thời) hoặc hotspot giờ cao điểm.
type Zone struct {
	ID          string    `json:"id"`
	Lat         float64   `json:"lat"`
	Lng         float64   `json:"lng"`
	RadiusM     float64   `json:"radius_m"`
	SpeedFactor float64   `json:"speed_factor"` // 0.1 = còn 10% tốc độ ở tâm vùng
	ExpiresAt   time.Time `json:"expires_at,omitempty"`
}

// Scenario là các tham số có thể đổi khi đang chạy.
type Scenario struct {
	BikeRatio     float64 `json:"bike_ratio"`
	RushHour      bool    `json:"rush_hour"`
	DropRate      float64 `json:"drop_rate"`      // xác suất mất một sự kiện
	DuplicateRate float64 `json:"duplicate_rate"` // xác suất gửi trùng
	LateRate      float64 `json:"late_rate"`      // xác suất trễ vài giây (đến sai thứ tự)
	LateMaxSecs   float64 `json:"late_max_secs"`
}

// Stats là các bộ đếm hoạt động.
type Stats struct {
	Generated     atomic.Int64
	Sent          atomic.Int64
	SendFailures  atomic.Int64
	Backpressure  atomic.Int64
	FaultDropped  atomic.Int64
	FaultDup      atomic.Int64
	FaultLate     atomic.Int64
	RoutesOK      atomic.Int64
	RoutesFailed  atomic.Int64
}

// Config là cấu hình tĩnh của world.
type Config struct {
	Bounds       Bounds
	Tick         time.Duration
	RouteWorkers int
	Seed         uint64
	Hotspots     []Zone // chỉ có hiệu lực khi Scenario.RushHour
}

type delayedEvent struct {
	due     time.Time
	payload gps.RequestPayload
}

type routeRequest struct {
	agent *Agent
	from  LatLng
	to    LatLng
}

// World giữ toàn bộ tài xế và đẩy sự kiện ra Out mỗi tick.
type World struct {
	config Config
	router Router
	out    chan<- []gps.RequestPayload
	Stats  Stats

	mu        sync.Mutex
	rng       *rand.Rand
	agents    map[string]*Agent
	nextID    int
	scenario  Scenario
	incidents map[string]Zone
	delayed   []delayedEvent
	incSeq    int

	routeQueue chan routeRequest
}

func NewWorld(config Config, router Router, out chan<- []gps.RequestPayload) (*World, error) {
	if router == nil || out == nil {
		return nil, fmt.Errorf("router and output channel are required")
	}
	if config.Tick <= 0 || config.RouteWorkers < 1 {
		return nil, fmt.Errorf("tick and route workers must be positive")
	}
	if config.Bounds.MinLng >= config.Bounds.MaxLng || config.Bounds.MinLat >= config.Bounds.MaxLat {
		return nil, fmt.Errorf("bounds are reversed or empty")
	}
	return &World{
		config:     config,
		router:     router,
		out:        out,
		rng:        rand.New(rand.NewPCG(config.Seed, config.Seed^0x9e3779b97f4a7c15)),
		agents:     make(map[string]*Agent),
		incidents:  make(map[string]Zone),
		scenario:   Scenario{BikeRatio: 0.7, LateMaxSecs: 15},
		routeQueue: make(chan routeRequest, 4096),
	}, nil
}

// Run chạy các worker lấy tuyến và vòng tick cho tới khi ctx bị hủy.
func (world *World) Run(ctx context.Context) {
	var wait sync.WaitGroup
	for range world.config.RouteWorkers {
		wait.Add(1)
		go func() {
			defer wait.Done()
			world.routeWorker(ctx)
		}()
	}

	ticker := time.NewTicker(world.config.Tick)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			wait.Wait()
			return
		case now := <-ticker.C:
			world.Tick(now)
		}
	}
}

func (world *World) routeWorker(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case request := <-world.routeQueue:
			routeCtx, cancel := context.WithTimeout(ctx, 15*time.Second)
			points, err := world.router.Route(routeCtx, request.from, request.to, request.agent.Profile)
			cancel()
			if err != nil || NewPolyline(points).Length() < 400 {
				world.Stats.RoutesFailed.Add(1)
				world.mu.Lock()
				request.agent.routing = false // thử lại ở tick sau với điểm đến khác
				world.mu.Unlock()
				continue
			}
			world.Stats.RoutesOK.Add(1)
			world.mu.Lock()
			request.agent.assign(NewPolyline(points))
			world.mu.Unlock()
		}
	}
}

// SetDrivers thêm hoặc bớt tài xế cho đủ n.
func (world *World) SetDrivers(count int) {
	world.mu.Lock()
	defer world.mu.Unlock()
	for len(world.agents) < count {
		world.nextID++
		id := strconv.Itoa(world.nextID)
		world.agents[id] = newAgent(id, world.rng, world.scenario.BikeRatio, world.randomPoint())
	}
	for len(world.agents) > count {
		delete(world.agents, strconv.Itoa(world.nextID))
		world.nextID--
	}
}

func (world *World) DriverCount() int {
	world.mu.Lock()
	defer world.mu.Unlock()
	return len(world.agents)
}

func (world *World) Scenario() Scenario {
	world.mu.Lock()
	defer world.mu.Unlock()
	return world.scenario
}

func (world *World) SetScenario(scenario Scenario) error {
	for name, value := range map[string]float64{
		"bike_ratio": scenario.BikeRatio, "drop_rate": scenario.DropRate,
		"duplicate_rate": scenario.DuplicateRate, "late_rate": scenario.LateRate,
	} {
		if value < 0 || value > 1 || math.IsNaN(value) {
			return fmt.Errorf("%s must be from 0 to 1", name)
		}
	}
	if scenario.LateMaxSecs < 0 || scenario.LateMaxSecs > 120 || math.IsNaN(scenario.LateMaxSecs) {
		return fmt.Errorf("late_max_secs must be from 0 to 120")
	}
	world.mu.Lock()
	world.scenario = scenario
	world.mu.Unlock()
	return nil
}

// AddIncident tạo vùng chậm trong duration. Trả về bản ghi đã lưu.
func (world *World) AddIncident(zone Zone, duration time.Duration, now time.Time) (Zone, error) {
	if zone.Lat < -90 || zone.Lat > 90 || zone.Lng < -180 || zone.Lng > 180 {
		return Zone{}, fmt.Errorf("incident coordinates are out of range")
	}
	if zone.RadiusM < 20 || zone.RadiusM > 5000 {
		return Zone{}, fmt.Errorf("radius_m must be from 20 to 5000")
	}
	if zone.SpeedFactor <= 0 || zone.SpeedFactor > 1 {
		return Zone{}, fmt.Errorf("speed_factor must be above 0 and at most 1")
	}
	if duration <= 0 || duration > 6*time.Hour {
		return Zone{}, fmt.Errorf("duration must be positive and at most 6h")
	}
	world.mu.Lock()
	defer world.mu.Unlock()
	world.incSeq++
	zone.ID = "inc-" + strconv.Itoa(world.incSeq)
	zone.ExpiresAt = now.Add(duration)
	world.incidents[zone.ID] = zone
	return zone, nil
}

func (world *World) RemoveIncident(id string) bool {
	world.mu.Lock()
	defer world.mu.Unlock()
	_, existed := world.incidents[id]
	delete(world.incidents, id)
	return existed
}

func (world *World) Incidents() []Zone {
	world.mu.Lock()
	defer world.mu.Unlock()
	zones := make([]Zone, 0, len(world.incidents))
	for _, zone := range world.incidents {
		zones = append(zones, zone)
	}
	sort.Slice(zones, func(i, j int) bool { return zones[i].ID < zones[j].ID })
	return zones
}

func (world *World) randomPoint() LatLng {
	bounds := world.config.Bounds
	return LatLng{
		Lat: bounds.MinLat + world.rng.Float64()*(bounds.MaxLat-bounds.MinLat),
		Lng: bounds.MinLng + world.rng.Float64()*(bounds.MaxLng-bounds.MinLng),
	}
}

// Tick tiến mọi tài xế một bước và đẩy các sự kiện ra Out.
func (world *World) Tick(now time.Time) {
	world.mu.Lock()
	for id, zone := range world.incidents {
		if now.After(zone.ExpiresAt) {
			delete(world.incidents, id)
		}
	}
	zones := make([]Zone, 0, len(world.incidents)+len(world.config.Hotspots))
	for _, zone := range world.incidents {
		zones = append(zones, zone)
	}
	if world.scenario.RushHour {
		zones = append(zones, world.config.Hotspots...)
	}

	dt := world.config.Tick.Seconds()
	events := make([]gps.RequestPayload, 0, len(world.agents))
	for _, agent := range world.agents {
		if agent.route == nil {
			if !agent.routing {
				agent.routing = true
				request := routeRequest{agent: agent, from: agent.pos, to: world.randomPoint()}
				select {
				case world.routeQueue <- request:
				default:
					agent.routing = false // hàng đợi đầy, tick sau thử lại
				}
			}
			continue
		}
		position, heading := agent.step(dt, zones, world.rng)
		events = append(events, agent.event(position, heading, now, dt, world.rng))
	}
	world.Stats.Generated.Add(int64(len(events)))
	events = world.applyFaults(events, now)
	world.mu.Unlock()

	if len(events) == 0 {
		return
	}
	select {
	case world.out <- events:
	default:
		world.Stats.Backpressure.Add(int64(len(events)))
	}
}

// applyFaults giả lập mất, trùng và trễ sự kiện. Gọi khi đã giữ world.mu.
func (world *World) applyFaults(events []gps.RequestPayload, now time.Time) []gps.RequestPayload {
	scenario := world.scenario
	result := events[:0:0]
	for _, event := range events {
		if scenario.DropRate > 0 && world.rng.Float64() < scenario.DropRate {
			world.Stats.FaultDropped.Add(1)
			continue
		}
		if scenario.LateRate > 0 && world.rng.Float64() < scenario.LateRate {
			delay := time.Duration((1 + world.rng.Float64()*math.Max(scenario.LateMaxSecs-1, 0)) * float64(time.Second))
			world.delayed = append(world.delayed, delayedEvent{due: now.Add(delay), payload: event})
			world.Stats.FaultLate.Add(1)
			continue
		}
		result = append(result, event)
		if scenario.DuplicateRate > 0 && world.rng.Float64() < scenario.DuplicateRate {
			result = append(result, event)
			world.Stats.FaultDup.Add(1)
		}
	}
	remaining := world.delayed[:0]
	for _, item := range world.delayed {
		if !item.due.After(now) {
			result = append(result, item.payload)
		} else {
			remaining = append(remaining, item)
		}
	}
	world.delayed = remaining
	return result
}
