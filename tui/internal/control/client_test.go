package control

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/wzy-777/Clash-cli/tui/internal/coreclient"
)

func TestClientCorrelatesOutOfOrderResponses(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	client := NewClient(clientConn, "")
	defer client.Close()
	defer serverConn.Close()

	go func() {
		requests := make([]Request, 2)
		for index := range requests {
			payload, err := ReadFrame(serverConn)
			if err != nil {
				t.Errorf("read request: %v", err)
				return
			}
			if err := json.Unmarshal(payload, &requests[index]); err != nil {
				t.Errorf("decode request: %v", err)
				return
			}
		}
		for index := len(requests) - 1; index >= 0; index-- {
			result, err := json.Marshal(map[string]string{"method": requests[index].Method})
			if err != nil {
				t.Errorf("encode result: %v", err)
				return
			}
			payload, err := json.Marshal(Response{ID: requests[index].ID, Result: result})
			if err != nil {
				t.Errorf("encode response: %v", err)
				return
			}
			if err := WriteFrame(serverConn, payload); err != nil {
				t.Errorf("write response: %v", err)
				return
			}
		}
	}()

	type callResult struct {
		want, got string
		err       error
	}
	results := make(chan callResult, 2)
	for _, method := range []string{"test.one", "test.two"} {
		go func(method string) {
			var result struct {
				Method string `json:"method"`
			}
			err := client.Call(method, map[string]string{"call": method}, &result)
			results <- callResult{want: method, got: result.Method, err: err}
		}(method)
	}
	for index := 0; index < 2; index++ {
		select {
		case result := <-results:
			if result.err != nil {
				t.Fatal(result.err)
			}
			if result.got != result.want {
				t.Fatalf("%s received the result of %s", result.want, result.got)
			}
		case <-time.After(2 * time.Second):
			t.Fatal("timed out waiting for correlated responses")
		}
	}
}

func TestClientReceivesEventBatches(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	client := NewClient(clientConn, "")
	defer client.Close()
	defer serverConn.Close()

	go func() {
		payload, err := ReadFrame(serverConn)
		if err != nil {
			t.Errorf("read request: %v", err)
			return
		}
		var request Request
		if err := json.Unmarshal(payload, &request); err != nil {
			t.Errorf("decode request: %v", err)
			return
		}
		batch, err := json.Marshal(EventBatch{
			Method: EventMethod,
			Arguments: []coreclient.Event{{
				Type: "log",
				Data: json.RawMessage(`{"LogLevel":"info","Payload":"hello"}`),
			}},
		})
		if err != nil {
			t.Errorf("encode batch: %v", err)
			return
		}
		if err := WriteFrame(serverConn, batch); err != nil {
			t.Errorf("write batch: %v", err)
			return
		}
		response, err := json.Marshal(Response{ID: request.ID, Result: json.RawMessage(`{"ok":true}`)})
		if err != nil {
			t.Errorf("encode response: %v", err)
			return
		}
		if err := WriteFrame(serverConn, response); err != nil {
			t.Errorf("write response: %v", err)
		}
	}()

	var result struct {
		OK bool `json:"ok"`
	}
	if err := client.Call(MethodDaemonPing, nil, &result); err != nil {
		t.Fatal(err)
	}
	if !result.OK {
		t.Fatal("response result was not decoded")
	}
	select {
	case event := <-client.Events():
		if event.Type != "log" {
			t.Fatalf("event type = %q", event.Type)
		}
	case <-time.After(time.Second):
		t.Fatal("event batch was not delivered")
	}
}

func TestClientRejectsCanceledContextBeforeWriting(t *testing.T) {
	serverConn, clientConn := net.Pipe()
	defer serverConn.Close()
	client := NewClient(clientConn, "")
	defer client.Close()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := client.CallContext(ctx, MethodDaemonPing, nil, nil); !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
}
