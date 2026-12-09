package ipc

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"testing"
	"time"
)

func TestCancelledRPCCannotWaitForTransportDeadline(testingContext *testing.T) {
	connection, server := net.Pipe()
	defer connection.Close()
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	client := &Client{Token: "test-token"}
	done := make(chan error, 1)
	go func() { done <- client.exchange(ctx, connection, "start", nil, nil) }()
	server.SetReadDeadline(time.Now().Add(time.Second))
	var request Request
	if err := json.NewDecoder(server).Decode(&request); err != nil {
		testingContext.Fatal(err)
	}
	cancel()
	select {
	case err := <-done:
		if err == nil {
			testingContext.Fatal("cancelled request succeeded")
		}
	case <-time.After(time.Second):
		testingContext.Fatal("cancellation waited for the 12-second transport deadline")
	}
}

func TestAuthenticatedIPCAndDeniedToken(testingContext *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		testingContext.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = Serve(ctx, listener, "expected-token", func(_ context.Context, method string, _ json.RawMessage) (any, error) { return method, nil })
	}()
	for _, token := range []string{"incorrect", "expected-token"} {
		connection, err := net.Dial("tcp", listener.Addr().String())
		if err != nil {
			testingContext.Fatal(err)
		}
		connection.SetDeadline(time.Now().Add(time.Second))
		_ = json.NewEncoder(connection).Encode(Request{Version: Version, Token: token, Method: "ping"})
		data, err := io.ReadAll(connection)
		connection.Close()
		if token == "incorrect" && len(data) != 0 {
			testingContext.Fatal("unauthenticated response")
		}
		if token == "expected-token" {
			var response Response
			if err != nil {
				testingContext.Fatal(err)
			}
			if err = json.Unmarshal(data, &response); err != nil || string(response.Data) != `"ping"` {
				testingContext.Fatalf("%s %v", data, err)
			}
		}
	}
	cancel()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		testingContext.Fatal("server did not shut down")
	}
}
