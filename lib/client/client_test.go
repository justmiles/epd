package client_test

import (
	"bytes"
	"context"
	"errors"
	"image"
	"image/png"
	"strings"
	"testing"

	"github.com/justmiles/epd/lib/client"
	"github.com/justmiles/epd/lib/daemon/daemontest"
)

var ctx = context.Background()

func TestPushMarkdownWithToken(t *testing.T) {
	h := daemontest.New(t, daemontest.WithToken("s3cret"))
	c := client.New(h.URL, "s3cret")

	st, err := c.PushMarkdown(ctx, client.MarkdownPush{Template: "# Hello", Title: "greeting", TTL: "10m"})
	if err != nil {
		t.Fatal(err)
	}
	if st.Kind != "push" || st.Title != "greeting" || st.ExpiresAt == nil || st.HistoryID == "" {
		t.Fatalf("status = %+v", st)
	}
}

func TestWrongTokenIsAnAPIError(t *testing.T) {
	h := daemontest.New(t, daemontest.WithToken("s3cret"))
	_, err := client.New(h.URL, "nope").Status(ctx)
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != 401 {
		t.Fatalf("err = %v, want 401 APIError", err)
	}
	if !strings.Contains(err.Error(), "bearer token") {
		t.Fatalf("error %q should carry the server message", err)
	}
}

func TestOverflowErrorCarriesPixels(t *testing.T) {
	h := daemontest.New(t)
	tall := strings.Repeat("# line\n\n", 60)
	_, err := client.New(h.URL, "").PushMarkdown(ctx, client.MarkdownPush{Template: tall})
	var apiErr *client.APIError
	if !errors.As(err, &apiErr) || apiErr.OverflowPx <= 0 {
		t.Fatalf("err = %v, want overflow APIError", err)
	}
	if !strings.Contains(err.Error(), "px") {
		t.Fatalf("error %q should mention the overflow in px", err)
	}
}

func testPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewGray(image.Rect(0, 0, w, h))
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestPushImageClearAndDisplay(t *testing.T) {
	h := daemontest.New(t)
	c := client.New(h.URL, "")

	st, err := c.PushImage(ctx, client.ImagePush{PNG: testPNG(t, 100, 50), Title: "pic", Refresh: "full"})
	if err != nil {
		t.Fatal(err)
	}
	if st.Kind != "push" || st.Title != "pic" {
		t.Fatalf("status = %+v", st)
	}

	if st, err = c.Clear(ctx, "test"); err != nil || st.Kind != "clear" {
		t.Fatalf("clear: %+v, %v", st, err)
	}

	frame, err := c.Display(ctx)
	if err != nil {
		t.Fatal(err)
	}
	img, err := png.Decode(bytes.NewReader(frame))
	if err != nil {
		t.Fatal(err)
	}
	if b := img.Bounds(); b.Dx() != 800 || b.Dy() != 480 {
		t.Fatalf("frame is %v, want 800x480", b)
	}
}

func TestHistoryAndReshow(t *testing.T) {
	h := daemontest.New(t)
	c := client.New(h.URL, "")
	first, err := c.PushMarkdown(ctx, client.MarkdownPush{Template: "# one", Title: "one"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := c.PushMarkdown(ctx, client.MarkdownPush{Template: "# two", Title: "two"}); err != nil {
		t.Fatal(err)
	}

	hist, err := c.History(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(hist) != 2 || hist[0].Title != "two" || hist[1].ID != first.HistoryID {
		t.Fatalf("history = %+v", hist)
	}

	st, err := c.Reshow(ctx, first.HistoryID, "5m")
	if err != nil {
		t.Fatal(err)
	}
	if st.Title != "one" || st.ExpiresAt == nil {
		t.Fatalf("reshow status = %+v", st)
	}

	var apiErr *client.APIError
	if _, err := c.Reshow(ctx, "nope", ""); !errors.As(err, &apiErr) || apiErr.StatusCode != 404 {
		t.Fatalf("reshow unknown: %v", err)
	}
}
