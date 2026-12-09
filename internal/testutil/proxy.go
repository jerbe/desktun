package testutil

import (
	"encoding/binary"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/jerbe/desktun/internal/model"
)

func Proxy(testingContext testing.TB, username, password string) model.Profile {
	testingContext.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		testingContext.Fatal(err)
	}
	testingContext.Cleanup(func() { listener.Close() })
	go func() {
		for {
			connection, err := listener.Accept()
			if err != nil {
				return
			}
			go serve(connection, username, password)
		}
	}()
	host, port, _ := net.SplitHostPort(listener.Addr().String())
	number, _ := strconv.Atoi(port)
	return model.Profile{ID: model.NewID(), Name: "test", Host: host, Port: number, Username: username, Password: password, UpstreamBound: true, UpstreamBypass: []string{}}
}

func serve(connection net.Conn, username, password string) {
	defer connection.Close()
	connection.SetDeadline(time.Now().Add(10 * time.Second))
	header := make([]byte, 2)
	if _, err := io.ReadFull(connection, header); err != nil || header[0] != 5 {
		return
	}
	methods := make([]byte, int(header[1]))
	if _, err := io.ReadFull(connection, methods); err != nil {
		return
	}
	method := byte(0)
	if username != "" {
		method = 2
	}
	found := false
	for _, candidate := range methods {
		if candidate == method {
			found = true
		}
	}
	if !found {
		connection.Write([]byte{5, 255})
		return
	}
	connection.Write([]byte{5, method})
	if method == 2 {
		if _, err := io.ReadFull(connection, header); err != nil {
			return
		}
		user := make([]byte, int(header[1]))
		if _, err := io.ReadFull(connection, user); err != nil {
			return
		}
		length := make([]byte, 1)
		if _, err := io.ReadFull(connection, length); err != nil {
			return
		}
		secret := make([]byte, int(length[0]))
		if _, err := io.ReadFull(connection, secret); err != nil {
			return
		}
		if string(user) != username || string(secret) != password {
			connection.Write([]byte{1, 1})
			return
		}
		connection.Write([]byte{1, 0})
	}
	request := make([]byte, 4)
	if _, err := io.ReadFull(connection, request); err != nil {
		return
	}
	if request[1] != 1 {
		connection.Write([]byte{5, 7, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	length := 4
	switch request[3] {
	case 4:
		length = 16
	case 3:
		size := make([]byte, 1)
		if _, err := io.ReadFull(connection, size); err != nil {
			return
		}
		length = int(size[0])
	}
	address := make([]byte, length)
	if _, err := io.ReadFull(connection, address); err != nil {
		return
	}
	port := make([]byte, 2)
	if _, err := io.ReadFull(connection, port); err != nil {
		return
	}
	host := string(address)
	if request[3] != 3 {
		host = net.IP(address).String()
	}
	remote, err := net.DialTimeout("tcp", net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(port)))), 5*time.Second)
	if err != nil {
		connection.Write([]byte{5, 5, 0, 1, 0, 0, 0, 0, 0, 0})
		return
	}
	defer remote.Close()
	connection.Write([]byte{5, 0, 0, 1, 127, 0, 0, 1, 0, 0})
	done := make(chan struct{})
	go func() { io.Copy(remote, connection); close(done) }()
	io.Copy(connection, remote)
	connection.Close()
	<-done
}
