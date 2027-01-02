package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"log"
	"log/slog"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync/atomic"
	"time"

	wintoast "git.sr.ht/~jackmordaunt/go-toast/v2/wintoast"
	"github.com/wailsapp/wails/v3/pkg/application"
	wailsevents "github.com/wailsapp/wails/v3/pkg/events"
	"golang.org/x/sys/windows/registry"

	"ilgampan/internal/board"
	"ilgampan/internal/db"
	"ilgampan/internal/events"
)

// runDesktop starts the board server and opens it in its own WebView2 window,
// with a system tray icon, single-instance focus handoff, and Windows toast
// notifications when an agent posts a review.
func runDesktop(opts options, dataDir string) error {
	var mainWin atomic.Pointer[application.WebviewWindow]
	var quitting atomic.Bool
	var lastNavMs atomic.Int64

	navHistory := func(dir int) {
		now := time.Now().UnixMilli()
		prev := lastNavMs.Load()
		if now-prev < 120 || !lastNavMs.CompareAndSwap(prev, now) {
			return
		}
		win := mainWin.Load()
		if win == nil {
			return
		}
		js := "window.history.back()"
		if dir > 0 {
			js = "window.history.forward()"
		}
		application.InvokeAsync(func() {
			win.ExecJS(js)
		})
	}

	showAndNavigate := func(hash string) {
		win := mainWin.Load()
		if win == nil {
			return
		}
		application.InvokeAsync(func() {
			showWindow(win)
			if hash != "" {
				win.ExecJS(fmt.Sprintf("window.location.hash = %q", hash))
			}
		})
	}

	icon := appIconPNG()

	// Create the Wails application before opening the port or data folder.
	// If another copy for the same data folder is already running, Wails
	// notifies it (triggering OnSecondInstanceLaunch) and exits cleanly here.
	var app *application.App
	app = application.New(application.Options{
		Name:        "Ilgampan",
		Description: "Local AI review board",
		Icon:        icon,
		LogLevel:    slog.LevelError,
		Windows: application.WindowsOptions{
			DisableQuitOnLastWindowClosed: true,
			WebviewUserDataPath:           filepath.Join(dataDir, "webview"),
			WndProcInterceptor: func(_ uintptr, msg uint32, wParam, lParam uintptr) (uintptr, bool) {
				const wmAppCommand = 0x0319
				if msg == wmAppCommand {
					cmd := (lParam >> 16) & 0x0FFF
					if cmd == 1 { // APPCOMMAND_BROWSER_BACKWARD
						navHistory(-1)
						return 1, true
					}
					if cmd == 2 { // APPCOMMAND_BROWSER_FORWARD
						navHistory(1)
						return 1, true
					}
				}
				return 0, false
			},
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: singleInstanceID(dataDir),
			OnSecondInstanceLaunch: func(data application.SecondInstanceData) {
				showAndNavigate(hashFromArgs(data.Args))
			},
		},
		RawMessageHandler: func(_ application.Window, message string, origin *application.OriginInfo) {
			if origin != nil && origin.TopOrigin != "" && origin.Origin != origin.TopOrigin {
				return
			}
			switch {
			case message == "zoom:in":
				if win := mainWin.Load(); win != nil {
					adjustZoom(win, 0.1)
				}
			case message == "zoom:out":
				if win := mainWin.Load(); win != nil {
					adjustZoom(win, -0.1)
				}
			case message == "zoom:reset":
				if win := mainWin.Load(); win != nil {
					win.ZoomReset()
				}
			default:
				if rawURL, ok := strings.CutPrefix(message, "open-external:"); ok && isExternalWebURL(rawURL) {
					if err := app.Browser.OpenURL(rawURL); err != nil {
						log.Printf("Opening external URL %q: %v", rawURL, err)
					}
				}
			}
		},
		OnShutdown: func() {
			quitting.Store(true)
			uninstallMouseNavHook()
		},
	})

	ln, err := listen(opts.port)
	if err != nil {
		return err
	}
	defer ln.Close()

	hub := events.NewHub()
	wakeFailed = sendReviewToast
	b, closeBoard, err := openBoard(dataDir, opts.maxUploadMB<<20, hub)
	if err != nil {
		return err
	}
	defer closeBoard()

	pickFolder := func(initialDir string) (string, error) {
		d := app.Dialog.OpenFile().
			CanChooseDirectories(true).
			CanChooseFiles(false).
			SetTitle("Choose data folder")
		if initialDir != "" {
			d.SetDirectory(initialDir)
		}
		if win := mainWin.Load(); win != nil {
			d.AttachToWindow(win)
		}
		return d.PromptForSingleSelection()
	}

	handler := newHandler(ln, b, hub, dataDir, opts.data != "", pickFolder, func() {
		quitting.Store(true)
		app.Quit()
	})
	boardURL := "http://" + ln.Addr().String()

	log.Printf("Version:      %s", version)
	log.Printf("Board:        %s", boardURL)
	log.Printf("Data folder:  %s", dataDir)
	log.Printf("Upload limit: %d MB per file", opts.maxUploadMB)

	if err := setupDesktopNotifications(icon); err != nil {
		log.Printf("Desktop notifications setup: %v", err)
	}

	serverCtx, stopServer := context.WithCancel(context.Background())
	serverDone := make(chan error, 1)
	go func() {
		serverDone <- serve(serverCtx, ln, handler, hub)
	}()

	initialURL := boardURL
	if hash := parseOpenHash(opts.open); hash != "" {
		initialURL = boardURL + "/" + hash
	}

	win := app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:              "Review board",
		Width:              1280,
		Height:             860,
		MinWidth:           720,
		MinHeight:          500,
		URL:                initialURL,
		EnableFileDrop:     true,
		ZoomControlEnabled: true,
	})
	mainWin.Store(win)

	// Install the low-level mouse hook on the UI thread (which owns the
	// Windows message loop) once the window is up.
	win.OnWindowEvent(wailsevents.Windows.WebViewNavigationCompleted, func(*application.WindowEvent) {
		application.InvokeAsync(func() {
			installMouseNavHook(func() uintptr {
				if w := mainWin.Load(); w != nil {
					return uintptr(w.NativeWindow())
				}
				return 0
			}, navHistory)
		})
	})

	// Closing the window hides it to the system tray so agents can still reach
	// the board. Quitting from the tray menu (or Ctrl+C) lets it close.
	win.RegisterHook(wailsevents.Common.WindowClosing, func(e *application.WindowEvent) {
		if quitting.Load() {
			return
		}
		win.Hide()
		e.Cancel()
	})

	// Forward resolved OS paths for oversize dropped files back to the editor.
	win.OnWindowEvent(wailsevents.Common.WindowFilesDropped, func(e *application.WindowEvent) {
		files := e.Context().DroppedFiles()
		if len(files) == 0 {
			return
		}
		raw, err := json.Marshal(files)
		if err != nil {
			return
		}
		win.ExecJS(fmt.Sprintf("window.dispatchEvent(new CustomEvent('ilgampan:oversize-paths', { detail: %s }))", raw))
	})

	tray := app.SystemTray.New()
	tray.SetIcon(icon)
	tray.SetTooltip("Review board — " + boardURL)
	menu := app.NewMenu()
	menu.Add("Open Board").OnClick(func(*application.Context) {
		showWindow(win)
	})
	menu.Add("Open in Browser").OnClick(func(*application.Context) {
		_ = app.Browser.OpenURL(boardURL)
	})
	menu.AddSeparator()
	menu.Add("Quit").OnClick(func(*application.Context) {
		quitting.Store(true)
		app.Quit()
	})
	tray.SetMenu(menu)
	tray.OnClick(func() {
		showWindow(win)
	})
	tray.OnDoubleClick(func() {
		showWindow(win)
	})

	go watchReviews(serverCtx, hub, b, sendReviewToast)

	runErr := app.Run()
	stopServer()
	serveErr := <-serverDone
	if runErr != nil {
		return runErr
	}
	return serveErr
}

func showWindow(win *application.WebviewWindow) {
	win.UnMinimise()
	win.Restore()
	win.Show()
	win.Focus()
}

func adjustZoom(win *application.WebviewWindow, delta float64) {
	z := win.GetZoom()
	if z <= 0 {
		z = 1.0
	}
	next := z + delta
	if next < 0.5 {
		next = 0.5
	} else if next > 3.0 {
		next = 3.0
	}
	win.SetZoom(next)
}

// isExternalWebURL reports whether raw is an http or https URL with a host.
func isExternalWebURL(raw string) bool {
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return false
	}
	return u.Scheme == "http" || u.Scheme == "https"
}

// singleInstanceID scopes the single-instance lock to the data folder so that
// starting the same board twice focuses its window, while separate boards with
// different --data folders can still run side by side.
func singleInstanceID(dataDir string) string {
	norm := strings.ToLower(filepath.Clean(dataDir))
	sum := sha256.Sum256([]byte(norm))
	return "ilgampan-" + hex.EncodeToString(sum[:8])
}

var issueHashPattern = regexp.MustCompile(`^issues/([a-z0-9-]{1,40})/([1-9]\d*)$`)

// parseOpenHash converts a custom protocol URI (ilgampan://issues/slug/42)
// into a safe in-app hash (#/issues/slug/42). Returns "" if invalid.
func parseOpenHash(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if strings.HasPrefix(strings.ToLower(raw), "ilgampan://") {
		rest := strings.Trim(raw[len("ilgampan://"):], "/")
		if issueHashPattern.MatchString(rest) {
			return "#/" + rest
		}
	}
	return ""
}

func hashFromArgs(args []string) string {
	for _, a := range args {
		if h := parseOpenHash(a); h != "" {
			return h
		}
	}
	return ""
}

// setupDesktopNotifications registers the per-user ilgampan:// URI protocol and
// AppUserModelId metadata (without CustomActivator, so Windows honors
// activationType="protocol" and launches Ilgampan.exe --open <uri>, which
// hands off to the running window via SingleInstance).
func setupDesktopNotifications(icon []byte) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	if err := registerProtocolHandler(exe); err != nil {
		return err
	}
	iconPath := ""
	if dir, err := defaultDataDir(); err == nil {
		if err := os.MkdirAll(dir, 0o755); err == nil {
			p := filepath.Join(dir, "icon.png")
			if err := os.WriteFile(p, icon, 0o644); err == nil {
				iconPath = p
			}
		}
	}
	key, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\AppUserModelId\Ilgampan`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if err := key.SetStringValue("DisplayName", "Ilgampan"); err != nil {
		return err
	}
	if iconPath != "" {
		_ = key.SetStringValue("IconUri", iconPath)
	}
	// Remove any legacy CustomActivator value so Windows uses protocol activation.
	_ = key.DeleteValue("CustomActivator")
	return nil
}

func registerProtocolHandler(exePath string) error {
	root, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\ilgampan`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer root.Close()
	if err := root.SetStringValue("", "URL:Ilgampan Protocol"); err != nil {
		return err
	}
	if err := root.SetStringValue("URL Protocol", ""); err != nil {
		return err
	}

	cmdKey, _, err := registry.CreateKey(registry.CURRENT_USER, `Software\Classes\ilgampan\shell\open\command`, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer cmdKey.Close()
	return cmdKey.SetStringValue("", fmt.Sprintf(`"%s" --open "%%1"`, exePath))
}

type reviewNotice struct {
	Title     string
	Body      string
	LaunchURI string
}

type sendReviewNoticeFunc func(reviewNotice) error

// watchReviews listens for agent review requests and raises a Windows toast
// notification for each one.
func watchReviews(ctx context.Context, hub *events.Hub, b *board.Board, send sendReviewNoticeFunc) {
	sub := hub.Subscribe()
	defer sub.Close()
	for {
		select {
		case <-ctx.Done():
			return
		case ev, ok := <-sub.C:
			if !ok {
				return
			}
			if ev.Name != events.CommentCreated || ev.Kind != string(db.KindReviewRequest) {
				continue
			}
			notice := buildReviewNotice(ctx, b, ev)
			if err := send(notice); err != nil {
				log.Printf("Sending review notification: %v", err)
			}
		}
	}
}

func buildReviewNotice(ctx context.Context, b *board.Board, ev events.Event) reviewNotice {
	title := fmt.Sprintf("Review requested · %s #%d", ev.ProjectSlug, ev.IssueNumber)
	body := "An agent posted work for your review."
	if detail, err := b.Issue(ctx, ev.IssueID, board.CommentRange{Latest: 1}); err == nil && detail.Title != "" {
		body = detail.Title
	}
	return reviewNotice{
		Title:     title,
		Body:      body,
		LaunchURI: fmt.Sprintf("ilgampan://issues/%s/%d", ev.ProjectSlug, ev.IssueNumber),
	}
}

func sendReviewToast(n reviewNotice) error {
	doc := buildReviewToastXML(n)
	return wintoast.Push("Ilgampan", doc)
}

func buildReviewToastXML(n reviewNotice) string {
	type toastText struct {
		Text string `xml:",chardata"`
	}
	type toastBinding struct {
		Template string      `xml:"template,attr"`
		Text     []toastText `xml:"text"`
	}
	type toastVisual struct {
		Binding toastBinding `xml:"binding"`
	}
	type toastDoc struct {
		XMLName        xml.Name    `xml:"toast"`
		ActivationType string      `xml:"activationType,attr"`
		Launch         string      `xml:"launch,attr"`
		Visual         toastVisual `xml:"visual"`
	}
	t := toastDoc{
		ActivationType: "protocol",
		Launch:         n.LaunchURI,
		Visual: toastVisual{
			Binding: toastBinding{
				Template: "ToastGeneric",
				Text: []toastText{
					{Text: n.Title},
					{Text: n.Body},
				},
			},
		},
	}
	raw, _ := xml.Marshal(t)
	return string(raw)
}
