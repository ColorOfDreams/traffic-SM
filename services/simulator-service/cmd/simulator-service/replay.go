package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/ColorOfDreams/traffic-system/services/simulator-service/internal/replay"
)

const (
	minReplayDuration = 15 * time.Second
	maxReplayDuration = 5 * time.Minute
)

type replayRequest struct {
	SourceStart     string `json:"source_start"`
	DurationSeconds int    `json:"duration_seconds"`
}

type replaySnapshot struct {
	ID              string          `json:"id"`
	Status          string          `json:"status"`
	Phase           string          `json:"phase"`
	SourceStart     time.Time       `json:"source_start"`
	DurationSeconds int             `json:"duration_seconds"`
	StartedAt       time.Time       `json:"started_at"`
	FinishedAt      *time.Time      `json:"finished_at,omitempty"`
	Progress        replay.Progress `json:"progress"`
	Error           string          `json:"error,omitempty"`
}

func (c *controller) startReplay(w http.ResponseWriter, request *http.Request) {
	if len(c.replayConfig.Paths) == 0 {
		writeError(w, http.StatusServiceUnavailable, "replay sources are not configured")
		return
	}
	var input replayRequest
	decoder := json.NewDecoder(http.MaxBytesReader(w, request.Body, 16*1024))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&input); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON body: "+err.Error())
		return
	}
	if err := decoder.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "request body must contain exactly one JSON object")
		return
	}
	sourceStart, err := time.Parse(time.RFC3339, strings.TrimSpace(input.SourceStart))
	if err != nil {
		writeError(w, http.StatusBadRequest, "source_start must use RFC3339 with timezone")
		return
	}
	duration := time.Duration(input.DurationSeconds) * time.Second
	if duration < minReplayDuration || duration > maxReplayDuration {
		writeError(w, http.StatusBadRequest, "duration_seconds must be from 15 to 300")
		return
	}

	c.mu.Lock()
	if c.current.Status == "running" || c.replayCurrent.Status == "running" {
		c.mu.Unlock()
		writeError(w, http.StatusConflict, "a performance or replay run is already active")
		return
	}
	startedAt := c.now().UTC()
	runID := "replay-" + startedAt.Format("20060102-150405.000000000")
	runContext, cancel := context.WithCancel(context.Background())
	c.replayCurrent = replaySnapshot{
		ID: runID, Status: "running", Phase: "loading_sources", SourceStart: sourceStart,
		DurationSeconds: input.DurationSeconds, StartedAt: startedAt,
	}
	c.replayCancel = cancel
	snapshot := c.replayCurrent
	c.mu.Unlock()

	go c.executeReplay(runContext, replay.Options{RunID: runID, SourceStart: sourceStart, Duration: duration})
	writeJSON(w, http.StatusAccepted, snapshot)
}

func (c *controller) executeReplay(ctx context.Context, options replay.Options) {
	progress, err := replay.Run(ctx, c.replayConfig, options, func(progress replay.Progress) {
		c.mu.Lock()
		defer c.mu.Unlock()
		if c.replayCurrent.ID == options.RunID && c.replayCurrent.Status == "running" {
			c.replayCurrent.Phase = "replaying_1x"
			c.replayCurrent.Progress = progress
		}
	})
	finishedAt := c.now().UTC()
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.replayCurrent.ID != options.RunID {
		return
	}
	c.replayCurrent.Progress = progress
	c.replayCurrent.FinishedAt = &finishedAt
	c.replayCancel = nil
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		c.replayCurrent.Status = "stopped"
		c.replayCurrent.Phase = "stopped"
	case err != nil:
		c.replayCurrent.Status = "failed"
		c.replayCurrent.Phase = "failed"
		c.replayCurrent.Error = err.Error()
	default:
		c.replayCurrent.Status = "completed"
		c.replayCurrent.Phase = "completed"
	}
}

func (c *controller) getCurrentReplay(w http.ResponseWriter, _ *http.Request) {
	c.mu.RLock()
	snapshot := c.replayCurrent
	c.mu.RUnlock()
	if snapshot.ID == "" {
		writeError(w, http.StatusNotFound, "no replay has been started")
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

func (c *controller) stopCurrentReplay(w http.ResponseWriter, _ *http.Request) {
	c.mu.Lock()
	if c.replayCurrent.Status != "running" || c.replayCancel == nil {
		c.mu.Unlock()
		writeError(w, http.StatusConflict, "there is no active replay")
		return
	}
	cancel := c.replayCancel
	snapshot := c.replayCurrent
	c.mu.Unlock()
	cancel()
	writeJSON(w, http.StatusAccepted, snapshot)
}

func (snapshot replaySnapshot) String() string {
	return fmt.Sprintf("%s %s", snapshot.ID, snapshot.Status)
}
