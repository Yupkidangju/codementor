package main

import (
	"embed"
	"log"
	"os"

	"codementor/internal/app"
	"codementor/internal/gitremote"
	"codementor/internal/session"
	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	if os.Getenv(gitremote.EnvAskPassMode) == "1" {
		os.Exit(gitremote.RunAskPassClient(os.Args[1:]))
	}

	rt, err := app.Bootstrap()
	if err != nil {
		log.Fatalf("CodeMentor bootstrap failed: %v", err)
	}

	wailsApp := application.New(application.Options{
		Name:        "CodeMentor",
		Description: "Zero-Edit Workspace AI Advisor",
		Services: []application.Service{
			application.NewService(rt.WorkspaceService),
			application.NewService(rt.ConfigSecretService),
			application.NewService(rt.SearchService),
			application.NewService(rt.SkillService),
			application.NewService(rt.GitService),
			application.NewService(rt.ChatService),
			application.NewService(rt.HandoffService),
			application.NewService(rt.WindowService),
			application.NewService(rt.ExportService),
			application.NewService(rt.BrowserService),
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

	initWin := rt.InitialWindowPrefs()
	mainWin := wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "CodeMentor",
		Width:            initWin.Width,
		Height:           initWin.Height,
		MinWidth:         session.MinWindowWidth,
		MinHeight:        session.MinWindowHeight,
		AlwaysOnTop:      initWin.AlwaysOnTop,
		EnableFileDrop:   false,
		BackgroundColour: application.NewRGB(246, 247, 248),
		URL:              "/",
	})
	rt.AttachApp(wailsApp, mainWin)

	if err := wailsApp.Run(); err != nil {
		log.Fatal(err)
	}
}
