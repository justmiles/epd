package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// http_json: fetch a JSON document and expose it as-is.
//
//	{"url": "https://host/api/tasks", "method": "GET",
//	 "headers": {"Authorization": "Bearer ${secrets.token}"},
//	 "body": "", "cache_ttl": "5m"}
//
// url, header values and body may reference secrets.

func init() { RegisterType("http_json", newHTTPJSON) }

const (
	defaultHTTPJSONTTL = 5 * time.Minute
	minTTL             = 10 * time.Second
	maxBody            = 4 << 20
)

type httpJSONConfig struct {
	URL      string            `json:"url"`
	Method   string            `json:"method"`
	Headers  map[string]string `json:"headers"`
	Body     string            `json:"body"`
	CacheTTL duration          `json:"cache_ttl"`
}

type httpJSON struct {
	cfg httpJSONConfig
	ttl time.Duration
}

func newHTTPJSON(raw json.RawMessage) (Provider, error) {
	var cfg httpJSONConfig
	if err := strictDecode(raw, &cfg); err != nil {
		return nil, err
	}
	if cfg.URL == "" {
		return nil, errors.New("url is required")
	}
	u, err := url.Parse(secretRef.ReplaceAllString(cfg.URL, "x"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("url %q: want an absolute http or https URL", cfg.URL)
	}
	cfg.Method = strings.ToUpper(cfg.Method)
	if cfg.Method == "" {
		cfg.Method = http.MethodGet
	}
	switch cfg.Method {
	case http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch:
	default:
		return nil, fmt.Errorf("method %q: want GET, POST, PUT or PATCH", cfg.Method)
	}
	ttl, err := cfg.CacheTTL.orDefault(defaultHTTPJSONTTL)
	if err != nil {
		return nil, err
	}
	return &httpJSON{cfg: cfg, ttl: ttl}, nil
}

func (p *httpJSON) TTL() time.Duration { return p.ttl }

func (p *httpJSON) Fetch(ctx context.Context, env Env) (any, error) {
	u, err := expandSecrets(p.cfg.URL, env)
	if err != nil {
		return nil, err
	}
	body, err := expandSecrets(p.cfg.Body, env)
	if err != nil {
		return nil, err
	}
	var rdr io.Reader
	if body != "" {
		rdr = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, p.cfg.Method, u, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/json")
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range p.cfg.Headers {
		if v, err = expandSecrets(v, env); err != nil {
			return nil, fmt.Errorf("header %s: %w", k, err)
		}
		req.Header.Set(k, v)
	}
	var out any
	if err := getJSON(env.HTTP, req, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// getJSON performs req and decodes a 2xx JSON response into v.
func getJSON(c *http.Client, req *http.Request, v any) error {
	resp, err := c.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBody+1))
	if err != nil {
		return fmt.Errorf("reading response: %w", err)
	}
	if len(data) > maxBody {
		return fmt.Errorf("response is larger than %d MB", maxBody>>20)
	}
	if resp.StatusCode/100 != 2 {
		snippet := strings.TrimSpace(string(data))
		if len(snippet) > 200 {
			snippet = snippet[:200] + "..."
		}
		return fmt.Errorf("HTTP %d from %s: %s", resp.StatusCode, req.URL.Host, snippet)
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("response from %s is not valid JSON: %v", req.URL.Host, err)
	}
	return nil
}

// strictDecode decodes a config object, rejecting unknown fields so typos
// are reported instead of silently ignored.
func strictDecode(raw json.RawMessage, v any) error {
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		return err
	}
	return nil
}

// duration is a config duration: a Go duration string ("90s", "15m") or a
// number of seconds.
type duration struct {
	d   time.Duration
	set bool
}

func (d *duration) UnmarshalJSON(b []byte) error {
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		return err
	}
	switch t := v.(type) {
	case nil:
		return nil
	case float64:
		d.d, d.set = time.Duration(t*float64(time.Second)), true
	case string:
		if strings.TrimSpace(t) == "" {
			return nil
		}
		x, err := time.ParseDuration(strings.TrimSpace(t))
		if err != nil {
			return fmt.Errorf("duration %q: want seconds or a duration like \"90s\", \"15m\"", t)
		}
		d.d, d.set = x, true
	default:
		return fmt.Errorf("duration: want seconds or a duration string")
	}
	return nil
}

func (d duration) orDefault(def time.Duration) (time.Duration, error) {
	if !d.set {
		return def, nil
	}
	if d.d < minTTL {
		return 0, fmt.Errorf("cache_ttl must be at least %s", minTTL)
	}
	return d.d, nil
}
