package socks

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"net"
	"strconv"
	"time"

	"github.com/jerbe/desktun/internal/model"
	"golang.org/x/net/proxy"
)

func Dialer(profile model.Profile) (proxy.ContextDialer, error) {
	var authentication *proxy.Auth
	if profile.Username != "" {
		authentication = &proxy.Auth{User: profile.Username, Password: profile.Password}
	}
	dialer, err := proxy.SOCKS5("tcp", profile.Address(), authentication, &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 15 * time.Second})
	if err != nil {
		return nil, err
	}
	return dialer.(proxy.ContextDialer), nil
}

func Test(ctx context.Context, profile model.Profile, target string) (model.ProxyResult, error) {
	if err := profile.Validate(); err != nil {
		return model.ProxyResult{}, err
	}
	dialer, err := Dialer(profile)
	if err != nil {
		return model.ProxyResult{}, err
	}
	started := time.Now()
	connection, err := dialer.DialContext(ctx, "tcp", target)
	if err != nil {
		return model.ProxyResult{}, errors.New("SOCKS5 连通性测试失败，请检查代理、认证及目标可达性")
	}
	connection.Close()
	latency := time.Since(started).Milliseconds()
	_, udpErr := UDPRelay(ctx, profile)
	return model.ProxyResult{OK: true, LatencyMS: latency, UDP: udpErr == nil, Message: "SOCKS5 TCP 连接成功"}, nil
}

func UDPRelay(ctx context.Context, profile model.Profile) (string, error) {
	connection, err := (&net.Dialer{Timeout: 5 * time.Second}).DialContext(ctx, "tcp", profile.Address())
	if err != nil {
		return "", err
	}
	defer connection.Close()
	deadline := time.Now().Add(5 * time.Second)
	if contextDeadline, present := ctx.Deadline(); present && contextDeadline.Before(deadline) {
		deadline = contextDeadline
	}
	connection.SetDeadline(deadline)
	methods := []byte{5, 1, 0}
	if profile.Username != "" {
		methods = []byte{5, 1, 2}
	}
	if _, err := connection.Write(methods); err != nil {
		return "", err
	}
	reply := make([]byte, 2)
	if _, err := io.ReadFull(connection, reply); err != nil || reply[0] != 5 {
		return "", errors.New("无效的 SOCKS5 响应")
	}
	if reply[1] == 2 && profile.Username != "" {
		auth := append([]byte{1, byte(len(profile.Username))}, []byte(profile.Username)...)
		auth = append(auth, byte(len(profile.Password)))
		auth = append(auth, []byte(profile.Password)...)
		if _, err := connection.Write(auth); err != nil {
			return "", err
		}
		if _, err := io.ReadFull(connection, reply); err != nil || reply[0] != 1 || reply[1] != 0 {
			return "", errors.New("认证失败")
		}
	} else if reply[1] != 0 || profile.Username != "" {
		return "", errors.New("代理拒绝认证方式")
	}
	if _, err := connection.Write([]byte{5, 3, 0, 1, 0, 0, 0, 0, 0, 0}); err != nil {
		return "", err
	}
	header := make([]byte, 4)
	if _, err := io.ReadFull(connection, header); err != nil || header[0] != 5 || header[1] != 0 {
		return "", errors.New("SOCKS5 UDP 未启用")
	}
	var address []byte
	switch header[3] {
	case 1:
		address = make([]byte, 4)
	case 4:
		address = make([]byte, 16)
	case 3:
		length := make([]byte, 1)
		if _, err := io.ReadFull(connection, length); err != nil {
			return "", err
		}
		address = make([]byte, int(length[0]))
	default:
		return "", errors.New("无效的 UDP relay")
	}
	if _, err := io.ReadFull(connection, address); err != nil {
		return "", err
	}
	portBytes := make([]byte, 2)
	if _, err := io.ReadFull(connection, portBytes); err != nil {
		return "", err
	}
	host := string(address)
	if header[3] != 3 {
		parsed := net.IP(address)
		host = parsed.String()
		if parsed.IsUnspecified() {
			host = profile.Host
		}
	}
	if binary.BigEndian.Uint16(portBytes) == 0 {
		return "", fmt.Errorf("UDP relay 端口无效")
	}
	return net.JoinHostPort(host, strconv.Itoa(int(binary.BigEndian.Uint16(portBytes)))), nil
}
