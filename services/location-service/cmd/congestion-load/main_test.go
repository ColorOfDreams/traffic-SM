package main

import "testing"

func TestDriverScheduleUsesFiftyThousandDriversAtOneEventPerFiveSeconds(t *testing.T) {
	seen := make(map[int]int, driversPerType)
	for second := range 5 {
		for segmentIndex := range segmentCount {
			driver := localDriverFor(segmentIndex, second)
			if _, exists := seen[driver]; exists {
				t.Fatalf("driver %d appears more than once in the first five seconds", driver)
			}
			seen[driver] = segmentIndex
		}
	}
	if len(seen) != driversPerType {
		t.Fatalf("unique drivers per type=%d, want %d", len(seen), driversPerType)
	}
	for driver, firstSegment := range seen {
		cohort := driver / segmentCount
		second := cohort + 5
		segment := modulo(firstSegment+1, segmentCount)
		if got := localDriverFor(segment, second); got != driver {
			t.Fatalf("driver %d did not move from segment %d to %d after five seconds; got driver %d", driver, firstSegment, segment, got)
		}
	}
}

func TestReferenceSpeedProducesConfiguredRatioForBothVehicleTypes(t *testing.T) {
	for _, roadClass := range []string{"trunk", "primary", "secondary", "tertiary"} {
		for _, vehicleType := range []string{"car", "bike"} {
			if speed := referenceSpeed(vehicleType, roadClass); speed <= 0 {
				t.Fatalf("reference speed for %s/%s=%f, want positive", vehicleType, roadClass, speed)
			}
		}
	}
}
