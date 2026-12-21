package cmd

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justmiles/epd/lib/daemon/daemontest"
)

// cli runs the epd CLI in-process against a server.
type cli struct {
	t     *testing.T
	h     *daemontest.Harness
	token string
}

func newCLI(t *testing.T, opts ...daemontest.Option) *cli {
	h := daemontest.New(t, opts...)
	return &cli{t: t, h: h, token: h.Token}
}

// run executes the CLI with --server/--token pointing at the harness.
func (c *cli) run(stdin string, args ...string) (string, error) {
	c.t.Helper()
	return runCLI(stdin, append([]string{"--server", c.h.URL, "--token", c.token}, args...)...)
}

// ok runs the CLI and fails the test on error.
func (c *cli) ok(args ...string) string {
	c.t.Helper()
	out, err := c.run("", args...)
	if err != nil {
		c.t.Fatalf("epd %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return out
}

func runCLI(stdin string, args ...string) (string, error) {
	root := newRootCmd()
	var out bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func writeFile(t *testing.T, name, content string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func wantContains(t *testing.T, got string, wants ...string) {
	t.Helper()
	for _, w := range wants {
		if !strings.Contains(got, w) {
			t.Fatalf("output %q does not contain %q", got, w)
		}
	}
}

func decodePNG(t *testing.T, path string) image.Rectangle {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return img.Bounds()
}

func TestPushFileThenScreenGet(t *testing.T) {
	c := newCLI(t)
	md := writeFile(t, "notice.md", "# Build passed")

	out := c.ok("push", md, "--title", "CI", "--ttl", "10m", "--refresh", "full")
	wantContains(t, out, "push", `"CI"`, "history", "until")

	out = c.ok("screen", "get")
	wantContains(t, out, "push", `"CI"`, "800x480")

	frame := filepath.Join(t.TempDir(), "frame.png")
	c.ok("screen", "get", "-o", frame)
	if b := decodePNG(t, frame); b.Dx() != 800 || b.Dy() != 480 {
		t.Fatalf("frame is %v", b)
	}
}

func TestPushFromStdin(t *testing.T) {
	c := newCLI(t)
	out, err := c.run("# from stdin", "push", "--title", "piped")
	if err != nil {
		t.Fatal(err, out)
	}
	wantContains(t, out, `"piped"`)

	var hist struct {
		Entries []struct{ Title string } `json:"entries"`
	}
	c.h.REST(t, "GET", "/api/v1/history", nil).JSON(t, &hist)
	if len(hist.Entries) != 1 || hist.Entries[0].Title != "piped" {
		t.Fatalf("history = %+v", hist)
	}
}

func TestTokenAuth(t *testing.T) {
	c := newCLI(t, daemontest.WithToken("s3cret"))
	c.ok("clear")

	c.token = "wrong"
	_, err := c.run("", "clear")
	if err == nil || !strings.Contains(err.Error(), "bearer token") || !strings.Contains(err.Error(), "401") {
		t.Fatalf("wrong token: %v", err)
	}

	// Configuration from the environment.
	t.Setenv("EPD_SERVER", c.h.URL)
	t.Setenv("EPD_API_TOKEN", "s3cret")
	if out, err := runCLI("", "screen", "get"); err != nil {
		t.Fatalf("env config: %v\n%s", err, out)
	}
}

func TestOverflowErrorShowsPixels(t *testing.T) {
	c := newCLI(t)
	md := writeFile(t, "tall.md", strings.Repeat("# line\n\n", 60))
	_, err := c.run("", "push", md)
	if err == nil || !strings.Contains(err.Error(), "overflow") || !strings.Contains(err.Error(), "px") {
		t.Fatalf("overflow push: %v", err)
	}
}

func TestImageAndClear(t *testing.T) {
	c := newCLI(t)
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewGray(image.Rect(0, 0, 40, 20))); err != nil {
		t.Fatal(err)
	}
	pic := writeFile(t, "pic.png", buf.String())

	wantContains(t, c.ok("image", pic, "--title", "pic", "--no-dither"), "push", `"pic"`)
	wantContains(t, c.ok("clear"), "clear")

	if _, err := c.run("", "image", filepath.Join(t.TempDir(), "missing.png")); err == nil {
		t.Fatal("missing image file should fail")
	}
}

func TestHistoryAndReshow(t *testing.T) {
	c := newCLI(t)
	c.ok("push", writeFile(t, "a.md", "# A"), "--title", "alpha")
	c.ok("push", writeFile(t, "b.md", "# B"), "--title", "beta")

	var hist struct {
		Entries []struct{ ID, Title string } `json:"entries"`
	}
	c.h.REST(t, "GET", "/api/v1/history", nil).JSON(t, &hist)
	alpha := hist.Entries[1].ID

	out := c.ok("history")
	wantContains(t, out, alpha, "alpha", "beta")
	if strings.Index(out, "beta") > strings.Index(out, "alpha") {
		t.Fatalf("history should list newest first:\n%s", out)
	}

	wantContains(t, c.ok("reshow", alpha, "--ttl", "5m"), `"alpha"`, "until")

	_, err := c.run("", "reshow", "nope")
	if err == nil || !strings.Contains(err.Error(), "404") {
		t.Fatalf("reshow unknown: %v", err)
	}
}

func TestBaselineCommands(t *testing.T) {
	c := newCLI(t)
	tall := writeFile(t, "tall.md", strings.Repeat("# tall\n\n", 60))
	img := filepath.Join(t.TempDir(), "preview.png")
	out := c.ok("baseline", "preview", tall, "-o", img)
	wantContains(t, out, "overflow", "px")
	if b := decodePNG(t, img); b.Dy() <= 480 {
		t.Fatalf("preview of overflowing content is %v, want taller than the panel", b)
	}

	wantContains(t, c.ok("baseline", "preview", writeFile(t, "ok.md", "# fits")), "fits")

	_, err := c.run("", "baseline", "save", "home", tall)
	if err == nil || !strings.Contains(err.Error(), "px") {
		t.Fatalf("saving an overflowing baseline: %v", err)
	}

	out, err = c.run("# Home", "baseline", "save", "home", "-")
	if err != nil {
		t.Fatal(err, out)
	}
	wantContains(t, out, "home")

	wantContains(t, c.ok("baseline", "activate", "home"), "baseline")
	out = c.ok("baseline", "list")
	wantContains(t, out, "home", "*")

	c.ok("baseline", "delete", "home")
	if out := c.ok("baseline", "list"); strings.Contains(out, "home") {
		t.Fatalf("deleted baseline still listed:\n%s", out)
	}
}

func TestProviderCommands(t *testing.T) {
	c := newCLI(t)
	out := c.ok("provider", "set", "tasks", "--type", "http_json",
		"--config", `{"url":"http://127.0.0.1:1/tasks"}`, "--secret", "token=hunter2")
	wantContains(t, out, "tasks", "http_json")
	if strings.Contains(out, "hunter2") {
		t.Fatalf("secret echoed: %s", out)
	}

	cfg := writeFile(t, "cfg.json", `{"url":"http://127.0.0.1:1/other"}`)
	c.ok("provider", "set", "other", "--type", "http_json", "--config", "@"+cfg)

	out = c.ok("provider", "list")
	wantContains(t, out, "tasks", "other", "http_json", "token")
	if strings.Contains(out, "hunter2") {
		t.Fatalf("secret listed: %s", out)
	}

	out = c.ok("provider", "data", "tasks")
	var data map[string]any
	if err := json.Unmarshal([]byte(out), &data); err != nil || data["name"] != "tasks" {
		t.Fatalf("provider data is not the server JSON: %v\n%s", err, out)
	}

	c.ok("provider", "delete", "tasks")
	if _, err := c.run("", "provider", "data", "tasks"); err == nil {
		t.Fatal("data of a deleted provider should fail")
	}

	if _, err := c.run("", "provider", "set", "bad", "--type", "http_json", "--secret", "novalue"); err == nil {
		t.Fatal("--secret without = should fail")
	}
}

func TestScheduleAndSettingsCommands(t *testing.T) {
	c := newCLI(t)
	c.ok("baseline", "save", "day", writeFile(t, "day.md", "# Day"))

	sched := writeFile(t, "schedule.json", `{"rules":[{"baseline":"day","days":["mon"],"start":"08:00","end":"20:00"}],"default":"day"}`)
	wantContains(t, c.ok("schedule", "set", sched), `"default": "day"`)
	wantContains(t, c.ok("schedule", "get"), `"start": "08:00"`)

	out := c.ok("settings", "set", "timezone=America/Chicago", "render_interval=5m", "refresh.full_every=5")
	wantContains(t, out, `"timezone": "America/Chicago"`, `"full_every": 5`)
	wantContains(t, c.ok("settings", "get"), `"timezone": "America/Chicago"`, `"render_interval": "5m0s"`)

	_, err := c.run("", "settings", "set", "timezone=Mars/Base")
	if err == nil || !strings.Contains(err.Error(), "400") {
		t.Fatalf("bad timezone: %v", err)
	}
	if _, err := c.run("", "settings", "set", "timezone"); err == nil {
		t.Fatal("settings set without = should fail")
	}
}
