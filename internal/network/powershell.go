package network

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"runtime"
	"strings"
	"unicode/utf16"
)

const powerShellSetup = "$ErrorActionPreference='Stop';$ProgressPreference='SilentlyContinue';$WarningPreference='SilentlyContinue';[Console]::OutputEncoding=[Text.Encoding]::UTF8;"

// Requests come from the same internal scripts as the one-shot PowerShell calls.
// The payload is deserialized separately so its values are never parsed as script.
const powerShellWorker = powerShellSetup + `
[Console]::InputEncoding=[Text.UTF8Encoding]::new($false)
while ($null -ne ($line=[Console]::ReadLine())) {
    try {
        $request=ConvertFrom-Json -InputObject $line
        $p=$request.payload
        $output=& ([scriptblock]::Create($request.script)) | Out-String
        $reply=@{output=$output}
    } catch {
        $reply=@{error=$_.Exception.Message}
    }
    [Console]::WriteLine((ConvertTo-Json -InputObject $reply -Compress))
}
`

type powerShellContextKey struct{}

type powerShellSession struct {
	command *exec.Cmd
	stdin   io.WriteCloser
	stdout  io.ReadCloser
	request *json.Encoder
	reply   *json.Decoder
}

// WithPowerShellSession reuses a Windows PowerShell process for sequential calls.
// The process starts on demand and is released by the returned function.
func WithPowerShellSession(ctx context.Context) (context.Context, func()) {
	if runtime.GOOS != "windows" {
		return ctx, func() {}
	}
	session := &powerShellSession{}
	return context.WithValue(ctx, powerShellContextKey{}, session), session.close
}

func PowerShell(ctx context.Context, script string, payload any) (string, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return "", err
	}
	if session, ok := ctx.Value(powerShellContextKey{}).(*powerShellSession); ok {
		return session.run(ctx, script, data)
	}
	source := powerShellSetup + "$p=ConvertFrom-Json ([Text.Encoding]::UTF8.GetString([Convert]::FromBase64String('" + base64.StdEncoding.EncodeToString(data) + "')));" + script
	return Run(ctx, "powershell", powerShellArguments(source)...)
}

func powerShellArguments(source string) []string {
	encoded := utf16.Encode([]rune(source))
	buffer := make([]byte, len(encoded)*2)
	for index, value := range encoded {
		buffer[index*2] = byte(value)
		buffer[index*2+1] = byte(value >> 8)
	}
	return []string{"-NoLogo", "-NoProfile", "-NonInteractive", "-EncodedCommand", base64.StdEncoding.EncodeToString(buffer)}
}

func (session *powerShellSession) start(ctx context.Context) error {
	command, err := systemCommand(ctx, "powershell", powerShellArguments(powerShellWorker)...)
	if err != nil {
		return err
	}
	stdin, err := command.StdinPipe()
	if err != nil {
		return err
	}
	stdout, err := command.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return err
	}
	if err = command.Start(); err != nil {
		return err
	}
	session.command = command
	session.stdin = stdin
	session.stdout = stdout
	session.request = json.NewEncoder(stdin)
	session.reply = json.NewDecoder(stdout)
	return nil
}

func (session *powerShellSession) interrupt() {
	_ = session.command.Process.Kill()
	_ = session.stdin.Close()
	_ = session.stdout.Close()
}

func (session *powerShellSession) close() {
	if session.command != nil {
		session.interrupt()
		_ = session.command.Wait()
		*session = powerShellSession{}
	}
}

func (session *powerShellSession) run(ctx context.Context, script string, payload json.RawMessage) (string, error) {
	bounded, cancel := context.WithTimeout(ctx, systemCommandTimeout)
	defer cancel()
	if err := bounded.Err(); err != nil {
		return "", err
	}
	if session.command == nil {
		if err := session.start(context.WithoutCancel(ctx)); err != nil {
			return "", fmt.Errorf("启动 PowerShell 失败：%w", err)
		}
	}
	interrupted := make(chan struct{})
	stop := context.AfterFunc(bounded, func() {
		session.interrupt()
		close(interrupted)
	})
	var reply struct {
		Output string  `json:"output"`
		Error  *string `json:"error"`
	}
	err := session.request.Encode(struct {
		Script  string          `json:"script"`
		Payload json.RawMessage `json:"payload"`
	}{Script: script, Payload: payload})
	if err == nil {
		err = session.reply.Decode(&reply)
	}
	if !stop() {
		<-interrupted
		session.close()
		return "", bounded.Err()
	}
	if err != nil {
		session.close()
		return "", fmt.Errorf("读取 PowerShell 命令结果失败：%w", err)
	}
	if reply.Error != nil {
		return "", fmt.Errorf("PowerShell 执行失败：%s", *reply.Error)
	}
	return strings.TrimSpace(reply.Output), nil
}
