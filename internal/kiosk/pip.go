package kiosk

import (
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/XtremeOwnage/pikiosk/internal/config"
	"github.com/XtremeOwnage/pikiosk/internal/pip"
)

// PiP is an open picture-in-picture window.
type PiP struct {
	ID     string `json:"id"`
	View   string `json:"view"`
	Corner string `json:"corner"`
	Size   int    `json:"size"`
	Frame  *int   `json:"frame,omitempty"`
	// Opacity overrides the default opacity, 10-100 percent.
	Opacity *int      `json:"opacity,omitempty"`
	Until   time.Time `json:"until,omitzero"`
	// Pinned windows come from the configuration and stay open.
	Pinned bool   `json:"pinned,omitempty"`
	Shown  bool   `json:"shown"`
	Error  string `json:"error,omitempty"`
}

type pipEntry struct {
	PiP
	timer *time.Timer
}

const pinnedPrefix = "config-"

var pipIDPattern = regexp.MustCompile(`^[a-z0-9_-]{1,32}$`)

// SetPiP attaches the window manager that shows picture-in-picture views.
func (k *Kiosk) SetPiP(m *pip.Manager) {
	k.mu.Lock()
	k.pip = m
	k.mu.Unlock()
	k.syncPinned(k.cfg.Get())
}

func (k *Kiosk) pipContent(v config.View) pip.Content {
	if v.InBrowser() {
		p := k.pageFor(v)
		p.Keep = false
		return pip.Content{Page: p}
	}
	return pip.Content{Stream: v.URL}
}

// OpenPiP shows a view in a small window over the screen. An empty id picks
// a new one; an existing id replaces that window. A positive duration closes
// it afterwards.
// frame overrides the frame width; -1 means none. opacity overrides the
// default opacity.
func (k *Kiosk) OpenPiP(id, view, corner string, size int, frame, opacity *int, d time.Duration) (string, error) {
	k.mu.Lock()
	m := k.pip
	k.mu.Unlock()
	if m == nil {
		return "", errors.New("picture-in-picture is not available")
	}
	if d < 0 {
		return "", errors.New("duration must not be negative")
	}
	v, ok := k.cfg.Get().View(view)
	if !ok {
		return "", fmt.Errorf("unknown view %q", view)
	}
	if err := config.ValidPiP(&corner, &size); err != nil {
		return "", err
	}
	if err := config.ValidFrame(frame); err != nil {
		return "", err
	}
	if err := config.ValidOpacity(opacity); err != nil {
		return "", err
	}
	if id != "" && (!pipIDPattern.MatchString(id) || strings.HasPrefix(id, pinnedPrefix)) {
		return "", errors.New("id must be 1-32 chars of a-z, 0-9, _ or - and not start with config-")
	}
	k.mu.Lock()
	if id == "" {
		for {
			k.pipSeq++
			id = "pip" + strconv.Itoa(k.pipSeq)
			if _, taken := k.pips[id]; !taken {
				break
			}
		}
	}
	if old := k.pips[id]; old != nil && old.timer != nil {
		old.timer.Stop()
	}
	e := &pipEntry{PiP: PiP{ID: id, View: v.Name, Corner: corner, Size: size, Frame: frame, Opacity: opacity}}
	if d > 0 {
		e.Until = time.Now().Add(d)
		e.timer = time.AfterFunc(d, func() {
			k.mu.Lock()
			still := k.pips[id] == e
			k.mu.Unlock()
			if still {
				_ = k.ClosePiP(id)
			}
		})
	}
	k.pips[id] = e
	k.mu.Unlock()
	f := k.cfg.Get().PiPFrame
	m.Set(pip.Window{ID: id, Corner: pip.Corner(corner), Size: size, Frame: f.FrameWidth(frame), Opacity: f.WindowOpacity(opacity), Content: k.pipContent(v)})
	what := v.Name + " " + corner
	if d > 0 {
		what += fmt.Sprintf(" for %s", d)
	}
	k.Emit("pip_opened", what)
	k.publish()
	return id, nil
}

// ClosePiP closes one window opened with OpenPiP, or all of them for an
// empty id. Pinned windows close only by changing the configuration.
func (k *Kiosk) ClosePiP(id string) error {
	k.mu.Lock()
	m := k.pip
	var ids []string
	for pid, e := range k.pips {
		if e.Pinned {
			if pid == id {
				k.mu.Unlock()
				return errors.New("pinned picture-in-picture windows are closed in the configuration")
			}
			continue
		}
		if id == "" || pid == id {
			if e.timer != nil {
				e.timer.Stop()
			}
			delete(k.pips, pid)
			ids = append(ids, pid)
		}
	}
	k.mu.Unlock()
	if id != "" && len(ids) == 0 {
		return fmt.Errorf("no picture-in-picture %q", id)
	}
	for _, pid := range ids {
		if m != nil {
			m.Remove(pid)
		}
		k.Emit("pip_closed", pid)
	}
	k.publish()
	return nil
}

// PiPs lists the open windows, pinned ones first.
func (k *Kiosk) PiPs() []PiP {
	k.mu.Lock()
	m := k.pip
	out := make([]PiP, 0, len(k.pips))
	for _, e := range k.pips {
		out = append(out, e.PiP)
	}
	k.mu.Unlock()
	if m != nil {
		st := m.Status()
		for i := range out {
			s := st[out[i].ID]
			out[i].Shown, out[i].Error = s.Shown, s.Error
		}
	}
	slices.SortFunc(out, func(a, b PiP) int {
		if a.Pinned != b.Pinned {
			if a.Pinned {
				return -1
			}
			return 1
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// syncPinned opens the configured windows, and follows view changes in the
// open ones.
func (k *Kiosk) syncPinned(cfg config.Config) {
	k.mu.Lock()
	m := k.pip
	if m == nil {
		k.mu.Unlock()
		return
	}
	want := map[string]config.PiP{}
	for i, p := range cfg.PiPs {
		if !p.Disabled {
			want[pinnedPrefix+strconv.Itoa(i+1)] = p
		}
	}
	var remove []string
	var set []pip.Window
	for id, e := range k.pips {
		_, pinned := want[id]
		v, ok := cfg.View(e.View)
		switch {
		case e.Pinned && !pinned, !e.Pinned && !ok:
			if e.timer != nil {
				e.timer.Stop()
			}
			delete(k.pips, id)
			remove = append(remove, id)
		case !e.Pinned:
			set = append(set, pip.Window{ID: id, Corner: pip.Corner(e.Corner), Size: e.Size, Frame: cfg.PiPFrame.FrameWidth(e.Frame), Opacity: cfg.PiPFrame.WindowOpacity(e.Opacity), Content: k.pipContent(v)})
		}
	}
	for id, p := range want {
		v, ok := cfg.View(p.View)
		if !ok {
			continue
		}
		k.pips[id] = &pipEntry{PiP: PiP{ID: id, View: v.Name, Corner: p.Corner, Size: p.Size, Frame: p.Frame, Opacity: p.Opacity, Pinned: true}}
		set = append(set, pip.Window{ID: id, Corner: pip.Corner(p.Corner), Size: p.Size, Frame: cfg.PiPFrame.FrameWidth(p.Frame), Opacity: cfg.PiPFrame.WindowOpacity(p.Opacity), Content: k.pipContent(v)})
	}
	k.mu.Unlock()
	m.SetFrameColor(cfg.PiPFrame.FrameColor())
	m.SetBeside(cfg.PiPFrame.Beside)
	for _, id := range remove {
		m.Remove(id)
	}
	for _, w := range set {
		m.Set(w)
	}
}

// printerPage is the built-in page that draws a Moonraker printer's progress.
func (k *Kiosk) printerPage(v config.View) string {
	q := url.Values{"url": {v.URL}, "name": {v.Name}}
	return k.localOrigin() + "/printer.html?" + q.Encode()
}

func (k *Kiosk) localOrigin() string {
	u, err := url.Parse(k.welcome)
	if err != nil || u.Host == "" {
		return "http://127.0.0.1"
	}
	return u.Scheme + "://" + u.Host
}

func (k *Kiosk) kickPiP() {
	k.mu.Lock()
	m := k.pip
	k.mu.Unlock()
	if m != nil {
		m.Kick()
	}
}

// withPiPs adds the open windows to a state snapshot.
func (k *Kiosk) withPiPs(st State) State {
	st.PiPs = k.PiPs()
	st.Toasts = k.Toasts()
	return st
}
