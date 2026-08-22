package location

import (
	"slices"
	"strings"
	"testing"
)

func float64Pointer(value float64) *float64 { return &value }

func TestProcessCSVFiltersHorizontalAccuracyAboveLimit(t *testing.T) {
	input := csvInput(
		"driver-accepted,04:10.0,21.0285,105.8542,90,1,19.999,8,1,5,2,IN TRIP,bike,8/10/2026 12:04,1723266240,10,,,",
		"driver-boundary,04:11.0,21.0285,105.8542,90,1,20,8,1,5,2,IN TRIP,bike,8/10/2026 12:04,1723266241,10,,,",
		"driver-filtered,04:12.0,21.0285,105.8542,90,1,20.001,8,1,5,2,IN TRIP,bike,8/10/2026 12:04,1723266242,10,,,",
	)
	var accepted []CanonicalEvent
	stats, inputError := ProcessCSV(strings.NewReader(input), func(event CanonicalEvent) {
		accepted = append(accepted, event)
	})
	if inputError != nil {
		t.Fatalf("ProcessCSV returned input error: %v", inputError)
	}
	if stats != (CSVStats{Received: 3, Filtered: 1, FilteredHorizontalAccuracy: 1}) || len(accepted) != 2 {
		t.Fatalf("stats=%+v accepted=%d", stats, len(accepted))
	}
	if !accepted[0].MatchingCandidate || !accepted[0].SpeedObservationCandidate {
		t.Fatalf("accurate point should be eligible for matching and congestion: %+v", accepted[0])
	}
	if !accepted[1].MatchingCandidate || accepted[1].SpeedObservationCandidate {
		t.Fatalf("horizontal_acc=20 should match but not enter congestion: %+v", accepted[1])
	}
}

func TestProcessCSVFiltersOfflineAndLowQualityRecords(t *testing.T) {
	input := csvInput(
		"driver-online,04:10.0,21.0285,105.8542,90,1,50,8,100,5,100,ONLINE,bike,8/10/2026 12:04,,10,,,",
		"driver-offline,04:11.0,21.0285,105.8542,90,1,10,8,1,5,2,OFFLINE,bike,8/10/2026 12:04,,10,,,",
		"driver-vertical-boundary,04:12.0,21.0285,105.8542,90,1,10,8,1,5,30,IN TRIP,bike,8/10/2026 12:04,,10,,,",
		"driver-vertical-filtered,04:13.0,21.0285,105.8542,90,1,10,8,1,5,30.001,IN TRIP,bike,8/10/2026 12:04,,10,,,",
		"driver-speed-accuracy-filtered,04:14.0,21.0285,105.8542,90,1,10,8,5.001,5,2,IN TRIP,bike,8/10/2026 12:04,,10,,,",
	)
	var accepted []CanonicalEvent
	stats, inputError := ProcessCSV(strings.NewReader(input), func(event CanonicalEvent) {
		accepted = append(accepted, event)
	})
	if inputError != nil || stats != (CSVStats{Received: 5, Filtered: 3}) || len(accepted) != 2 {
		t.Fatalf("inputError=%v stats=%+v accepted=%d", inputError, stats, len(accepted))
	}
	if accepted[0].Status != "ONLINE" || accepted[0].MatchingCandidate || !accepted[0].LifecycleControl || accepted[0].SpeedObservationCandidate {
		t.Fatalf("ONLINE should be retained only as a non-speed event: %+v", accepted[0])
	}
	if accepted[1].VerticalAcc == nil || *accepted[1].VerticalAcc != 30 || !accepted[1].SpeedObservationCandidate {
		t.Fatalf("vertical_acc=30 should remain eligible: %+v", accepted[1])
	}
}

func TestProcessCSVNormalizesNegativeOptionalAccuracyAndFiltersNegativeHorizontalAccuracy(t *testing.T) {
	input := csvInput(
		"driver-null-optional,04:10.0,21.0285,105.8542,90,1,10,8,-2,5,-3,IN TRIP,bike,8/10/2026 12:04,,10,,,",
		"driver-negative-horizontal,04:11.0,21.0285,105.8542,90,1,-2,8,1,5,2,IN TRIP,bike,8/10/2026 12:04,,10,,,",
	)
	var accepted []CanonicalEvent
	stats, inputError := ProcessCSV(strings.NewReader(input), func(event CanonicalEvent) {
		accepted = append(accepted, event)
	})
	if inputError != nil || stats != (CSVStats{Received: 2, Filtered: 1}) || len(accepted) != 1 {
		t.Fatalf("inputError=%v stats=%+v accepted=%d", inputError, stats, len(accepted))
	}
	if accepted[0].SpeedAcc != nil || accepted[0].VerticalAcc != nil || accepted[0].SpeedObservationCandidate {
		t.Fatalf("negative optional accuracy should become null: %+v", accepted[0])
	}
}

func TestProcessCSVNormalizesSentinelsToNullAndKeepsZeroSpeed(t *testing.T) {
	input := csvInput(
		"driver-missing,04:10.0,21.0285,105.8542,-1,-1,10,-1,-1,-1,-1,IN TRIP,car,8/10/2026 12:04,,10,,-1,-1",
		"driver-stopped,04:11.0,21.0285,105.8542,90,1,10,0,1,5,2,IN TRIP,bike,8/10/2026 12:04,,10,,,",
	)
	var accepted []CanonicalEvent
	stats, inputError := ProcessCSV(strings.NewReader(input), func(event CanonicalEvent) {
		accepted = append(accepted, event)
	})
	if inputError != nil || stats != (CSVStats{Received: 2}) || len(accepted) != 2 {
		t.Fatalf("inputError=%v stats=%+v accepted=%d", inputError, stats, len(accepted))
	}
	missing := accepted[0]
	if missing.Bearing != nil || missing.BearingAcc != nil || missing.Speed != nil ||
		missing.SpeedAcc != nil || missing.TimeDelta != nil || missing.VerticalAcc != nil ||
		missing.DeltaTime != nil || missing.Distance != nil || missing.SpeedObservationCandidate {
		t.Fatalf("sentinels were not normalized: %+v", missing)
	}
	stopped := accepted[1]
	if stopped.Speed == nil || *stopped.Speed != 0 || !stopped.SpeedObservationCandidate {
		t.Fatalf("zero speed was not preserved: %+v", stopped)
	}
}

func TestProcessCSVNormalizesInvalidSpeedToNull(t *testing.T) {
	input := csvInput(
		"driver-1,04:10.0,21.0285,105.8542,90,1,10,34,1,5,2,IN TRIP,car,8/10/2026 12:04,,10,,,",
		"driver-2,04:11.0,21.0285,105.8542,90,1,10,-5,1,5,2,IN TRIP,car,8/10/2026 12:04,,10,,,",
		"driver-3,04:12.0,21.0285,105.8542,90,1,10,broken,1,5,2,IN TRIP,car,8/10/2026 12:04,,10,,,",
	)
	var accepted []CanonicalEvent
	stats, inputError := ProcessCSV(strings.NewReader(input), func(event CanonicalEvent) {
		accepted = append(accepted, event)
	})
	if inputError != nil || stats != (CSVStats{Received: 3}) || len(accepted) != 3 {
		t.Fatalf("inputError=%v stats=%+v", inputError, stats)
	}
	for _, event := range accepted {
		if event.Speed != nil || event.SpeedObservationCandidate ||
			!slices.Contains(event.QualityFlags, "invalid_speed") {
			t.Fatalf("unexpected event: %+v", event)
		}
	}
}

func TestProcessCSVAppliesSpeedAndAccuracyBoundaries(t *testing.T) {
	input := csvInput(
		"driver-valid,04:10.0,21.0285,105.8542,90,1,19.999,33.33333333333333,5,5,2,IN TRIP,car,8/10/2026 12:04,,10,,,",
		"driver-fast,04:11.0,21.0285,105.8542,90,1,10,33.34,1,5,2,IN TRIP,car,8/10/2026 12:04,,10,,,",
		"driver-inaccurate-speed,04:12.0,21.0285,105.8542,90,1,10,10,5.001,5,2,IN TRIP,car,8/10/2026 12:04,,10,,,",
		"driver-missing-speed-acc,04:13.0,21.0285,105.8542,90,1,10,10,-1,5,2,IN TRIP,car,8/10/2026 12:04,,10,,,",
	)
	var accepted []CanonicalEvent
	stats, inputError := ProcessCSV(strings.NewReader(input), func(event CanonicalEvent) {
		accepted = append(accepted, event)
	})
	if inputError != nil || stats != (CSVStats{Received: 4, Filtered: 1}) || len(accepted) != 3 {
		t.Fatalf("inputError=%v stats=%+v accepted=%d", inputError, stats, len(accepted))
	}
	if accepted[0].Speed == nil || !accepted[0].SpeedObservationCandidate {
		t.Fatalf("120km/h boundary should be a congestion candidate: %+v", accepted[0])
	}
	if accepted[1].Speed != nil || accepted[1].SpeedObservationCandidate ||
		!slices.Contains(accepted[1].QualityFlags, "invalid_speed") {
		t.Fatalf("speed above 120km/h should be null: %+v", accepted[1])
	}
	if accepted[2].SpeedAcc != nil || accepted[2].SpeedObservationCandidate {
		t.Fatalf("missing speed accuracy should exclude congestion: %+v", accepted[2])
	}
}

func TestProcessCSVNormalizesVehicleAliasesAndFiltersUnknownVehicle(t *testing.T) {
	input := csvInput(
		"driver-missing,04:10.0,21.0285,105.8542,90,1,10,8,1,5,2,IN TRIP,,8/10/2026 12:04,,10,,,",
		"driver-truck,04:11.0,21.0285,105.8542,90,1,10,8,1,5,2,IN TRIP,truck,8/10/2026 12:04,,10,,,",
		"driver-bus,04:12.0,21.0285,105.8542,90,1,10,8,1,5,2,IN TRIP,bus,8/10/2026 12:04,,10,,,",
		"driver-motor,04:13.0,21.0285,105.8542,90,1,10,8,1,5,2,IN TRIP,motorcycle,8/10/2026 12:04,,10,,,",
		"driver-unknown,04:14.0,21.0285,105.8542,90,1,10,8,1,5,2,IN TRIP,spaceship,8/10/2026 12:04,,10,,,",
	)
	var accepted []CanonicalEvent
	stats, inputError := ProcessCSV(strings.NewReader(input), func(event CanonicalEvent) {
		accepted = append(accepted, event)
	})
	if inputError != nil || stats != (CSVStats{Received: 5, Rejected: 1, Filtered: 1}) || len(accepted) != 3 {
		t.Fatalf("inputError=%v stats=%+v accepted=%d", inputError, stats, len(accepted))
	}
	for index, want := range []string{"car", "car", "bike"} {
		if accepted[index].VehicleType == nil || *accepted[index].VehicleType != want {
			t.Fatalf("event %d vehicle_type=%v, want %q", index, accepted[index].VehicleType, want)
		}
	}
}

func TestParseRecordedAtAcceptsSameOrNextMinute(t *testing.T) {
	tests := []struct {
		name, dateTime, traceTimestamp, want string
	}{
		{name: "same minute", dateTime: "8/10/2026 12:04", traceTimestamp: "04:10.5", want: "2026-08-10T05:04:10.5Z"},
		{name: "next minute", dateTime: "8/10/2026 12:04", traceTimestamp: "05:00.0", want: "2026-08-10T05:05:00Z"},
		{name: "hour rollover", dateTime: "8/10/2026 12:59", traceTimestamp: "00:00.1", want: "2026-08-10T06:00:00.1Z"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, err := parseRecordedAt(test.dateTime, test.traceTimestamp)
			if err != nil || got.Format("2006-01-02T15:04:05.999Z07:00") != test.want {
				t.Fatalf("got=%s err=%v, want=%s", got, err, test.want)
			}
		})
	}
	if _, err := parseRecordedAt("8/10/2026 12:04", "06:00.0"); err == nil {
		t.Fatal("expected a two-minute mismatch to be rejected")
	}
}

func TestProcessCSVSkipsMalformedRowAndContinues(t *testing.T) {
	input := csvInput(
		"broken,row",
		"driver-1,04:10.0,21.0285,105.8542,90,1,10,8,1,5,2,IN TRIP,partner,8/10/2026 12:04,,10,,,",
	)
	accepted := 0
	stats, inputError := ProcessCSV(strings.NewReader(input), func(CanonicalEvent) { accepted++ })
	if inputError != nil || stats != (CSVStats{Received: 2, Rejected: 1}) || accepted != 1 {
		t.Fatalf("inputError=%v stats=%+v accepted=%d", inputError, stats, accepted)
	}
}

func TestProcessCSVWithDecisionsExplainsAcceptedFilteredAndRejectedRows(t *testing.T) {
	input := csvInput(
		"driver-ok,04:10.0,21.0285,105.8542,90,1,10,8,1,5,2,IN TRIP,bike,8/10/2026 12:04,,10,,,",
		"driver-filtered,04:11.0,21.0285,105.8542,90,1,25,8,1,5,2,IN TRIP,bike,8/10/2026 12:04,,10,,,",
		"broken,row",
	)
	var decisions []CSVDecision
	stats, inputError := ProcessCSVWithDecisions(
		strings.NewReader(input),
		func(CanonicalEvent) {},
		func(decision CSVDecision) { decisions = append(decisions, decision) },
	)
	if inputError != nil || stats != (CSVStats{Received: 3, Rejected: 1, Filtered: 1, FilteredHorizontalAccuracy: 1}) {
		t.Fatalf("inputError=%v stats=%+v", inputError, stats)
	}
	if len(decisions) != 3 || decisions[0].Decision != "accepted" || decisions[0].Row != 2 ||
		decisions[1].Decision != "filtered" || decisions[1].Reason != "horizontal_accuracy_above_20m" ||
		decisions[2].Decision != "rejected" || decisions[2].Event != nil {
		t.Fatalf("unexpected decisions: %#v", decisions)
	}
}

func TestProcessCSVAcceptsHeaderlessFakeGPSPart(t *testing.T) {
	row := "driver-1,04:10.0,21.0285,105.8542,90,1,10,8,1,5,2,IN TRIP,car_sharing,8/10/2026 12:04,,10,,,"
	accepted := 0
	stats, inputError := ProcessCSV(strings.NewReader(row), func(CanonicalEvent) { accepted++ })
	if inputError != nil || stats != (CSVStats{Received: 1}) || accepted != 1 {
		t.Fatalf("inputError=%v stats=%+v accepted=%d", inputError, stats, accepted)
	}
}

func csvInput(rows ...string) string {
	return strings.Join(append([]string{strings.Join(csvColumns, ",")}, rows...), "\n")
}
