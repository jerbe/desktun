package main

import (
	"flag"
	"fmt"
	"io/fs"
	"log"
	"os"
	"slices"
	"sync/atomic"
	"time"

	"github.com/jerbe/desktun/frontend"
	"github.com/jerbe/desktun/internal/app"
	"github.com/jerbe/desktun/internal/branding"
	"github.com/jerbe/desktun/internal/model"
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

func main() {
	diagnostics := flag.Bool("diagnostics", false, "print diagnostic JSON without opening the GUI")
	version := flag.Bool("version", false, "print version")
	stopAndExit := flag.Bool("stop-and-exit", false, "disconnect and quit the running instance")
	flag.Parse()
	if *version {
		fmt.Println(model.Version)
		return
	}
	service, err := app.New(os.Getenv("DESKTUN_CONFIG_DIR"))
	if err != nil {
		log.Fatal(err)
	}
	if *diagnostics {
		fmt.Println(service.GetDiagnostics())
		service.Close()
		return
	}
	assets, err := fs.Sub(frontend.Assets, "dist")
	if err != nil {
		log.Fatal(err)
	}
	var window *application.WebviewWindow
	var quitting atomic.Bool
	var desktop *application.App
	desktop = application.New(application.Options{Name: branding.Name, Description: branding.Description, Icon: branding.PNG(256), Assets: application.AssetOptions{Handler: application.AssetFileServerFS(assets)}, Services: []application.Service{application.NewService(service)}, OnShutdown: func() { quitting.Store(true); service.Close() }, SingleInstance: &application.SingleInstanceOptions{UniqueID: instanceID(), OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
		if slices.Contains(data.Args, "--stop-and-exit") {
			quitting.Store(true)
			go desktop.Quit()
			return
		}
		if window != nil {
			window.Show()
			window.Focus()
		}
	}}})
	if *stopAndExit {
		service.Close()
		return
	}
	const (
		windowWidth  = 720
		windowHeight = 480
	)
	window = desktop.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:                  "DeskTun",
		Title:                 "DeskTun",
		Width:                 windowWidth,
		Height:                windowHeight,
		MinWidth:              windowWidth,
		MinHeight:             windowHeight,
		MaxWidth:              windowWidth,
		MaxHeight:             windowHeight,
		Frameless:             true,
		DisableResize:         true,
		MaximiseButtonState:   application.ButtonDisabled,
		FullscreenButtonState: application.ButtonDisabled,
		ZoomControlEnabled:    false,
		URL:                   "/",
		BackgroundColour:      application.NewRGB(242, 240, 235),
		Linux: application.LinuxWindow{
			WebviewGpuPolicy: application.WebviewGpuPolicyNever,
		},
	})
	window.RegisterHook(events.Common.WindowClosing, func(event *application.WindowEvent) {
		if quitting.Load() {
			return
		}
		event.Cancel()
		if service.GetSnapshot().Config.Settings.CloseBehavior == "hide" {
			window.Hide()
		} else {
			quitting.Store(true)
			go desktop.Quit()
		}
	})
	tray := desktop.SystemTray.New()
	tray.SetIcon(branding.PNG(64))
	tray.SetTooltip("DeskTun · 未连接")
	tray.OnClick(func() { window.Show(); window.Focus() })
	menu := desktop.NewMenu()
	menu.Add("显示 DeskTun").OnClick(func(*application.Context) { window.Show(); window.Focus() })
	menu.AddSeparator()
	menu.Add("断开连接").OnClick(func(*application.Context) { go service.Disconnect() })
	menu.Add("恢复网络设置").OnClick(func(*application.Context) { go service.Recover() })
	menu.AddSeparator()
	menu.Add("退出").OnClick(func(*application.Context) { quitting.Store(true); desktop.Quit() })
	tray.SetMenu(menu)
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		previous := ""
		for {
			select {
			case <-desktop.Context().Done():
				return
			case <-ticker.C:
				phase := service.GetSnapshot().Status.Phase
				if phase != previous {
					title := "DeskTun · 未连接"
					if phase == "connected" {
						title = "DeskTun · 已连接"
					}
					if phase == "recoveryRequired" {
						title = "DeskTun · 需要恢复网络"
					}
					tray.SetTooltip(title)
					previous = phase
				}
			}
		}
	}()
	if err = desktop.Run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
