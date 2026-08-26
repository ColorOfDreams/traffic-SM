package replay

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type clientFunc func(*http.Request) (*http.Response, error)

func (function clientFunc) Do(request *http.Request) (*http.Response, error) {
	return function(request)
}

func TestLoadMergesHeaderlessPartAndDeduplicates(t *testing.T) {
	directory := t.TempDir()
	first := filepath.Join(directory, "fake_gps.csv")
	second := filepath.Join(directory, "fake_gps_part_2.csv")
	row := "1,00:04.400,10.778,106.701,10,-1,3,2,-1,5,-1,IN TRIP,bike,7/23/2026 8:00,0,0,,5,10"
	if err := os.WriteFile(first, []byte(strings.Join(Header, ",")+"\n"+row+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte(row+"\n"+strings.Replace(row, "00:04.400", "00:09.400", 1)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	start, _ := time.Parse(time.RFC3339, "2026-07-23T08:00:00+07:00")
	events, progress, err := load([]string{first, second}, start, start.Add(time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 2 || progress.SourceRows != 3 || progress.DuplicateRows != 1 || progress.OriginalDrivers != 1 {
		t.Fatalf("events=%d progress=%+v", len(events), progress)
	}
}

func TestRunShiftsOnlyTimeAndNamespacesDriver(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "fake_gps.csv")
	row := "7,00:04.400,10.778,106.701,10,-1,3,2,-1,5,-1,IN TRIP,bike,7/23/2026 8:00,123,55,r,5,10"
	if err := os.WriteFile(path, []byte(strings.Join(Header, ",")+"\n"+row+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	sourceStart, _ := time.Parse(time.RFC3339, "2026-07-23T08:00:04.4+07:00")
	now, _ := time.Parse(time.RFC3339, "2026-08-12T10:00:00Z")
	var body string
	client := clientFunc(func(request *http.Request) (*http.Response, error) {
		value, err := io.ReadAll(request.Body)
		if err != nil {
			t.Fatal(err)
		}
		body = string(value)
		return &http.Response{StatusCode: http.StatusAccepted, Body: io.NopCloser(strings.NewReader(`{"published":1}`))}, nil
	})
	progress, err := Run(context.Background(), Config{
		Paths: []string{path}, TargetURL: "http://location/locations", Client: client, Now: func() time.Time { return now },
	}, Options{RunID: "test", SourceStart: sourceStart, Duration: time.Second}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if progress.AcceptedRequests != 1 || progress.PublishedRows != 1 || progress.SentRows != 1 {
		t.Fatalf("progress=%+v", progress)
	}
	if !strings.Contains(body, "replay-test-7") || !strings.Contains(body, ",10.778,106.701,10,-1,3,2,-1,5,-1,IN TRIP,bike,") {
		t.Fatalf("unexpected replay body: %s", body)
	}
	if strings.Contains(body, ",7/23/2026 8:00,") {
		t.Fatalf("source time was not shifted: %s", body)
	}
}
