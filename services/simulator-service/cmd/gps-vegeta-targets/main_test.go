package main

import "testing"

func TestCompleteDriverTraces(t *testing.T) {
	drivers := []driverTrace{
		{id: "short", points: make([]point, 2)},
		{id: "complete", points: make([]point, 4)},
	}

	result := completeDriverTraces(drivers, 3)
	if len(result) != 1 {
		t.Fatalf("expected one complete driver, got %d", len(result))
	}
	if result[0].id != "complete" || len(result[0].points) != 3 {
		t.Fatalf("unexpected complete trace: id=%q points=%d", result[0].id, len(result[0].points))
	}
}

func TestExpandDrivers(t *testing.T) {
	drivers := []driverTrace{
		{id: "a", points: []point{{recordedAtMS: 1}}},
		{id: "b", points: []point{{recordedAtMS: 2}}},
	}

	result := expandDrivers(drivers, 5)
	if len(result) != 5 {
		t.Fatalf("expected five virtual drivers, got %d", len(result))
	}

	seen := make(map[string]struct{}, len(result))
	for _, driver := range result {
		if _, exists := seen[driver.id]; exists {
			t.Fatalf("duplicate virtual driver ID %q", driver.id)
		}
		seen[driver.id] = struct{}{}
	}
	if result[0].points[0].recordedAtMS != 1 || result[1].points[0].recordedAtMS != 2 || result[2].points[0].recordedAtMS != 1 {
		t.Fatal("virtual drivers did not cycle through source traces")
	}
}
