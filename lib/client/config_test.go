package client_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/justmiles/epd/lib/client"
	"github.com/justmiles/epd/lib/daemon/daemontest"
)

func TestBaselineLifecycle(t *testing.T) {
	h := daemontest.New(t)
	c := client.New(h.URL, "")

	pv, err := c.PreviewBaseline(ctx, strings.Repeat("# tall\n\n", 60))
	if err != nil {
		t.Fatal(err)
	}
	if pv.OverflowPx <= 0 || len(pv.PNG) == 0 {
		t.Fatalf("preview = overflow %d, %d bytes", pv.OverflowPx, len(pv.PNG))
	}

	saved, err := c.SaveBaseline(ctx, "home", "# Home")
	if err != nil {
		t.Fatal(err)
	}
	if saved.Baseline.Name != "home" {
		t.Fatalf("saved = %+v", saved)
	}

	st, err := c.ActivateBaseline(ctx, "home")
	if err != nil {
		t.Fatal(err)
	}
	if st.Kind != "baseline" {
		t.Fatalf("status after activate = %+v", st)
	}

	list, err := c.Baselines(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if list.Active != "home" || len(list.Baselines) != 1 || list.Baselines[0].Template != "# Home" {
		t.Fatalf("list = %+v", list)
	}

	if list, err = c.DeleteBaseline(ctx, "home"); err != nil || len(list.Baselines) != 0 {
		t.Fatalf("delete: %+v, %v", list, err)
	}
	var apiErr *client.APIError
	if _, err := c.ActivateBaseline(ctx, "home"); !errors.As(err, &apiErr) || apiErr.StatusCode != 404 {
		t.Fatalf("activate deleted: %v", err)
	}
}

func TestProviderLifecycleRedactsSecrets(t *testing.T) {
	h := daemontest.New(t)
	c := client.New(h.URL, "")

	tok := "hunter2"
	p, err := c.SetProvider(ctx, client.ProviderSet{
		Name:    "tasks",
		Type:    "http_json",
		Config:  json.RawMessage(`{"url":"http://127.0.0.1:1/tasks"}`),
		Secrets: map[string]*string{"token": &tok},
	})
	if err != nil {
		t.Fatal(err)
	}
	if p.Name != "tasks" || p.Secrets["token"] != "set" {
		t.Fatalf("set = %+v", p)
	}

	list, err := c.Providers(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Providers) != 1 || len(list.Types) == 0 {
		t.Fatalf("list = %+v", list)
	}

	data, err := c.ProviderData(ctx, "tasks")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"name":"tasks"`) {
		t.Fatalf("data = %s", data)
	}

	if _, err := c.DeleteProvider(ctx, "tasks"); err != nil {
		t.Fatal(err)
	}
	var apiErr *client.APIError
	if _, err := c.ProviderData(ctx, "tasks"); !errors.As(err, &apiErr) || apiErr.StatusCode != 404 {
		t.Fatalf("data after delete: %v", err)
	}
}

func TestScheduleAndSettings(t *testing.T) {
	h := daemontest.New(t)
	c := client.New(h.URL, "")
	if _, err := c.SaveBaseline(ctx, "day", "# Day"); err != nil {
		t.Fatal(err)
	}

	sched, err := c.SetSchedule(ctx, json.RawMessage(`{"rules":[{"baseline":"day","start":"08:00","end":"20:00"}],"default":"day"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(sched), `"default":"day"`) {
		t.Fatalf("schedule = %s", sched)
	}
	if got, err := c.Schedule(ctx); err != nil || !strings.Contains(string(got), `"baseline":"day"`) {
		t.Fatalf("get schedule = %s, %v", got, err)
	}

	set, err := c.SetSettings(ctx, map[string]any{"timezone": "America/Chicago", "refresh": map[string]any{"full_every": 5}})
	if err != nil {
		t.Fatal(err)
	}
	got, err := c.Settings(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range [][]byte{set, got} {
		if !strings.Contains(string(s), `"timezone":"America/Chicago"`) || !strings.Contains(string(s), `"full_every":5`) {
			t.Fatalf("settings = %s", s)
		}
	}

	var apiErr *client.APIError
	if _, err := c.SetSettings(ctx, map[string]any{"timezone": "Mars/Base"}); !errors.As(err, &apiErr) || apiErr.StatusCode != 400 {
		t.Fatalf("bad timezone: %v", err)
	}
}
