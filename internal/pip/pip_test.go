package pip

import "testing"

func TestLayoutStacksPerCorner(t *testing.T) {
	out := rect{Width: 1920, Height: 1080}
	a, b, c := &win{}, &win{}, &win{}
	got := layout([]slot{
		{w: a, corner: BottomRight, size: 25, web: false},
		{w: b, corner: BottomRight, size: 25, web: false},
		{w: c, corner: TopLeft, size: 10, web: true},
	}, out)
	if len(got) != 3 {
		t.Fatalf("got %d placements", len(got))
	}
	// 25% of 1920 = 480 wide, 270 high.
	if r := got[0].rect; r != (rect{X: 1920 - margin - 480, Y: 1080 - margin - 270, Width: 480, Height: 270}) {
		t.Errorf("first bottom-right: %+v", r)
	}
	if r := got[1].rect; r.Y != 1080-margin-270-270-gap || r.X != got[0].rect.X {
		t.Errorf("second bottom-right should stack above the first: %+v", r)
	}
	// Web windows are at least minWebWidth wide.
	if r := got[2].rect; r != (rect{X: margin, Y: margin, Width: minWebWidth, Height: minWebWidth * 9 / 16}) {
		t.Errorf("top-left web: %+v", r)
	}
}

func TestLayoutOutputOffset(t *testing.T) {
	got := layout([]slot{{w: &win{}, corner: TopRight, size: 50}}, rect{X: 100, Y: 50, Width: 1000, Height: 800})
	if r := got[0].rect; r.X != 100+1000-margin-500 || r.Y != 50+margin {
		t.Errorf("got %+v", r)
	}
}

func TestBeside(t *testing.T) {
	out := rect{X: 100, Width: 1920, Height: 1080}
	left := placement{rect: rect{X: 100 + margin, Y: 500, Width: 480, Height: 270}}
	right := placement{rect: rect{X: 100 + 1920 - margin - 300, Y: 10, Width: 300, Height: 169}}
	if got, want := beside([]placement{left, right}, out), (rect{X: 100 + 480 + 2*margin, Width: 1920 - 480 - 2*margin, Height: 1080}); got != want {
		t.Errorf("one side only: got %+v, want %+v", got, want)
	}
	if got, want := beside([]placement{right}, out), (rect{X: 100, Width: 1920 - 300 - 2*margin, Height: 1080}); got != want {
		t.Errorf("right: got %+v, want %+v", got, want)
	}
	toast := right
	toast.rect.Width = 900
	toast.overlay = true
	if got, want := beside([]placement{left, toast}, out), (rect{X: 100 + 480 + 2*margin, Width: 1920 - 480 - 2*margin, Height: 1080}); got != want {
		t.Errorf("overlay ignored: got %+v, want %+v", got, want)
	}
	if got := beside(nil, out); got != out {
		t.Errorf("no windows: %+v", got)
	}
	wide := []placement{{rect: rect{X: 100 + margin, Width: 1400, Height: 700}}}
	if got := beside(wide, out); got != out {
		t.Errorf("too wide to leave room: %+v", got)
	}
}
