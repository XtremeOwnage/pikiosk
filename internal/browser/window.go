package browser

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
	"os"
	"os/exec"
	"strconv"
	"time"

	"github.com/XtremeOwnage/pikiosk/internal/display"
)

// Window is a page in an app window of its own: no tabs, no toolbar.
//
// Windows belong to a second Chromium that is not in kiosk mode, because
// kiosk mode makes every window full screen. Its first window starts it;
// later ones are handed to it by Chromium's own single-instance check, and
// it exits with its last window.
type Window struct {
	b *Browser
	t *tab
}

func (b *Browser) isWindow(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.windows[id]
}

func (b *Browser) windowArgs() []string {
	return append([]string{
		"--ozone-platform=wayland",
		"--no-first-run",
		"--no-default-browser-check",
		"--noerrdialogs",
		"--disable-infobars",
		"--disable-session-crashed-bubble",
		"--hide-crash-restore-bubble",
		"--disable-pinch",
		"--overscroll-history-navigation=0",
		"--disable-background-networking",
		"--disable-component-update",
		"--disable-sync",
		"--disable-default-apps",
		"--disable-breakpad",
		"--disable-domain-reliability",
		"--disable-features=Translate,OptimizationHints,MediaRouter,DialMediaRouteProvider,InterestFeedContentSuggestions,AutofillServerCommunication,CertificateTransparencyComponentUpdater",
		"--disable-background-timer-throttling",
		"--disable-renderer-backgrounding",
		"--disable-backgrounding-occluded-windows",
		"--check-for-update-interval=31536000",
		"--password-store=basic",
		"--autoplay-policy=no-user-gesture-required",
		"--remote-debugging-address=127.0.0.1",
		"--remote-debugging-port=" + strconv.Itoa(b.opts.Port),
		"--user-data-dir=" + b.opts.DataDir,
	}, b.opts.ExtraFlags...)
}

// OpenWindow opens an app window showing an empty page titled title, so the
// compositor can tell it apart before Load. Use it on a Browser made for
// windows, never on the one Run supervises.
func (b *Browser) OpenWindow(ctx context.Context, title string) (*Window, error) {
	b.windowMu.Lock()
	defer b.windowMu.Unlock()
	wayland, ok := display.WaylandDisplay(b.opts.RuntimeDir)
	if !ok {
		return nil, errors.New("display is not running")
	}
	if err := os.MkdirAll(b.opts.DataDir, 0o700); err != nil {
		return nil, err
	}
	if _, err := browserEndpoint(ctx, b.opts.Port); err != nil {
		markCleanExit(b.opts.DataDir)
	}
	blank := "data:text/html," + url.PathEscape("<title>"+html.EscapeString(title)+`</title><body style="background:#000">`)
	cmd := exec.Command(b.opts.Binary, append(b.windowArgs(), "--app="+blank)...)
	cmd.Env = append(os.Environ(), "WAYLAND_DISPLAY="+wayland, "XDG_RUNTIME_DIR="+b.opts.RuntimeDir)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go func() { _ = cmd.Wait() }()

	var id string
	deadline := time.Now().Add(20 * time.Second)
	for id == "" {
		if time.Now().After(deadline) {
			return nil, fmt.Errorf("window %s did not open", title)
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(250 * time.Millisecond):
		}
		targets, err := listTargets(ctx, b.opts.Port)
		if err != nil {
			continue
		}
		for _, t := range targets {
			if t.Type == "page" && t.URL == blank && !b.isWindow(t.ID) {
				id = t.ID
				break
			}
		}
	}
	b.mu.Lock()
	b.windows[id] = true
	b.mu.Unlock()
	ws := fmt.Sprintf("ws://127.0.0.1:%d/devtools/page/%s", b.opts.Port, id)
	t, err := b.attach(ctx, id, ws)
	if err != nil {
		_ = b.browserCall(ctx, "Target.closeTarget", map[string]any{"targetId": id}, nil)
		b.forgetWindow(id)
		return nil, err
	}
	return &Window{b: b, t: t}, nil
}

func (b *Browser) forgetWindow(id string) {
	b.mu.Lock()
	delete(b.windows, id)
	b.mu.Unlock()
}

// Load shows page in the window.
func (w *Window) Load(ctx context.Context, page Page) error {
	return w.b.apply(ctx, w.t, page)
}

// Done is closed when the window's page or the browser goes away.
func (w *Window) Done() <-chan struct{} { return w.t.conn.Done() }

// Crashed receives when the window's page crashes.
func (w *Window) Crashed() <-chan struct{} { return w.t.crashed }

func (w *Window) Close(ctx context.Context) {
	w.b.closeTab(ctx, w.t)
	w.b.forgetWindow(w.t.id)
}

// ViewportHeight returns the visible page's height in device pixels.
func (b *Browser) ViewportHeight(ctx context.Context) (int, error) {
	conn, err := b.connection()
	if err != nil {
		return 0, err
	}
	var res struct {
		Result struct {
			Value float64 `json:"value"`
		} `json:"result"`
	}
	if err := conn.Call(ctx, "Runtime.evaluate", map[string]any{"expression": "innerHeight * devicePixelRatio", "returnByValue": true}, &res); err != nil {
		return 0, err
	}
	if res.Result.Value <= 0 {
		return 0, errors.New("no viewport")
	}
	return int(res.Result.Value + 0.5), nil
}
