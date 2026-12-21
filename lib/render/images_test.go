package render_test

import (
	"strings"
	"testing"

	"github.com/justmiles/epd/lib/icons"
	"github.com/justmiles/epd/lib/render"
)

func TestGoldenIconRendersAtRequestedWidth(t *testing.T) {
	r := render.New()

	res, err := r.Markdown("![sun](icon:clear-day){width=64}", 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	ink := inkBounds(res.Frame)
	if ink.Dx() > 64 || ink.Dx() < 56 {
		t.Fatalf("icon ink is %dpx wide, want about 64", ink.Dx())
	}
	assertGolden(t, "icon-clear-day-64", res.Frame)
}

func TestGoldenEveryBundledIconRenders(t *testing.T) {
	r := render.New()
	var md strings.Builder
	for _, name := range icons.Names() {
		md.WriteString("![" + name + "](icon:" + name + "){width=48} ")
	}

	res, err := r.Markdown(md.String(), 800, 480)
	if err != nil {
		t.Fatal(err)
	}

	if n := len(icons.Names()); n < 21 {
		t.Fatalf("icon set has %d names, want weather + status + arrows (21)", n)
	}
	assertGolden(t, "icon-set", res.Frame)
}

func TestUnknownIconIsAClearError(t *testing.T) {
	r := render.New()

	_, err := r.Markdown("![x](icon:no-such-icon)", 800, 480)

	if err == nil || !strings.Contains(err.Error(), `unknown icon "no-such-icon"`) {
		t.Fatalf("err = %v, want unknown icon error", err)
	}
}
