package kiosk

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/XtremeOwnage/pikiosk/internal/browser"
	"github.com/XtremeOwnage/pikiosk/internal/pip"
)

// Toast is a notification card drawn over the screen.
type Toast struct {
	ID      string `json:"id"`
	Level   string `json:"level"`
	Title   string `json:"title,omitempty"`
	Message string `json:"message,omitempty"`
	// Icon is a built-in icon name, a short emoji, or an http(s) image URL.
	Icon   string `json:"icon,omitempty"`
	Corner string `json:"corner"`
	// Progress 0-100 draws a progress bar.
	Progress *float64 `json:"progress,omitempty"`
	// Countdown draws a bar that runs out when the toast closes.
	Countdown bool      `json:"countdown,omitempty"`
	Created   time.Time `json:"created"`
	Until     time.Time `json:"until,omitzero"`
	// Duration is the toast's lifetime in seconds, for the countdown bar.
	Duration float64 `json:"duration,omitempty"`
}

// ToastSpec creates or updates a toast. Updating an existing ID keeps the
// fields left empty.
type ToastSpec struct {
	ID        string
	Level     string
	Title     string
	Message   string
	Icon      string
	Corner    string
	Progress  *float64
	Countdown bool
	// Duration in seconds; 0 uses the level's default.
	Duration float64
	// Sticky keeps the toast until it is dismissed.
	Sticky bool
	Sound  string
}

var ToastLevels = []string{"info", "success", "warning", "error", "critical"}

const (
	// toastHeight is one card and its gap in pixels, toastPad the edge
	// padding; toast.css draws the same.
	toastHeight   = 110
	toastPad      = 6
	toastWidth    = 520
	maxShownToast = 4
	maxToasts     = 50
	toastWindow   = "toasts-"
)

func defaultToastDuration(level string) time.Duration {
	switch level {
	case "warning":
		return 15 * time.Second
	case "error", "critical":
		return 0
	default:
		return 8 * time.Second
	}
}

type toastEntry struct {
	Toast
	timer *time.Timer
}

// ShowToast shows a toast, or updates the one with the same ID, and returns
// its ID.
func (k *Kiosk) ShowToast(ctx context.Context, s ToastSpec) (string, error) {
	if s.Level != "" && !slices.Contains(ToastLevels, s.Level) {
		return "", fmt.Errorf("level must be one of %s", strings.Join(ToastLevels, ", "))
	}
	if s.Corner != "" && !pip.Corner(s.Corner).Valid() {
		return "", errors.New("corner must be top-left, top-right, bottom-left or bottom-right")
	}
	if s.Duration < 0 {
		return "", errors.New("duration must not be negative")
	}
	if s.Progress != nil && (*s.Progress < 0 || *s.Progress > 100) {
		return "", errors.New("progress must be 0-100")
	}
	if s.ID != "" && !pipIDPattern.MatchString(s.ID) {
		return "", errors.New("id must be 1-32 chars of a-z, 0-9, _ or -")
	}
	if err := checkIcon(s.Icon); err != nil {
		return "", err
	}
	if len(s.Title) > 200 || len(s.Message) > 1000 {
		return "", errors.New("title or message is too long")
	}

	k.mu.Lock()
	e := k.toasts[s.ID]
	if e == nil {
		if s.Title == "" && s.Message == "" {
			k.mu.Unlock()
			return "", errors.New("a toast needs a title or a message")
		}
		if s.ID == "" {
			k.toastSeq++
			s.ID = "t" + strconv.Itoa(k.toastSeq)
		}
		e = &toastEntry{Toast: Toast{ID: s.ID, Level: "info", Corner: string(pip.TopRight), Created: time.Now()}}
		k.toasts[s.ID] = e
	} else if e.timer != nil {
		e.timer.Stop()
		e.timer = nil
	}
	t := &e.Toast
	for dst, src := range map[*string]string{&t.Level: s.Level, &t.Title: s.Title, &t.Message: s.Message, &t.Icon: s.Icon, &t.Corner: s.Corner} {
		if src != "" {
			*dst = src
		}
	}
	if s.Progress != nil {
		p := *s.Progress
		t.Progress = &p
	}
	t.Countdown = t.Countdown || s.Countdown
	d := time.Duration(s.Duration * float64(time.Second))
	if d == 0 {
		d = defaultToastDuration(t.Level)
	}
	if s.Sticky {
		d = 0
	}
	t.Until, t.Duration = time.Time{}, 0
	if d > 0 {
		t.Until = time.Now().Add(d)
		t.Duration = d.Seconds()
		id := s.ID
		e.timer = time.AfterFunc(d, func() {
			k.mu.Lock()
			still := k.toasts[id] == e
			k.mu.Unlock()
			if still {
				_ = k.DismissToast(id)
			}
		})
	}
	k.trimToastsLocked()
	k.mu.Unlock()

	if s.Sound != "" {
		if err := k.PlaySound(ctx, s.Sound, -1); err != nil {
			k.log.Warn("toast sound", "err", err)
		}
	}
	if k.cfg.Get().Sleep.WakeOnCommand {
		k.wake(ctx, "toast")
	}
	k.toastsChanged()
	return s.ID, nil
}

func (k *Kiosk) trimToastsLocked() {
	for len(k.toasts) > maxToasts {
		var oldest *toastEntry
		for _, e := range k.toasts {
			if oldest == nil || e.Created.Before(oldest.Created) {
				oldest = e
			}
		}
		if oldest.timer != nil {
			oldest.timer.Stop()
		}
		delete(k.toasts, oldest.ID)
	}
}

func checkIcon(icon string) error {
	switch {
	case icon == "":
	case strings.HasPrefix(icon, "http://") || strings.HasPrefix(icon, "https://"):
		if _, err := url.Parse(icon); err != nil {
			return errors.New("icon URL is invalid")
		}
	case utf8.RuneCountInString(icon) > 32 || strings.ContainsAny(icon, "<>\"'"):
		return errors.New("icon must be a name, an emoji or an http(s) URL")
	}
	return nil
}

// DismissToast closes a toast, or every toast for an empty id.
func (k *Kiosk) DismissToast(id string) error {
	k.mu.Lock()
	n := 0
	for tid, e := range k.toasts {
		if id == "" || tid == id {
			if e.timer != nil {
				e.timer.Stop()
			}
			delete(k.toasts, tid)
			n++
		}
	}
	k.mu.Unlock()
	if id != "" && n == 0 {
		return fmt.Errorf("no toast %q", id)
	}
	k.toastsChanged()
	return nil
}

// Toasts lists the open toasts, newest first.
func (k *Kiosk) Toasts() []Toast {
	k.mu.Lock()
	out := make([]Toast, 0, len(k.toasts))
	for _, e := range k.toasts {
		t := e.Toast
		if t.Progress != nil {
			p := *t.Progress
			t.Progress = &p
		}
		out = append(out, t)
	}
	k.mu.Unlock()
	slices.SortFunc(out, func(a, b Toast) int { return b.Created.Compare(a.Created) })
	return out
}

// SubscribeToasts returns a channel that receives after every toast change,
// and a function that ends the subscription.
func (k *Kiosk) SubscribeToasts() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	k.mu.Lock()
	k.toastSubs = append(k.toastSubs, ch)
	k.mu.Unlock()
	return ch, func() {
		k.mu.Lock()
		k.toastSubs = slices.DeleteFunc(k.toastSubs, func(c chan struct{}) bool { return c == ch })
		k.mu.Unlock()
	}
}

// toastsChanged resizes the toast windows and tells the toast pages.
func (k *Kiosk) toastsChanged() {
	toasts := k.Toasts()
	k.mu.Lock()
	m := k.pip
	subs := slices.Clone(k.toastSubs)
	k.mu.Unlock()
	for _, ch := range subs {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	if m != nil {
		count := map[string]int{}
		for _, t := range toasts {
			count[t.Corner]++
		}
		for _, c := range pip.Corners {
			n := min(count[string(c)], maxShownToast)
			id := toastWindow + string(c)
			if n == 0 {
				m.Remove(id)
				continue
			}
			page := k.localOrigin() + "/toast.html?" + url.Values{"corner": {string(c)}}.Encode()
			m.Set(pip.Window{ID: id, Corner: c, Width: toastWidth, Height: n*toastHeight + toastPad, First: true, Content: pip.Content{Page: browser.Page{URL: page}}})
		}
	}
	k.publish()
}
