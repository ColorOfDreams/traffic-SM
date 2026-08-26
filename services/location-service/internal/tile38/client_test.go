package tile38

import (
	"bufio"
	"fmt"
	"io"
	"net"
	"reflect"
	"strconv"
	"testing"
)

func TestDoBatchPipelinesCommandsAndReadsOrderedResponses(t *testing.T) {
	clientConnection, serverConnection := net.Pipe()
	client := &Client{
		connection: clientConnection,
		reader:     bufio.NewReader(clientConnection),
		writer:     bufio.NewWriter(clientConnection),
	}
	defer client.Close()

	serverError := make(chan error, 1)
	go func() {
		defer serverConnection.Close()
		reader := bufio.NewReader(serverConnection)
		first, err := readTestCommand(reader)
		if err != nil {
			serverError <- err
			return
		}
		second, err := readTestCommand(reader)
		if err != nil {
			serverError <- err
			return
		}
		if !reflect.DeepEqual(first, []string{"GET", "edges", "edge-1", "WITHFIELDS"}) ||
			!reflect.DeepEqual(second, []string{"GET", "edges", "edge-2", "WITHFIELDS"}) {
			serverError <- fmt.Errorf("unexpected commands: %#v %#v", first, second)
			return
		}
		for _, response := range []string{`{"ok":true,"fields":{"traffic_status":"FREE"}}`, `{"ok":true,"fields":{"traffic_status":"SLOW"}}`} {
			if _, err := fmt.Fprintf(serverConnection, "$%d\r\n%s\r\n", len(response), response); err != nil {
				serverError <- err
				return
			}
		}
		serverError <- nil
	}()

	responses, err := client.DoBatch([][]string{
		{"GET", "edges", "edge-1", "WITHFIELDS"},
		{"GET", "edges", "edge-2", "WITHFIELDS"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-serverError; err != nil {
		t.Fatal(err)
	}
	if len(responses) != 2 || responses[0] == responses[1] {
		t.Fatalf("unexpected responses: %#v", responses)
	}
}

func readTestCommand(reader *bufio.Reader) ([]string, error) {
	prefix, err := reader.ReadByte()
	if err != nil || prefix != '*' {
		return nil, fmt.Errorf("invalid command prefix %q: %w", prefix, err)
	}
	countText, err := readLine(reader)
	if err != nil {
		return nil, err
	}
	count, err := strconv.Atoi(countText)
	if err != nil {
		return nil, err
	}
	arguments := make([]string, count)
	for index := range arguments {
		prefix, err := reader.ReadByte()
		if err != nil || prefix != '$' {
			return nil, fmt.Errorf("invalid argument prefix %q: %w", prefix, err)
		}
		lengthText, err := readLine(reader)
		if err != nil {
			return nil, err
		}
		length, err := strconv.Atoi(lengthText)
		if err != nil {
			return nil, err
		}
		payload := make([]byte, length+2)
		if _, err := io.ReadFull(reader, payload); err != nil {
			return nil, err
		}
		arguments[index] = string(payload[:length])
	}
	return arguments, nil
}
