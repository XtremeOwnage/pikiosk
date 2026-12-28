package player

import (
	"slices"
	"testing"
)

func TestMainStreamArgs(t *testing.T) {
	want := []string{
		"--fs", "--no-input-terminal", "--msg-level=all=warn", "--term-osd=no", "--no-osc",
		"--no-input-default-bindings", "--input-cursor=no", "--cursor-autohide=always",
		"--vo=gpu,wlshm", "--gpu-context=wayland", "--hwdec=auto-safe", "--profile=low-latency",
		"--untimed", "--cache=no", "--rtsp-transport=tcp", "--network-timeout=10", "--keep-open=no",
		"--title=pikiosk-stream", "--wayland-app-id=pikiosk-stream", "--mute=yes", "--", "rtsp://cam",
	}
	if got := mpvArgs("rtsp://cam", "pikiosk-stream", true); !slices.Equal(got, want) {
		t.Fatalf("got %q", got)
	}
	if got := mpvArgs("rtsp://cam", "pikiosk-pip-a", false); got[0] == "--fs" {
		t.Fatal("window args are full screen")
	}
}
