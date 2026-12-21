package providers_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/justmiles/epd/lib/providers"
)

// A slow upstream fetch must not block (or deadlock) list_providers, and
// both must complete once the upstream answers.
func TestListDuringSlowFetchDoesNotDeadlock(t *testing.T) {
	arrived := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	releaseUpstream := func() { once.Do(func() { close(release) }) }
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		select {
		case arrived <- struct{}{}:
		default:
		}
		<-release
		_, _ = w.Write([]byte(`{"token": "hunter2"}`))
	}))
	defer up.Close()
	defer releaseUpstream()

	reg, err := providers.Open(t.TempDir(), providers.Options{SkipFsync: true})
	if err != nil {
		t.Fatal(err)
	}
	secret := "hunter2"
	if _, err := reg.Set(providers.SetInput{
		Name: "slow", Type: "http_json",
		Config:  json.RawMessage(`{"url": "` + up.URL + `"}`),
		Secrets: map[string]*string{"tok": &secret},
	}, time.Now()); err != nil {
		t.Fatal(err)
	}

	got := make(chan providers.Snapshot, 1)
	go func() {
		s, _ := reg.Get(time.Now(), "slow")
		got <- s
	}()
	<-arrived

	listed := make(chan []providers.Summary, 1)
	go func() { listed <- reg.List() }()
	select {
	case l := <-listed:
		if len(l) != 1 || l[0].Name != "slow" {
			t.Fatalf("List = %+v", l)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("List blocked behind a slow upstream fetch")
	}

	releaseUpstream()
	select {
	case s := <-got:
		b, _ := json.Marshal(s.Data)
		if string(b) != `{"token":"[redacted]"}` {
			t.Fatalf("data = %s, want the secret redacted", b)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("Get deadlocked after the upstream answered")
	}
}
