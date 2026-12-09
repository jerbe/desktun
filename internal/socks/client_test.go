package socks_test

import (
	"context"
	"github.com/jerbe/desktun/internal/socks"
	"github.com/jerbe/desktun/internal/testutil"
	"io"
	"net"
	"testing"
	"time"
)

func TestAuthenticatedProxyAndUDPUnavailable(testingContext *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		testingContext.Fatal(err)
	}
	defer listener.Close()
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go func() { defer connection.Close(); io.Copy(connection, connection) }()
		}
	}()
	profile := testutil.Proxy(testingContext, "alice", "very-secret")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	result, err := socks.Test(ctx, profile, listener.Addr().String())
	if err != nil || !result.OK || result.UDP {
		testingContext.Fatalf("result=%+v error=%v", result, err)
	}
	profile.Password = "incorrect"
	if _, err = socks.Test(ctx, profile, listener.Addr().String()); err == nil {
		testingContext.Fatal("incorrect credentials accepted")
	}
}

func TestCancelledDial(testingContext *testing.T) {
	profile := testutil.Proxy(testingContext, "", "")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := socks.Test(ctx, profile, "127.0.0.1:1"); err == nil {
		testingContext.Fatal("cancelled dial succeeded")
	}
}
