package sim

import (
	"encoding/json"
	"net/http"
	"time"
)

const maxDrivers = 50000

// NewServer dựng API điều khiển simulator.
//
//	GET    /health
//	GET    /status
//	POST   /drivers      {"count": 200}
//	GET    /scenario     POST /scenario {...}
//	GET    /incidents    POST /incidents {lat,lng,radius_m,duration_s,speed_factor}
//	DELETE /incidents/{id}
func NewServer(world *World, now func() time.Time) http.Handler {
	if now == nil {
		now = time.Now
	}
	mux := http.NewServeMux()

	mux.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok", "service": "gps-simulator"})
	})

	mux.HandleFunc("GET /status", func(w http.ResponseWriter, _ *http.Request) {
		stats := &world.Stats
		writeJSON(w, http.StatusOK, map[string]any{
			"drivers":   world.DriverCount(),
			"scenario":  world.Scenario(),
			"incidents": world.Incidents(),
			"counters": map[string]int64{
				"generated":        stats.Generated.Load(),
				"sent":             stats.Sent.Load(),
				"send_failures":    stats.SendFailures.Load(),
				"backpressure":     stats.Backpressure.Load(),
				"fault_dropped":    stats.FaultDropped.Load(),
				"fault_duplicated": stats.FaultDup.Load(),
				"fault_late":       stats.FaultLate.Load(),
				"routes_ok":        stats.RoutesOK.Load(),
				"routes_failed":    stats.RoutesFailed.Load(),
			},
		})
	})

	mux.HandleFunc("POST /drivers", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Count *int `json:"count"`
		}
		if !decode(w, r, &body) {
			return
		}
		if body.Count == nil || *body.Count < 0 || *body.Count > maxDrivers {
			writeError(w, http.StatusBadRequest, "count must be from 0 to 50000")
			return
		}
		world.SetDrivers(*body.Count)
		writeJSON(w, http.StatusOK, map[string]int{"drivers": world.DriverCount()})
	})

	mux.HandleFunc("GET /scenario", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, world.Scenario())
	})

	mux.HandleFunc("POST /scenario", func(w http.ResponseWriter, r *http.Request) {
		// Chỉ ghi đè các trường có trong body.
		scenario := world.Scenario()
		if !decode(w, r, &scenario) {
			return
		}
		if err := world.SetScenario(scenario); err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusOK, world.Scenario())
	})

	mux.HandleFunc("GET /incidents", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, world.Incidents())
	})

	mux.HandleFunc("POST /incidents", func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Lat         float64 `json:"lat"`
			Lng         float64 `json:"lng"`
			RadiusM     float64 `json:"radius_m"`
			DurationS   float64 `json:"duration_s"`
			SpeedFactor float64 `json:"speed_factor"`
		}
		body.RadiusM, body.DurationS, body.SpeedFactor = 300, 300, 0.1
		if !decode(w, r, &body) {
			return
		}
		zone, err := world.AddIncident(
			Zone{Lat: body.Lat, Lng: body.Lng, RadiusM: body.RadiusM, SpeedFactor: body.SpeedFactor},
			time.Duration(body.DurationS*float64(time.Second)),
			now(),
		)
		if err != nil {
			writeError(w, http.StatusBadRequest, err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, zone)
	})

	mux.HandleFunc("DELETE /incidents/{id}", func(w http.ResponseWriter, r *http.Request) {
		if !world.RemoveIncident(r.PathValue("id")) {
			writeError(w, http.StatusNotFound, "incident not found")
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})

	return mux
}

func decode(w http.ResponseWriter, r *http.Request, target any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 1<<16)
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(target); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
