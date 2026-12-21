package providers

import (
	"slices"
	"testing"

	"github.com/justmiles/epd/lib/icons"
)

// Every condition code either backend can send maps to a name the icon:
// scheme can draw.
func TestEveryWeatherCodeMapsToAnIconName(t *testing.T) {
	names := icons.Names()
	for code := -1; code <= 1000; code++ {
		for _, day := range []bool{true, false} {
			if n := wmoIcon(code, day); !slices.Contains(names, n) {
				t.Errorf("wmoIcon(%d, %v) = %q, not an icon name", code, day, n)
			}
			if n := owmIcon(code, day); !slices.Contains(names, n) {
				t.Errorf("owmIcon(%d, %v) = %q, not an icon name", code, day, n)
			}
		}
	}
}

func TestDayAndNightVariants(t *testing.T) {
	for _, tc := range []struct {
		got, want string
	}{
		{wmoIcon(0, false), "clear-night"},
		{wmoIcon(2, false), "partly-cloudy-night"},
		{wmoIcon(81, true), "showers-day"},
		{wmoIcon(66, true), "sleet"},
		{wmoIcon(1234, true), "cloudy"},
		{owmIcon(800, false), "clear-night"},
		{owmIcon(802, false), "partly-cloudy-night"},
		{owmIcon(521, false), "showers-night"},
		{owmIcon(511, true), "sleet"},
		{owmIcon(601, true), "snow"},
		{owmIcon(741, true), "fog"},
		{owmIcon(211, true), "thunderstorm"},
	} {
		if tc.got != tc.want {
			t.Errorf("got %q, want %q", tc.got, tc.want)
		}
	}
}
