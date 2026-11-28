package main

import (
	"embed"
	"log"

	"codementor/internal/app"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	rt, err := app.Bootstrap()
	if err != nil {
		log.Fatalf("CodeMentor bootstrap failed: %v", err)
	}

	wailsApp := application.New(application.Options{
		Name:        "CodeMentor",
		Description: "Read-Only Local Workspace AI Advisor",
		Services: []application.Service{
			application.NewService(rt.WorkspaceService),
			application.NewService(rt.ConfigSecretService),
			application.NewService(rt.ChatService),
			application.NewService(rt.HandoffService),
			application.NewService(rt.WindowService),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		OnShutdown: func() {
			rt.Shutdown()
		},
	})

	mainWin := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "CodeMentor",
		Width:            420,
		Height:           680,
		MinWidth:         360,
		MinHeight:        540,
		AlwaysOnTop:      rt.InitialAlwaysOnTop(),
		EnableFileDrop:   true,
		BackgroundColour: application.NewRGB(246, 247, 248),
		URL:              "/",
	})
	rt.AttachApp(wailsApp, mainWin)

	if err := wailsApp.Run(); err != nil {
		log.Fatal(err)
	}
}
