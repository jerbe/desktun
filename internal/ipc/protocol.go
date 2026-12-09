package ipc

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net"
	"sync"
	"time"
)

const Version = 1

type Request struct {
	Version int             `json:"version"`
	Token   string          `json:"token"`
	Method  string          `json:"method"`
	Payload json.RawMessage `json:"payload,omitempty"`
}
type Response struct {
	Version int             `json:"version"`
	Data    json.RawMessage `json:"data,omitempty"`
	Error   string          `json:"error,omitempty"`
}
type Handler func(context.Context, string, json.RawMessage) (any, error)

type Client struct{ Session, Owner, Token string }

func (client *Client) Call(ctx context.Context, method string, payload, result any) error {
	connection, err := Dial(ctx, client.Session, client.Owner)
	if err != nil {
		return err
	}
	defer connection.Close()
	return client.exchange(ctx, connection, method, payload, result)
}

func (client *Client) exchange(ctx context.Context, connection net.Conn, method string, payload, result any) error {
	stopCancellation := context.AfterFunc(ctx, func() { _ = connection.Close() })
	defer stopCancellation()
	deadline := time.Now().Add(12 * time.Second)
	if method == "recover" {
		deadline = time.Now().Add(75 * time.Second)
	}
	if bounded, present := ctx.Deadline(); present && bounded.Before(deadline) {
		deadline = bounded
	}
	connection.SetDeadline(deadline)
	data, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	if err = json.NewEncoder(connection).Encode(Request{Version: Version, Token: client.Token, Method: method, Payload: data}); err != nil {
		return err
	}
	var response Response
	if err = json.NewDecoder(io.LimitReader(connection, 2<<20)).Decode(&response); err != nil {
		return err
	}
	if response.Version != Version {
		return errors.New("权限助手协议版本不匹配")
	}
	if response.Error != "" {
		return errors.New(response.Error)
	}
	if result != nil {
		return json.Unmarshal(response.Data, result)
	}
	return nil
}

func Serve(ctx context.Context, listener net.Listener, token string, handler Handler) error {
	go func() { <-ctx.Done(); listener.Close() }()
	var workers sync.WaitGroup
	defer workers.Wait()
	semaphore := make(chan struct{}, 8)
	for {
		connection, err := listener.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			return err
		}
		select {
		case semaphore <- struct{}{}:
		default:
			connection.Close()
			continue
		}
		workers.Add(1)
		go func() {
			defer workers.Done()
			defer func() { <-semaphore }()
			defer connection.Close()
			connection.SetDeadline(time.Now().Add(15 * time.Second))
			var request Request
			response := Response{Version: Version}
			if err := json.NewDecoder(io.LimitReader(connection, 64<<10)).Decode(&request); err != nil {
				return
			}
			if request.Version != Version || subtle.ConstantTimeCompare([]byte(request.Token), []byte(token)) != 1 {
				return
			}
			if request.Method == "recover" {
				connection.SetDeadline(time.Now().Add(75 * time.Second))
			}
			result, err := handler(ctx, request.Method, request.Payload)
			if err != nil {
				response.Error = err.Error()
			} else {
				response.Data, _ = json.Marshal(result)
			}
			_ = json.NewEncoder(connection).Encode(response)
		}()
	}
}
