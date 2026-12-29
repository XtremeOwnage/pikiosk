// Package pip shows small floating windows over the main view: a web page
// in its own Chromium window or a stream in its own mpv window, placed in a
// screen corner and stacked with the others in that corner.
//
// Sway hides floating windows behind a full-screen one, so while any window
// is open the main browser and stream windows leave full-screen mode and
// cover the screen as ordinary windows instead.
package pip

import (
	"context"
	"fmt"
	"log/slog"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/XtremeOwnage/pikiosk/internal/browser"
	"github.com/XtremeOwnage/pikiosk/internal/display"
	"github.com/XtremeOwnage/pikiosk/internal/player"
)

type Corner string

const (
	TopLeft     Corner = "top-left"
	TopRight    Corner = "top-right"
	BottomLeft  Corner = "bottom-left"
	BottomRight Corner = "bottom-right"
)

var Corners = []Corner{TopLeft, TopRight, BottomLeft, BottomRight}

func (c Corner) Valid() bool { return slices.Contains(Corners, c) }

const (
	DefaultSize = 25
	MinSize     = 10
	MaxSize     = 60
	// minWebWidth is the narrowest window Chromium allows.
	minWebWidth = 500
	margin      = 16
	gap         = 12
	appIDPrefix = "pikiosk-pip-"
	mainStream  = "pikiosk-stream"
	mainBrowser = "chromium"
)

// Content is what a window shows: a web page, or a stream when Stream is set.
type Content struct {
	Page   browser.Page
	Stream string
}

// Window describes one requested window.
type Window struct {
	ID     string
	Corner Corner
	// Size is the width in percent of the screen width; the height is 9/16
	// of the width.
	Size int
	// Width and Height, in pixels, replace Size when both are set.
	Width, Height int
	// First places the window nearest its corner, before the others.
	First bool
	// Frame is the border width in pixels.
	Frame int
	// Overlay keeps the window over the main view when it narrows for the others.
	Overlay bool
	// Opacity in percent; 0 means 100.
	Opacity int
	Content Content
}

type Status struct {
	ID    string `json:"id"`
	Shown bool   `json:"shown"`
	Error string `json:"error,omitempty"`
}

type win struct {
	Window
	seq    int
	web    *browser.Window
	cmd    *exec.Cmd
	exited chan struct{}
	con    int64
	placed rect
	// placedFrame and placedOpacity are the values last sent to sway.
	placedFrame   int
	placedOpacity int
	retryAt       time.Time
	err           string
}

func (w *win) title() string { return appIDPrefix + w.ID }

type Manager struct {
	main       *browser.Browser
	browser    *browser.Browser
	display    *display.Display
	mpv        string
	runtimeDir string
	log        *slog.Logger

	mu   sync.Mutex
	wins map[string]*win
	seq  int
	kick chan struct{}
	// restore lists main windows taken out of full-screen mode, in the
	// order they go back.
	restore []int64
	// toolbar is the height of the main browser's toolbar, kept above the
	// screen while the browser is out of full-screen mode.
	toolbar      int
	sizeLimitOff bool
	// raiseUntil keeps the windows raised for a while after a main window
	// changes, since it can come back on top as it settles.
	raiseUntil time.Time
	frameColor string
	colorSet   string
	beside     bool
}

// SetBeside sets whether the main view narrows to leave room for the windows.
func (m *Manager) SetBeside(b bool) {
	m.mu.Lock()
	changed := m.beside != b
	m.beside = b
	m.mu.Unlock()
	if changed {
		m.Kick()
	}
}

// SetFrameColor sets the color of window frames, #rrggbb.
func (m *Manager) SetFrameColor(c string) {
	m.mu.Lock()
	m.frameColor = c
	m.mu.Unlock()
	m.Kick()
}

// New makes a Manager. main is the kiosk's browser; windows opens the web
// windows.
func New(main, windows *browser.Browser, d *display.Display, mpv, runtimeDir string, log *slog.Logger) *Manager {
	return &Manager{
		main: main, browser: windows, display: d, mpv: mpv, runtimeDir: runtimeDir,
		log:  log.With("component", "pip"),
		wins: map[string]*win{}, kick: make(chan struct{}, 1),
		// Chromium's tab strip and toolbar at scale 1; measured once a
		// browser window floats.
		toolbar: 87,
	}
}

// Set opens a window, or replaces the one with the same ID.
func (m *Manager) Set(w Window) {
	if w.Size == 0 {
		w.Size = DefaultSize
	}
	m.mu.Lock()
	old := m.wins[w.ID]
	m.seq++
	nw := &win{Window: w, seq: m.seq}
	if old != nil {
		if old.Content.Stream == w.Content.Stream && pageSame(old.Content.Page, w.Content.Page) {
			old.Corner, old.Size, old.Width, old.Height, old.Frame, old.Opacity = w.Corner, w.Size, w.Width, w.Height, w.Frame, w.Opacity
			nw = nil
		} else {
			nw.seq = old.seq
		}
	}
	if nw != nil {
		m.wins[w.ID] = nw
	}
	m.mu.Unlock()
	if nw != nil && old != nil {
		m.closeWin(old)
	}
	m.Kick()
}

func pageSame(a, b browser.Page) bool {
	return a.URL == b.URL && a.CSS == b.CSS && a.Zoom == b.Zoom && a.HAToken == b.HAToken && a.UserAgent == b.UserAgent && mapsEqual(a.Headers, b.Headers)
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// Remove closes a window; it reports whether one was open.
func (m *Manager) Remove(id string) bool {
	m.mu.Lock()
	w := m.wins[id]
	delete(m.wins, id)
	m.mu.Unlock()
	if w == nil {
		return false
	}
	m.closeWin(w)
	m.Kick()
	return true
}

func (m *Manager) IDs() []string {
	m.mu.Lock()
	defer m.mu.Unlock()
	ids := make([]string, 0, len(m.wins))
	for id := range m.wins {
		ids = append(ids, id)
	}
	return ids
}

func (m *Manager) Status() map[string]Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string]Status{}
	for id, w := range m.wins {
		out[id] = Status{ID: id, Shown: w.con != 0, Error: w.err}
	}
	return out
}

// Kick makes the manager check the screen now, for example after the main
// view changed.
func (m *Manager) Kick() {
	select {
	case m.kick <- struct{}{}:
	default:
	}
}

// Run keeps the windows open and in place until ctx ends.
func (m *Manager) Run(ctx context.Context) {
	tick := time.NewTicker(time.Second)
	defer tick.Stop()
	burst := 0
	for {
		select {
		case <-ctx.Done():
			m.mu.Lock()
			wins := m.wins
			m.wins = map[string]*win{}
			m.mu.Unlock()
			for _, w := range wins {
				m.closeWin(w)
			}
			return
		case <-m.kick:
			// The main stream window maps a moment after it starts.
			burst = 8
		case <-tick.C:
		}
		m.reconcile(ctx)
		for ; burst > 0 && ctx.Err() == nil; burst-- {
			select {
			case <-ctx.Done():
			case <-time.After(250 * time.Millisecond):
			}
			m.reconcile(ctx)
		}
	}
}

func (m *Manager) closeWin(w *win) {
	m.mu.Lock()
	web, cmd := w.web, w.cmd
	w.web, w.cmd = nil, nil
	m.mu.Unlock()
	if web != nil {
		web.Close(context.Background())
	}
	if cmd != nil && cmd.Process != nil {
		pid := cmd.Process.Pid
		_ = syscall.Kill(-pid, syscall.SIGTERM)
		go func() {
			time.Sleep(3 * time.Second)
			_ = syscall.Kill(-pid, syscall.SIGKILL)
		}()
	}
}

// node is the part of a sway tree node that matters here.
type node struct {
	ID             int64   `json:"id"`
	Type           string  `json:"type"`
	Name           string  `json:"name"`
	AppID          string  `json:"app_id"`
	FullscreenMode int     `json:"fullscreen_mode"`
	Rect           rect    `json:"rect"`
	Nodes          []*node `json:"nodes"`
	FloatingNodes  []*node `json:"floating_nodes"`
	Focused        bool    `json:"focused"`
}

type rect struct {
	X      int `json:"x"`
	Y      int `json:"y"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

type output struct {
	Name    string `json:"name"`
	Active  bool   `json:"active"`
	Focused bool   `json:"focused"`
	Rect    rect   `json:"rect"`
}

type view struct {
	*node
	floating bool
}

func walk(n *node, floating bool, fn func(view)) {
	if n.AppID != "" {
		fn(view{n, floating})
	}
	for _, c := range n.Nodes {
		walk(c, floating, fn)
	}
	for _, c := range n.FloatingNodes {
		walk(c, true, fn)
	}
}

func (m *Manager) reconcile(ctx context.Context) {
	m.mu.Lock()
	wins := make([]*win, 0, len(m.wins))
	for _, w := range m.wins {
		wins = append(wins, w)
	}
	restore := m.restore
	m.mu.Unlock()
	if len(wins) == 0 && len(restore) == 0 {
		return
	}

	var tree node
	if err := m.display.Query(ctx, "get_tree", &tree); err != nil {
		return
	}
	var views []view
	walk(&tree, false, func(v view) { views = append(views, v) })

	if len(wins) == 0 {
		m.restoreFullscreen(ctx, views)
		return
	}
	var outs []output
	if err := m.display.Query(ctx, "get_outputs", &outs); err != nil {
		return
	}
	out, ok := pickOutput(outs)
	if !ok {
		return
	}

	slices.SortFunc(wins, func(a, b *win) int {
		if a.First != b.First {
			if a.First {
				return -1
			}
			return 1
		}
		return a.seq - b.seq
	})
	now := time.Now()
	for _, w := range wins {
		m.check(ctx, w, views, now)
	}

	var cmds []string
	pipCons := map[int64]bool{}
	for _, w := range wins {
		if w.con != 0 {
			pipCons[w.con] = true
		}
	}
	m.measureToolbar(ctx, views, out.Rect)
	m.mu.Lock()
	slots := make([]slot, 0, len(wins))
	for _, w := range wins {
		if w.con != 0 {
			slots = append(slots, slot{w: w, corner: w.Corner, size: w.Size, width: w.Width, height: w.Height, web: w.Content.Stream == "", overlay: w.Overlay})
		}
	}
	places := layout(slots, out.Rect)
	main := out.Rect
	if m.beside {
		main = beside(places, out.Rect)
	}
	// The kiosk browser shows its toolbar when not full screen, so it
	// floats with the toolbar above the screen.
	bar := rect{X: main.X, Y: main.Y - m.toolbar, Width: main.Width, Height: main.Height + m.toolbar}
	if !m.sizeLimitOff {
		// New windows map off screen until they are placed.
		cmds = append(cmds, "floating_maximum_size -1 x -1",
			`for_window [title="^`+appIDPrefix+`"] move absolute position -10000 -10000`,
			`for_window [app_id="^`+appIDPrefix+`"] move absolute position -10000 -10000`)
		m.sizeLimitOff = true
	}
	if m.frameColor != "" && m.frameColor != m.colorSet {
		// Only these windows have borders, so the global colors apply to them alone.
		c := m.frameColor
		for _, class := range []string{"client.focused", "client.focused_inactive", "client.unfocused", "client.urgent"} {
			cmds = append(cmds, fmt.Sprintf("%s %s %s #ffffff %s %s", class, c, c, c, c))
		}
		m.colorSet = c
	}
	for _, v := range views {
		if pipCons[v.ID] {
			continue
		}
		switch {
		case v.AppID == mainStream && (v.FullscreenMode != 0 || !v.floating || v.Rect != main):
			// Floating so the windows above it can stay in front.
			cmds = append(cmds, fmt.Sprintf("[con_id=%d] fullscreen disable, floating enable, border none, resize set %d %d, move absolute position %d %d",
				v.ID, main.Width, main.Height, main.X, main.Y))
			m.addRestoreLocked(v.ID)
		case v.AppID == mainBrowser && (v.FullscreenMode != 0 || !v.floating || v.Rect != bar):
			cmds = append(cmds, fmt.Sprintf("[con_id=%d] fullscreen disable, floating enable, border none, resize set %d %d, move absolute position %d %d",
				v.ID, bar.Width, bar.Height, bar.X, bar.Y))
			m.addRestoreLocked(v.ID)
		}
	}
	if len(cmds) > 0 {
		m.raiseUntil = time.Now().Add(5 * time.Second)
	}
	raise := time.Now().Before(m.raiseUntil)
	m.mu.Unlock()

	for _, p := range places {
		v, found := findCon(views, p.w.con)
		if !found {
			continue
		}
		if !v.floating || p.w.placed != p.rect || p.w.placedFrame != p.w.Frame || p.w.placedOpacity != p.w.Opacity {
			p.w.placed, p.w.placedFrame, p.w.placedOpacity = p.rect, p.w.Frame, p.w.Opacity
			border := "border none"
			if p.w.Frame > 0 {
				border = fmt.Sprintf("border pixel %d", p.w.Frame)
			}
			opacity := 1.0
			if p.w.Opacity > 0 {
				opacity = float64(p.w.Opacity) / 100
			}
			cmds = append(cmds, fmt.Sprintf("[con_id=%d] floating enable, sticky enable, %s, opacity %.2f, resize set %d %d, move absolute position %d %d",
				p.w.con, border, opacity, p.rect.Width, p.rect.Height, p.rect.X, p.rect.Y))
		}
		if raise {
			cmds = append(cmds, fmt.Sprintf("[con_id=%d] focus", p.w.con))
		}
	}
	for _, c := range cmds {
		if err := m.display.Command(ctx, c); err != nil {
			m.log.Debug("sway", "cmd", c, "err", err)
		}
	}
}

func (m *Manager) addRestoreLocked(con int64) {
	if !slices.Contains(m.restore, con) {
		m.restore = append(m.restore, con)
	}
}

// restoreFullscreen puts the main windows back in full-screen mode, the
// browser first so a stream ends up in front.
func (m *Manager) restoreFullscreen(ctx context.Context, views []view) {
	m.mu.Lock()
	restore := m.restore
	m.restore = nil
	m.mu.Unlock()
	var browserCons, streamCons []int64
	for _, id := range restore {
		v, ok := findCon(views, id)
		if !ok {
			continue
		}
		if v.AppID == mainStream {
			streamCons = append(streamCons, id)
		} else {
			browserCons = append(browserCons, id)
		}
	}
	for _, id := range browserCons {
		_ = m.display.Command(ctx, fmt.Sprintf("[con_id=%d] floating disable, fullscreen enable", id))
	}
	for _, id := range streamCons {
		_ = m.display.Command(ctx, fmt.Sprintf("[con_id=%d] floating disable, fullscreen enable", id))
	}
}

// measureToolbar compares the floating kiosk browser's page with its window.
func (m *Manager) measureToolbar(ctx context.Context, views []view, out rect) {
	m.mu.Lock()
	toolbar := m.toolbar
	m.mu.Unlock()
	for _, v := range views {
		if v.AppID != mainBrowser || !v.floating || v.Rect.Y != out.Y-toolbar {
			continue
		}
		h, err := m.main.ViewportHeight(ctx)
		if err != nil || h > v.Rect.Height {
			return
		}
		if bar := v.Rect.Height - h; bar != toolbar && bar < out.Height/4 {
			m.mu.Lock()
			m.toolbar = bar
			m.mu.Unlock()
		}
		return
	}
}

func findCon(views []view, id int64) (view, bool) {
	for _, v := range views {
		if v.ID == id {
			return v, true
		}
	}
	return view{}, false
}

func pickOutput(outs []output) (output, bool) {
	var first *output
	for i := range outs {
		if !outs[i].Active {
			continue
		}
		if outs[i].Focused {
			return outs[i], true
		}
		if first == nil {
			first = &outs[i]
		}
	}
	if first == nil {
		return output{}, false
	}
	return *first, true
}

// check opens w if it is not open, and notices when it closed by itself.
func (m *Manager) check(ctx context.Context, w *win, views []view, now time.Time) {
	m.mu.Lock()
	current := m.wins[w.ID] == w
	m.mu.Unlock()
	if !current {
		return
	}
	if w.web != nil {
		select {
		case <-w.web.Done():
			m.mu.Lock()
			w.web, w.con = nil, 0
			m.mu.Unlock()
		case <-w.web.Crashed():
			m.log.Warn("window crashed, reloading", "id", w.ID)
			_ = w.web.Load(ctx, w.Content.Page)
		default:
		}
	}
	if w.cmd != nil {
		select {
		case <-w.exited:
			m.mu.Lock()
			w.cmd, w.con, w.err = nil, 0, "stream ended"
			m.mu.Unlock()
			w.retryAt = now.Add(5 * time.Second)
		default:
		}
	}
	if w.con != 0 {
		if _, ok := findCon(views, w.con); !ok {
			m.mu.Lock()
			w.con = 0
			m.mu.Unlock()
		}
	}
	if w.con == 0 && (w.web != nil || w.cmd != nil) {
		for _, v := range views {
			if (w.web != nil && (v.Name == w.title() || v.Name == w.title()+" - Chromium")) || (w.cmd != nil && v.AppID == w.title()) {
				m.mu.Lock()
				w.con, w.placed, w.err = v.ID, rect{}, ""
				m.mu.Unlock()
				if w.web != nil {
					if err := w.web.Load(ctx, w.Content.Page); err != nil {
						m.setErr(w, err.Error())
					}
				}
				break
			}
		}
		return
	}
	if w.web != nil || w.cmd != nil || now.Before(w.retryAt) {
		return
	}
	w.retryAt = now.Add(10 * time.Second)
	if w.Content.Stream != "" {
		lowres := 2
		if w.Size > 30 {
			lowres = 1
		}
		cmd, err := player.StartWindow(m.mpv, m.runtimeDir, w.Content.Stream, w.title(), lowres)
		if err != nil {
			m.setErr(w, err.Error())
			return
		}
		exited := make(chan struct{})
		go func() {
			_ = cmd.Wait()
			close(exited)
		}()
		m.mu.Lock()
		still := m.wins[w.ID] == w
		if still {
			w.cmd, w.exited = cmd, exited
		}
		m.mu.Unlock()
		if !still {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGTERM)
		}
		return
	}
	bw, err := m.browser.OpenWindow(ctx, w.title())
	if err != nil {
		m.setErr(w, err.Error())
		return
	}
	m.mu.Lock()
	still := m.wins[w.ID] == w
	if still {
		w.web = bw
	}
	m.mu.Unlock()
	if !still {
		bw.Close(ctx)
	}
}

func (m *Manager) setErr(w *win, s string) {
	m.mu.Lock()
	w.err = s
	m.mu.Unlock()
}

type slot struct {
	w             *win
	corner        Corner
	size          int
	width, height int
	web           bool
	overlay       bool
}

type placement struct {
	w       *win
	rect    rect
	overlay bool
}

// layout places each window in its corner. Windows sharing a corner stack
// toward the middle of the screen, the first nearest the corner.
func layout(slots []slot, out rect) []placement {
	var res []placement
	offset := map[Corner]int{}
	for _, s := range slots {
		width := out.Width * s.size / 100
		if s.width > 0 && s.height > 0 {
			width = s.width
		}
		if s.web {
			width = max(width, minWebWidth)
		}
		width = min(width, out.Width-2*margin)
		height := width * 9 / 16
		if s.width > 0 && s.height > 0 {
			height = min(s.height, out.Height-2*margin)
		}
		c := s.corner
		if !c.Valid() {
			c = BottomRight
		}
		x := out.X + margin
		if c == TopRight || c == BottomRight {
			x = out.X + out.Width - margin - width
		}
		off := offset[c]
		y := out.Y + margin + off
		if c == BottomLeft || c == BottomRight {
			y = out.Y + out.Height - margin - height - off
		}
		offset[c] = off + height + gap
		res = append(res, placement{w: s.w, rect: rect{X: x, Y: y, Width: width, Height: height}, overlay: s.overlay})
	}
	return res
}

// beside returns the part of out beside the windows on one side: the side
// needing the wider column. Windows on the other side and overlay windows stay
// over the view.
func beside(places []placement, out rect) rect {
	left, right := 0, 0
	mid := out.X + out.Width/2
	for _, p := range places {
		if p.overlay {
			continue
		}
		if p.rect.X+p.rect.Width/2 < mid {
			left = max(left, p.rect.X+p.rect.Width+margin-out.X)
		} else {
			right = max(right, out.X+out.Width-p.rect.X+margin)
		}
	}
	if left == 0 && right == 0 || max(left, right) > out.Width*2/3 {
		return out
	}
	if left >= right {
		return rect{X: out.X + left, Y: out.Y, Width: out.Width - left, Height: out.Height}
	}
	return rect{X: out.X, Y: out.Y, Width: out.Width - right, Height: out.Height}
}
