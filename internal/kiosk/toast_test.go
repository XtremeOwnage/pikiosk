package kiosk

import (
	"context"
	"io"
	"log/slog"
	"path/filepath"
	"testing"

	"github.com/XtremeOwnage/pikiosk/internal/audio"
	"github.com/XtremeOwnage/pikiosk/internal/browser"
	"github.com/XtremeOwnage/pikiosk/internal/config"
	"github.com/XtremeOwnage/pikiosk/internal/display"
	"github.com/XtremeOwnage/pikiosk/internal/player"
)

func testKiosk(t *testing.T) *Kiosk {
	t.Helper()
	dir := t.TempDir()
	cfg, err := config.Open(filepath.Join(dir, "config.json"), "test")
	if err != nil {
		t.Fatal(err)
	}
	_ = cfg.Update(func(c *config.Config) error { c.Sleep.WakeOnCommand = false; return nil })
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	return New(cfg, browser.New(browser.Options{}, log), player.New("/bin/false", dir, log),
		audio.New("/bin/false", dir, dir, nil, log), display.New(dir), "", log)
}

func TestToastUpdateKeepsFields(t *testing.T) {
	k := testKiosk(t)
	ctx := context.Background()
	p := 10.0
	id, err := k.ShowToast(ctx, ToastSpec{ID: "print", Title: "Printing", Message: "benchy", Progress: &p})
	if err != nil || id != "print" {
		t.Fatal(id, err)
	}
	p = 55
	if _, err := k.ShowToast(ctx, ToastSpec{ID: "print", Progress: &p}); err != nil {
		t.Fatal(err)
	}
	ts := k.Toasts()
	if len(ts) != 1 || ts[0].Title != "Printing" || ts[0].Message != "benchy" || *ts[0].Progress != 55 {
		t.Fatalf("got %+v", ts)
	}
	if ts[0].Until.IsZero() || ts[0].Corner != "top-right" || ts[0].Level != "info" {
		t.Errorf("defaults: %+v", ts[0])
	}
	if _, err := k.ShowToast(ctx, ToastSpec{Level: "error", Title: "Jam"}); err != nil {
		t.Fatal(err)
	}
	for _, x := range k.Toasts() {
		if x.Title == "Jam" && !x.Until.IsZero() {
			t.Error("error toasts should stay until dismissed")
		}
	}
	if err := k.DismissToast(""); err != nil || len(k.Toasts()) != 0 {
		t.Fatal("dismiss all", err)
	}
}

func TestToastValidation(t *testing.T) {
	k := testKiosk(t)
	ctx := context.Background()
	bad := []ToastSpec{
		{},
		{Title: "x", Level: "loud"},
		{Title: "x", Corner: "middle"},
		{Title: "x", Icon: "<script>"},
		{Title: "x", ID: "Bad ID"},
	}
	for _, s := range bad {
		if _, err := k.ShowToast(ctx, s); err == nil {
			t.Errorf("accepted %+v", s)
		}
	}
}
