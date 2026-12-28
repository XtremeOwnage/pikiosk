package browser

import (
	"context"
	"errors"
	"fmt"
	"html"
	"net/url"
)

// Window is a page in a Chromium window of its own, outside the main
// window's tabs. Windows share a separate browser context, so tabs opened
// for the main window never land in one.
type Window struct {
	b *Browser
	t *tab
}

func (b *Browser) isWindow(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.windows[id]
}

// OpenWindow opens a window showing an empty page titled title, so the
// compositor can tell it apart before Load.
func (b *Browser) OpenWindow(ctx context.Context, title string) (*Window, error) {
	b.windowMu.Lock()
	defer b.windowMu.Unlock()
	b.mu.Lock()
	connected := b.front != nil
	bctx := b.windowCtx
	b.mu.Unlock()
	if !connected {
		return nil, errors.New("browser is not connected")
	}
	if bctx == "" {
		var res struct {
			BrowserContextID string `json:"browserContextId"`
		}
		if err := b.browserCall(ctx, "Target.createBrowserContext", nil, &res); err != nil {
			return nil, err
		}
		bctx = res.BrowserContextID
		b.mu.Lock()
		b.windowCtx = bctx
		b.mu.Unlock()
	}
	blank := "data:text/html," + url.PathEscape("<title>"+html.EscapeString(title)+`</title><body style="background:#000">`)
	var res struct {
		TargetID string `json:"targetId"`
	}
	if err := b.browserCall(ctx, "Target.createTarget", map[string]any{
		"url": blank, "newWindow": true, "background": true, "browserContextId": bctx,
	}, &res); err != nil {
		return nil, err
	}
	b.mu.Lock()
	b.windows[res.TargetID] = true
	b.mu.Unlock()
	ws := fmt.Sprintf("ws://127.0.0.1:%d/devtools/page/%s", b.opts.Port, res.TargetID)
	t, err := b.attach(ctx, res.TargetID, ws)
	if err != nil {
		_ = b.browserCall(ctx, "Target.closeTarget", map[string]any{"targetId": res.TargetID}, nil)
		b.forgetWindow(res.TargetID)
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

func (w *Window) Close(ctx context.Context) {
	w.b.closeTab(ctx, w.t)
	w.b.forgetWindow(w.t.id)
}

// Crashed receives when the window's page crashes.
func (w *Window) Crashed() <-chan struct{} { return w.t.crashed }
