// Package tmpl executes agent-authored Go text/templates that produce
// Markdown. Templates get Sprig (minus functions that read the environment,
// touch the network or burn CPU) plus where, sortBy, groupBy and tz. Time
// comes from an injected clock so output is deterministic in tests.
//
// Errors are the text/template messages, which carry the line number
// ("template: template:3: function \"x\" not defined").
package tmpl

import (
	"errors"
	"fmt"
	"strings"
	"text/template"
	"time"
	_ "time/tzdata" // tz must work on devices without /usr/share/zoneinfo

	"github.com/Masterminds/sprig/v3"
)

// MaxOutput is the largest template output accepted, in bytes. A screen
// is 800x480; anything near this is a runaway loop.
const MaxOutput = 256 << 10

// maxRange caps until/untilStep/seq so a template cannot allocate huge
// slices on a small device.
const maxRange = 10000

// Options configures one execution.
type Options struct {
	// Now supplies the current time (sprig's now). Defaults to time.Now.
	// Its location is the server timezone that date formats in.
	Now func() time.Time
}

// Execute runs src against data and returns the produced Markdown.
func Execute(src string, data any, opts Options) (string, error) {
	t, err := template.New("template").Funcs(funcMap(opts)).Parse(src)
	if err != nil {
		return "", err
	}
	w := &limitWriter{max: MaxOutput}
	if err := t.Execute(w, data); err != nil {
		if errors.Is(err, errTooLarge) {
			return "", errTooLarge
		}
		return "", err
	}
	return w.b.String(), nil
}

// removed are Sprig functions templates must not have: env/expandenv would
// leak secrets such as the API token, getHostByName does DNS, and the rest
// are CPU-heavy on a Pi Zero.
var removed = []string{
	"env", "expandenv", "getHostByName",
	"genPrivateKey", "genCA", "genCAWithKey", "genSelfSignedCert", "genSelfSignedCertWithKey",
	"genSignedCert", "genSignedCertWithKey", "bcrypt", "htpasswd", "derivePassword",
	"encryptAES", "decryptAES", "randBytes",
}

func funcMap(opts Options) template.FuncMap {
	now := opts.Now
	if now == nil {
		now = time.Now
	}
	fm := sprig.TxtFuncMap()
	for _, k := range removed {
		delete(fm, k)
	}
	fm["now"] = now
	fm["date"] = date
	fm["tz"] = tz
	fm["where"] = where
	fm["sortBy"] = sortBy
	fm["groupBy"] = groupBy
	untilStep := fm["untilStep"].(func(int, int, int) []int)
	fm["until"] = func(n int) ([]int, error) {
		if n > maxRange || n < -maxRange {
			return nil, fmt.Errorf("until %d: at most %d items", n, maxRange)
		}
		return untilStep(0, n, sign(n)), nil
	}
	fm["untilStep"] = func(start, stop, step int) ([]int, error) {
		if step != 0 && (stop-start)/step > maxRange {
			return nil, fmt.Errorf("untilStep: at most %d items", maxRange)
		}
		return untilStep(start, stop, step), nil
	}
	seq := fm["seq"].(func(...int) string)
	fm["seq"] = func(p ...int) (string, error) {
		lo, hi := 1, 0
		switch len(p) {
		case 1:
			hi = p[0]
		case 2:
			lo, hi = p[0], p[1]
		case 3:
			lo, hi = p[0], p[2]
		}
		if hi-lo > maxRange || lo-hi > maxRange {
			return "", fmt.Errorf("seq: at most %d items", maxRange)
		}
		return seq(p...), nil
	}
	return fm
}

func sign(n int) int {
	if n < 0 {
		return -1
	}
	return 1
}

// tz converts t to the named IANA zone: {{ now | tz "Europe/Paris" }}.
func tz(name string, t any) (time.Time, error) {
	tt, err := toTime(t)
	if err != nil {
		return time.Time{}, err
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return tt, err
	}
	return tt.In(loc), nil
}

// date formats t in its own zone (sprig's date converts to the process
// zone, which would make output depend on how the service was started).
func date(layout string, t any) (string, error) {
	tt, err := toTime(t)
	if err != nil {
		return "", err
	}
	return tt.Format(layout), nil
}

// toTime accepts a time.Time, *time.Time, RFC 3339 string or Unix seconds.
func toTime(v any) (time.Time, error) {
	switch t := v.(type) {
	case time.Time:
		return t, nil
	case *time.Time:
		if t == nil {
			return time.Time{}, errors.New("nil time")
		}
		return *t, nil
	case string:
		return time.Parse(time.RFC3339, t)
	case int:
		return time.Unix(int64(t), 0).UTC(), nil
	case int64:
		return time.Unix(t, 0).UTC(), nil
	case float64:
		return time.Unix(int64(t), 0).UTC(), nil
	}
	return time.Time{}, fmt.Errorf("not a time: %T", v)
}

var errTooLarge = fmt.Errorf("template output exceeds %d KB; bound list lengths in the template", MaxOutput>>10)

type limitWriter struct {
	b   strings.Builder
	max int
}

func (w *limitWriter) Write(p []byte) (int, error) {
	if w.b.Len()+len(p) > w.max {
		return 0, errTooLarge
	}
	return w.b.Write(p)
}
