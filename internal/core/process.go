package core

import (
	"bufio"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"sync"
	"time"

	"github.com/jerbe/desktun/internal/logbook"
	"github.com/jerbe/desktun/internal/model"
	"github.com/jerbe/desktun/internal/secure"
)

type Process struct {
	command    *exec.Cmd
	done       chan struct{}
	mutex      sync.Mutex
	failure    error
	configPath string
}

func Start(directory, stateDirectory, device, outbound string, profile model.Profile, settings model.Settings, book *logbook.Book) (*Process, error) {
	if err := Verify(directory, true); err != nil {
		return nil, err
	}
	payload := map[string]any{"device": "tun://" + device, "proxy": profile.ProxyURL(), "mtu": settings.MTU, "loglevel": "info", "interface": outbound, "udp-timeout": "60s"}
	data, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	file, err := os.CreateTemp(stateDirectory, "core-*.json")
	if err != nil {
		return nil, err
	}
	path := file.Name()
	if err = file.Chmod(0600); err == nil {
		_, err = file.Write(data)
	}
	closeErr := file.Close()
	if err == nil {
		err = closeErr
	}
	if err == nil {
		err = secure.UserOnly(path)
	}
	if err != nil {
		os.Remove(path)
		return nil, err
	}
	command, release, err := coreCommand(directory, path)
	if err != nil {
		os.Remove(path)
		return nil, err
	}
	command.Dir = directory
	configureProcess(command)
	stdout, err := command.StdoutPipe()
	if err != nil {
		release()
		os.Remove(path)
		return nil, err
	}
	command.Stderr = command.Stdout
	process := &Process{command: command, done: make(chan struct{}), configPath: path}
	scanned := make(chan struct{})
	go func() {
		defer close(scanned)
		defer stdout.Close()
		scanner := bufio.NewScanner(stdout)
		scanner.Buffer(make([]byte, 4096), 1<<20)
		for scanner.Scan() {
			book.Add("info", "核心：%s", scanner.Text())
		}
	}()
	started := make(chan error, 1)
	go func() {
		unlock := lockParentThread()
		defer unlock()
		defer release()
		if startError := command.Start(); startError != nil {
			stdout.Close()
			started <- startError
			return
		}
		started <- nil
		<-scanned
		failure := command.Wait()
		process.mutex.Lock()
		process.failure = failure
		process.mutex.Unlock()
		os.Remove(path)
		close(process.done)
	}()
	if err = <-started; err != nil {
		os.Remove(path)
		return nil, err
	}
	return process, nil
}

func (process *Process) Done() <-chan struct{} { return process.done }
func (process *Process) Error() error {
	process.mutex.Lock()
	defer process.mutex.Unlock()
	if process.failure == nil {
		return errors.New("核心已退出")
	}
	return errors.New("tun2socks 核心异常退出")
}
func (process *Process) ConfigLoaded() { _ = os.Remove(process.configPath) }
func (process *Process) Stop() {
	if process == nil {
		return
	}
	select {
	case <-process.done:
		return
	default:
	}
	killProcess(process.command)
	select {
	case <-process.done:
	case <-time.After(5 * time.Second):
	}
	_ = os.Remove(process.configPath)
}
