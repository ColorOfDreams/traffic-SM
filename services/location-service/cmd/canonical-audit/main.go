package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"

	"github.com/ColorOfDreams/traffic-system/services/location-service/internal/location"
)

type auditResult struct {
	Received                   int            `json:"received"`
	Accepted                   int            `json:"accepted"`
	Rejected                   int            `json:"rejected"`
	Filtered                   int            `json:"filtered"`
	FilteredHorizontalAccuracy int            `json:"filtered_horizontal_accuracy"`
	MissingBearing             int            `json:"missing_bearing"`
	MissingBearingAccuracy     int            `json:"missing_bearing_accuracy"`
	MissingSpeed               int            `json:"missing_speed"`
	SpeedObservationCandidates int            `json:"speed_observation_candidates"`
	QualityFlags               map[string]int `json:"quality_flags"`
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintln(os.Stderr, "usage: canonical-audit <gps.csv> [gps-part.csv ...]")
		os.Exit(2)
	}
	result := auditResult{QualityFlags: make(map[string]int)}
	for _, path := range os.Args[1:] {
		file, err := os.Open(path)
		if err != nil {
			fail(err)
		}
		stats, inputError := location.ProcessCSV(bufio.NewReader(file), func(event location.CanonicalEvent) {
			result.Accepted++
			if event.Bearing == nil {
				result.MissingBearing++
			}
			if event.BearingAcc == nil {
				result.MissingBearingAccuracy++
			}
			if event.Speed == nil {
				result.MissingSpeed++
			}
			if event.SpeedObservationCandidate {
				result.SpeedObservationCandidates++
			}
			for _, flag := range event.QualityFlags {
				result.QualityFlags[flag]++
			}
		})
		_ = file.Close()
		if inputError != nil {
			fail(fmt.Errorf("%s: %s at row %d", path, inputError.Message, inputError.Row))
		}
		result.Received += stats.Received
		result.Rejected += stats.Rejected
		result.Filtered += stats.Filtered
		result.FilteredHorizontalAccuracy += stats.FilteredHorizontalAccuracy
	}
	if err := json.NewEncoder(os.Stdout).Encode(result); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
