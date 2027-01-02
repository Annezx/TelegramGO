package main

import (
	"bytes"
	_ "embed"
	"flag"
	"image/png"
	"log"
	"os"
	"strconv"
	"sync/atomic"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"github.com/Annezx/TelegramGO/internal/app"
	"github.com/Annezx/TelegramGO/internal/backend"
	"github.com/Annezx/TelegramGO/internal/backend/gotd"
	"github.com/Annezx/TelegramGO/internal/backend/mock"
	"github.com/Annezx/TelegramGO/internal/domain"
	"github.com/Annezx/TelegramGO/internal/mediax"
	"github.com/Annezx/TelegramGO/internal/storage"
	tgview "github.com/Annezx/TelegramGO/internal/ui"
)

//go:embed resources/icon.png
var appIconPNG []byte

const appVersion = "1.0.7"

// desktopWindowController bridges MyGo's native Window & App lifecycle with AccountManager's
// custom chrome buttons and system tray hide/restore/quit actions.
type desktopWindowController struct {
	win           *mygo.Window
	forceQuit     *atomic.Bool
	trayAvailable bool
}

var (
	_ app.WindowController     = (*desktopWindowController)(nil)
	_ app.TrayWindowController = (*desktopWindowController)(nil)
)

func (c *desktopWindowController) Minimize()       { c.win.Minimize() }
func (c *desktopWindowController) ToggleMaximize() { c.win.ToggleMaximize() }
func (c *desktopWindowController) Close()          { c.QuitApp() }

func (c *desktopWindowController) HideToTray() {
	if c.trayAvailable {
		c.win.Hide()
		return
	}
	c.win.Minimize()
}

func (c *desktopWindowController) RestoreFromTray() {
	if c.win.IsMinimized() {
		c.win.Restore()
	}
	c.win.Show()
	c.win.Focus()
}

func (c *desktopWindowController) QuitApp() {
	c.forceQuit.Store(true)
	mygo.App.Quit()
}

// buildTrayIconPNG downscales the embedded 1024x1024 app icon to a crisp <=64px PNG
// so Windows CreateIconFromResourceEx, macOS menu bar, and Linux trays render sharply.
func buildTrayIconPNG(src []byte, maxSide int) []byte {
	if len(src) == 0 || maxSide <= 0 {
		return src
	}
	img, err := png.Decode(bytes.NewReader(src))
	if err != nil {
		return src
	}
	scaled := mediax.DownscaleImage(img, maxSide)
	var out bytes.Buffer
	if err := png.Encode(&out, scaled); err != nil {
		return src
	}
	return out.Bytes()
}

func main() {
	mockFlag := flag.Bool("mock", false, "以多账号离线演示模式启动（无需 Telegram API 凭证）")
	realFlag := flag.Bool("real", false, "强制使用真实 gotd/td MTProto 协议连接")
	dataDirFlag := flag.String("data", "", "本地数据存储目录（默认位于软件目录下的 account_data 文件夹）")
	flag.Parse()

	dataDir := resolveDataDir(*dataDirFlag)

	reg, err := storage.OpenRegistry(dataDir)
	if err != nil {
		log.Fatalf("初始化存储注册表失败: %v", err)
	}

	// Load TELEGRAM_API_ID / TELEGRAM_API_HASH from environment if provided.
	envAPIID, _ := strconv.Atoi(os.Getenv("TELEGRAM_API_ID"))
	envAPIHash := os.Getenv("TELEGRAM_API_HASH")
	if envAPIID > 0 && envAPIHash != "" {
		_ = reg.Update(func(c *storage.GlobalConfig) {
			c.Credentials = domain.APICredentials{APIID: envAPIID, APIHash: envAPIHash}
		})
	}

	snap := reg.Snapshot()
	useMock := *mockFlag || (!*realFlag && !snap.Credentials.Valid() && len(snap.Accounts) == 0)

	var (
		factory backend.Factory
		seeds   []domain.AccountProfile
	)
	if useMock {
		factory = mock.NewFactory()
		seeds = mock.SeedAccounts()
	} else {
		factory = gotd.NewFactory()
	}

	mgr, err := app.NewAccountManager(app.ManagerOptions{
		Registry:     reg,
		Factory:      factory,
		SeedAccounts: seeds,
		MockMode:     useMock,
	})
	if err != nil {
		log.Fatalf("初始化 AccountManager 失败: %v", err)
	}
	defer mgr.Close()

	mygo.App.SetName("TelegramGO")
	mygo.App.SetVersion(appVersion)
	mygo.App.SetWindowStateStore(newFileWindowStateStore(reg.BaseDir()))
	// Single-instance lock ensures tg:// links opened from the browser or OS shell forward to the running window.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}

	mygo.Theme.SetSource(mygoThemeSource(mgr.State.ThemeMode.Peek()))

	handleIncomingLink := func(raw string) {
		mgr.RestoreFromTray()
		if mgr.OpenTGLink(raw) {
			mygo.App.Focus()
		}
	}
	mygo.App.OnOpenURL(handleIncomingLink)
	mygo.App.OnSecondInstance(func(args []string, _ string) {
		mgr.RestoreFromTray()
		for _, arg := range args {
			if domain.IsTGLink(arg) {
				handleIncomingLink(arg)
				return
			}
		}
		mygo.App.Focus()
	})

	var appReady atomic.Bool
	var pendingNotifClick string
	mygo.App.OnNotificationClick(func(id string) {
		if !appReady.Load() {
			pendingNotifClick = id
			return
		}
		mgr.HandleNotificationClick(id)
		mygo.App.Focus()
	})

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:             "TelegramGO",
			StateKey:          mainWindowStateKey,
			Width:             defaultWindowWidth,
			Height:            defaultWindowHeight,
			MinWidth:          minWindowWidth,
			MinHeight:         minWindowHeight,
			TitleBarStyle:     mygo.TitleBarHidden,
			TitleBarHeight:    58,
			HideWindowButtons: true,
			Vibrancy:          mygo.VibrancyGlass,
			CornerRadius:      14,
			BackgroundColor:   "light-dark(#EEF3F8, #0D1420)",
			Content:           ui.View(tgview.RootView(mgr)),
		})
		_ = win.SetIcon(appIconPNG)

		var forceQuit atomic.Bool
		winCtrl := &desktopWindowController{
			win:       win,
			forceQuit: &forceQuit,
		}

		// Initialize native OS system tray icon with left-click restore and right-click context menu.
		trayMenu := mygo.NewMenu([]*mygo.MenuItem{
			{
				Label: "打开 TelegramGO",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					winCtrl.RestoreFromTray()
				},
			},
			{
				Label: "设置",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					winCtrl.RestoreFromTray()
					mgr.State.ShowSettings.Set(true)
				},
			},
			mygo.Separator(),
			{
				Label: "退出 TelegramGO",
				Click: func(*mygo.MenuItem, *mygo.Window) {
					winCtrl.QuitApp()
				},
			},
		})
		tray, trayErr := mygo.NewTray(mygo.TrayOptions{
			ID:      "telegramgo-main",
			Icon:    buildTrayIconPNG(appIconPNG, 64),
			ToolTip: "TelegramGO",
			Menu:    trayMenu,
		})
		if trayErr != nil {
			log.Printf("初始化系统托盘失败: %v", trayErr)
		} else {
			winCtrl.trayAvailable = true
			tray.OnClick(func() {
				winCtrl.RestoreFromTray()
			})
			mygo.App.OnQuit(func() {
				tray.Destroy()
			})
		}

		notifSvc := newDesktopNotificationService(win)
		mygo.App.OnQuit(func() {
			notifSvc.Shutdown()
		})

		mgr.SetWindowController(winCtrl)
		mgr.SetNotificationService(notifSvc)
		mgr.SetWindowMaximized(win.IsMaximized())

		syncForeground := func() {
			fg := win.IsVisible() && !win.IsMinimized() && win.IsFocused()
			mgr.SetWindowForeground(fg)
			if fg {
				win.FlashFrame(false)
			}
		}
		syncForeground()

		win.OnFocus(func() {
			fg := win.IsVisible() && !win.IsMinimized()
			mgr.SetWindowForeground(fg)
			if fg {
				win.FlashFrame(false)
			}
		})
		win.OnBlur(func() { mgr.SetWindowForeground(false) })
		win.OnHide(func() { mgr.SetWindowForeground(false) })
		win.OnMinimize(func() { mgr.SetWindowForeground(false) })
		win.OnShow(syncForeground)
		win.OnMaximize(func() { mgr.SetWindowMaximized(true) })
		win.OnUnmaximize(func() { mgr.SetWindowMaximized(false) })
		win.OnRestore(func() {
			mgr.SetWindowMaximized(win.IsMaximized())
			syncForeground()
		})

		// Intercept OS window close (Alt+F4 / taskbar close) unless app is actively quitting.
		win.OnClose(func(e *mygo.CloseEvent) {
			if e.Quitting || forceQuit.Load() {
				return
			}
			e.PreventDefault()
			mgr.RequestCloseWindow()
		})

		mygo.App.OnActivate(func(hasVisibleWindows bool) {
			if !hasVisibleWindows {
				winCtrl.RestoreFromTray()
			}
		})

		// Sync runtime theme switches (auto / light / dark) with native window appearance.
		ui.Watch(mgr.State.ThemeMode.Get, func(mode, _ domain.ThemeMode) {
			mygo.Theme.SetSource(mygoThemeSource(mode))
		})

		mgr.Start()
		appReady.Store(true)
		if pendingNotifClick != "" {
			id := pendingNotifClick
			pendingNotifClick = ""
			mgr.HandleNotificationClick(id)
		}

		// Handle any tg:// or t.me/ link passed directly on command-line launch.
		for _, arg := range flag.Args() {
			if domain.IsTGLink(arg) {
				mgr.OpenTGLink(arg)
				break
			}
		}
	})

	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func mygoThemeSource(mode domain.ThemeMode) mygo.ThemeSource {
	switch mode {
	case domain.ThemeLight:
		return mygo.ThemeLight
	case domain.ThemeDark:
		return mygo.ThemeDark
	default:
		return mygo.ThemeSystem
	}
}
