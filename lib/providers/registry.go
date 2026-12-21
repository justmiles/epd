// Package providers supplies live data to templates: a registry of named
// provider instances, each of a registered type (http_json, weather), with
// a per-instance cache and write-only secrets.
//
// The registry is the only thing the daemon talks to:
//
//	reg, _ := providers.Open(stateDir, providers.Options{...})
//	reg.Set(name, type, config, secrets)   // set_provider
//	reg.TemplateData(now)                  // template data keyed by instance name
//	reg.Get(now, name)                     // one instance's data (e.g. widget:weather)
//
// Caching: an instance's data is fetched when a render needs it and the
// cache is older than the instance's TTL. A failed fetch serves the last
// cached data flagged stale with the error; with no cache the instance has
// no data and only the error. Flags are visible to templates under
// {{ .providers.<name> }} (stale, error, fetched_at), and providers that
// return an object with inline flags (weather) carry stale/error inline.
//
// Secrets (secrets.go) are stored apart from config in a 0600 file and
// referenced from config as ${secrets.NAME}. Every value the registry
// returns (summaries, data, errors, logs) has secret values redacted.
package providers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// MetaKey is the template data key holding every instance's flags:
// {{ .providers.<name>.stale }}, .error, .fetched_at.
const MetaKey = "providers"

// fetchTimeout bounds one upstream fetch.
const fetchTimeout = 15 * time.Second

// Provider is one configured instance's fetcher.
type Provider interface {
	// Fetch retrieves fresh data. The result must be JSON-like
	// (map[string]any, []any, string, float64, bool, nil).
	Fetch(ctx context.Context, env Env) (any, error)
	// TTL is how long fetched data stays fresh.
	TTL() time.Duration
}

// inlineFlags is implemented by providers whose data is an object that
// carries "stale" and "error" keys itself (weather).
type inlineFlags interface{ InlineFlags() bool }

// Env is what a provider may use while fetching.
type Env struct {
	HTTP      *http.Client
	Endpoints Endpoints
	// Now is the (possibly fake) current time.
	Now time.Time
	// Secret returns one of the instance's secrets.
	Secret func(name string) (string, bool)
}

// Factory builds a provider from its JSON config. Config problems are
// returned as errors; the registry reports them as *ArgError.
type Factory func(config json.RawMessage) (Provider, error)

var (
	typesMu sync.RWMutex
	types   = map[string]Factory{}
)

// RegisterType adds a provider type. Built-in types register in init.
func RegisterType(name string, f Factory) {
	typesMu.Lock()
	defer typesMu.Unlock()
	types[name] = f
}

// Types lists the registered provider types.
func Types() []string {
	typesMu.RLock()
	defer typesMu.RUnlock()
	out := make([]string, 0, len(types))
	for n := range types {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func factory(name string) (Factory, bool) {
	typesMu.RLock()
	defer typesMu.RUnlock()
	f, ok := types[name]
	return f, ok
}

// Endpoints are the upstream base URLs (no trailing slash). Zero fields
// use the public services; tests point them at httptest servers.
type Endpoints struct {
	OpenMeteo      string // forecast API, default https://api.open-meteo.com
	Geocoding      string // Open-Meteo geocoding, default https://geocoding-api.open-meteo.com
	OpenWeatherMap string // default https://api.openweathermap.org
}

func (e Endpoints) withDefaults() Endpoints {
	if e.OpenMeteo == "" {
		e.OpenMeteo = "https://api.open-meteo.com"
	}
	if e.Geocoding == "" {
		e.Geocoding = "https://geocoding-api.open-meteo.com"
	}
	if e.OpenWeatherMap == "" {
		e.OpenWeatherMap = "https://api.openweathermap.org"
	}
	return e
}

// Options configures a Registry.
type Options struct {
	HTTPClient *http.Client
	Endpoints  Endpoints
	// Reserved names cannot be used for instances (e.g. "time").
	Reserved []string
	// SkipFsync skips fsync on writes (tests only).
	SkipFsync bool
	// Logf logs (already redacted) messages; defaults to no logging.
	Logf func(format string, args ...any)
}

// ArgError is a caller mistake (bad name, type or config).
type ArgError struct{ Msg string }

func (e *ArgError) Error() string { return e.Msg }

// NotFoundError is an unknown instance name.
type NotFoundError struct{ Name string }

func (e *NotFoundError) Error() string {
	return fmt.Sprintf("no provider %q; call list_providers for configured names", e.Name)
}

// definition is one instance's persisted config (providers.json).
type definition struct {
	Type      string          `json:"type"`
	Config    json.RawMessage `json:"config"`
	UpdatedAt time.Time       `json:"updated_at"`
}

type instance struct {
	name string
	def  definition
	prov Provider

	// Lock order: fetchMu, then Registry.mu, then mu. mu is only held
	// briefly and never while taking Registry.mu or fetching upstream.
	fetchMu sync.Mutex // serializes fetches (held across the upstream call)

	mu        sync.Mutex // guards below
	data      any
	hasData   bool
	fetchedAt time.Time
	err       string // last fetch error (redacted); "" after a success
	errAt     time.Time
}

// Registry is the set of configured provider instances.
type Registry struct {
	files    *files
	opts     Options
	reserved map[string]bool

	mu        sync.Mutex // guards instances and secrets
	instances map[string]*instance
	secrets   secretRecord
}

const (
	providersFile = "providers.json"
)

var nameRE = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// Open loads the registry persisted under dir.
func Open(dir string, opts Options) (*Registry, error) {
	if opts.HTTPClient == nil {
		opts.HTTPClient = http.DefaultClient
	}
	opts.Endpoints = opts.Endpoints.withDefaults()
	if opts.Logf == nil {
		opts.Logf = func(string, ...any) {}
	}
	r := &Registry{
		files:     &files{dir: dir, noSync: opts.SkipFsync},
		opts:      opts,
		reserved:  map[string]bool{MetaKey: true},
		instances: map[string]*instance{},
		secrets:   secretRecord{},
	}
	for _, n := range opts.Reserved {
		r.reserved[n] = true
	}
	var errs []error
	if _, err := r.files.readJSON(secretsFile, &r.secrets); err != nil {
		errs = append(errs, err)
	}
	if r.secrets == nil {
		r.secrets = secretRecord{}
	}
	defs := map[string]definition{}
	if _, err := r.files.readJSON(providersFile, &defs); err != nil {
		errs = append(errs, err)
	}
	for name, d := range defs {
		f, ok := factory(d.Type)
		if !ok {
			errs = append(errs, fmt.Errorf("provider %q: unknown type %q", name, d.Type))
			continue
		}
		p, err := f(d.Config)
		if err != nil {
			errs = append(errs, fmt.Errorf("provider %q: %v", name, err))
			continue
		}
		r.instances[name] = &instance{name: name, def: d, prov: p}
	}
	return r, errors.Join(errs...)
}

// Summary describes an instance for list_providers / set_provider. Secret
// values are never included: each set secret shows as "set".
type Summary struct {
	Name      string            `json:"name"`
	Type      string            `json:"type"`
	Config    json.RawMessage   `json:"config"`
	Secrets   map[string]string `json:"secrets"`
	TTL       string            `json:"cache_ttl"`
	FetchedAt *time.Time        `json:"fetched_at,omitempty"`
	Stale     bool              `json:"stale"`
	Error     string            `json:"error,omitempty"`
	ErrorAt   *time.Time        `json:"error_at,omitempty"`
}

// SetInput is the set_provider argument set. In Secrets, a non-empty value
// sets a secret, an empty value (or null) deletes it, and omitted names are
// kept.
type SetInput struct {
	Name    string             `json:"name"`
	Type    string             `json:"type"`
	Config  json.RawMessage    `json:"config"`
	Secrets map[string]*string `json:"secrets"`
}

var secretNameRE = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]{0,63}$`)

// Set creates or replaces an instance. Its cache is dropped, so the next
// render fetches fresh data.
func (r *Registry) Set(in SetInput, now time.Time) (Summary, error) {
	if !nameRE.MatchString(in.Name) {
		return Summary{}, &ArgError{fmt.Sprintf(
			"provider name %q: use 1-32 lowercase letters, digits or '_', starting with a letter (it becomes {{ .%s }} in templates)", in.Name, in.Name)}
	}
	if r.reserved[in.Name] {
		return Summary{}, &ArgError{fmt.Sprintf("provider name %q is reserved", in.Name)}
	}
	f, ok := factory(in.Type)
	if !ok {
		return Summary{}, &ArgError{fmt.Sprintf("unknown provider type %q; available: %s", in.Type, strings.Join(Types(), ", "))}
	}
	cfg := in.Config
	if len(cfg) == 0 || string(cfg) == "null" {
		cfg = json.RawMessage("{}")
	}
	for k := range in.Secrets {
		if !secretNameRE.MatchString(k) {
			return Summary{}, &ArgError{fmt.Sprintf("secret name %q: use letters, digits or '_'", k)}
		}
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	p, err := f(cfg)
	if err != nil {
		return Summary{}, &ArgError{r.redactLocked(fmt.Sprintf("%s config: %v", in.Type, err))}
	}
	compact, err := compactJSON(cfg)
	if err != nil {
		return Summary{}, &ArgError{fmt.Sprintf("config: %v", err)}
	}

	prevSecrets := r.secrets.clone()
	if len(in.Secrets) > 0 {
		s := r.secrets[in.Name]
		if s == nil {
			s = map[string]string{}
		}
		for k, v := range in.Secrets {
			if v == nil || *v == "" {
				delete(s, k)
			} else {
				s[k] = *v
			}
		}
		if len(s) == 0 {
			delete(r.secrets, in.Name)
		} else {
			r.secrets[in.Name] = s
		}
		if err := r.files.writeSecrets(r.secrets); err != nil {
			r.secrets = prevSecrets
			return Summary{}, fmt.Errorf("store secrets: %w", err)
		}
	}

	prev, existed := r.instances[in.Name]
	inst := &instance{name: in.Name, def: definition{Type: in.Type, Config: compact, UpdatedAt: now}, prov: p}
	r.instances[in.Name] = inst
	if err := r.persistLocked(); err != nil {
		if existed {
			r.instances[in.Name] = prev
		} else {
			delete(r.instances, in.Name)
		}
		return Summary{}, fmt.Errorf("store providers: %w", err)
	}
	return r.summaryLocked(inst), nil
}

// Delete removes an instance and its secrets.
func (r *Registry) Delete(name string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	inst, ok := r.instances[name]
	if !ok {
		return &NotFoundError{name}
	}
	delete(r.instances, name)
	if err := r.persistLocked(); err != nil {
		r.instances[name] = inst
		return fmt.Errorf("store providers: %w", err)
	}
	if _, ok := r.secrets[name]; ok {
		delete(r.secrets, name)
		if err := r.files.writeSecrets(r.secrets); err != nil {
			return fmt.Errorf("store secrets: %w", err)
		}
	}
	return nil
}

// List summarises every instance, sorted by name.
func (r *Registry) List() []Summary {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []Summary{}
	for _, inst := range r.instances {
		out = append(out, r.summaryLocked(inst))
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// Snapshot is one instance's data as templates see it.
type Snapshot struct {
	Name      string     `json:"name"`
	Type      string     `json:"type"`
	FetchedAt *time.Time `json:"fetched_at,omitempty"`
	Stale     bool       `json:"stale"`
	Error     string     `json:"error,omitempty"`
	// Data is the cached data (nil when nothing was ever fetched).
	Data    any  `json:"data"`
	HasData bool `json:"-"`
}

// Get returns one instance's data, fetching it first if the cache is
// missing or older than the TTL. A failed fetch is reported in the
// snapshot (Stale/Error), never as an error; the only error is an unknown
// name. Secret values in the data are redacted (when it is cached).
func (r *Registry) Get(now time.Time, name string) (Snapshot, error) {
	r.mu.Lock()
	inst, ok := r.instances[name]
	r.mu.Unlock()
	if !ok {
		return Snapshot{}, &NotFoundError{name}
	}
	return r.refresh(inst, now), nil
}

// TemplateData returns every instance's data keyed by instance name, plus
// the flags of all instances under MetaKey, and one warning per instance
// whose last fetch failed. Instances that never fetched successfully are
// absent (or, for inline-flag providers, an object holding only the flags).
func (r *Registry) TemplateData(now time.Time) (data map[string]any, warnings []string) {
	r.mu.Lock()
	insts := make([]*instance, 0, len(r.instances))
	for _, inst := range r.instances {
		insts = append(insts, inst)
	}
	r.mu.Unlock()
	sort.Slice(insts, func(i, j int) bool { return insts[i].name < insts[j].name })

	data = map[string]any{}
	meta := map[string]any{}
	for _, inst := range insts {
		s := r.refresh(inst, now)
		flags := map[string]any{"stale": s.Stale, "error": s.Error, "fetched_at": nil}
		if s.FetchedAt != nil {
			flags["fetched_at"] = *s.FetchedAt
		}
		meta[inst.name] = flags
		if s.HasData {
			data[inst.name] = s.Data
		} else if _, ok := inst.prov.(inlineFlags); ok {
			data[inst.name] = map[string]any{"stale": true, "error": s.Error}
		}
		if s.Error != "" {
			if s.HasData {
				warnings = append(warnings, fmt.Sprintf("provider %q: showing stale data from %s: %s",
					inst.name, s.FetchedAt.Format(time.RFC3339), s.Error))
			} else {
				warnings = append(warnings, fmt.Sprintf("provider %q has no data: %s", inst.name, s.Error))
			}
		}
	}
	data[MetaKey] = meta
	return data, warnings
}

// refresh returns the instance's snapshot, fetching if the cache is stale.
func (r *Registry) refresh(inst *instance, now time.Time) Snapshot {
	inst.fetchMu.Lock()
	defer inst.fetchMu.Unlock()
	inst.mu.Lock()
	due := !inst.hasData || !now.Before(inst.fetchedAt.Add(inst.prov.TTL()))
	inst.mu.Unlock()
	if due {
		r.fetch(inst, now)
	}
	inst.mu.Lock()
	defer inst.mu.Unlock()
	s := Snapshot{Name: inst.name, Type: inst.def.Type, HasData: inst.hasData, Data: inst.data, Error: inst.err}
	if inst.hasData {
		at := inst.fetchedAt
		s.FetchedAt = &at
		s.Stale = inst.err != ""
		if _, ok := inst.prov.(inlineFlags); ok {
			s.Data = withFlags(inst.data, s.Stale, inst.err)
		}
	}
	return s
}

// fetch fetches fresh data. Caller holds inst.fetchMu but neither r.mu nor
// inst.mu: the secrets and the redactor are snapshotted under r.mu up
// front, and inst.mu is taken only to store the result.
func (r *Registry) fetch(inst *instance, now time.Time) {
	r.mu.Lock()
	secrets := map[string]string{}
	for k, v := range r.secrets[inst.name] {
		secrets[k] = v
	}
	rep := r.redactorLocked()
	r.mu.Unlock()
	ctx, cancel := context.WithTimeout(context.Background(), fetchTimeout)
	defer cancel()
	env := Env{
		HTTP:      r.opts.HTTPClient,
		Endpoints: r.opts.Endpoints,
		Now:       now,
		Secret:    func(n string) (string, bool) { v, ok := secrets[n]; return v, ok },
	}
	v, err := inst.prov.Fetch(ctx, env)
	if err != nil {
		msg := rep.Replace(err.Error())
		inst.mu.Lock()
		inst.err, inst.errAt = msg, now
		inst.mu.Unlock()
		r.opts.Logf("provider %q: fetch failed: %s", inst.name, msg)
		return
	}
	// Cache redacted: templates, the panel and every read path only ever
	// see "[redacted]" where an upstream echoed a secret.
	data := redactWith(rep, v)
	inst.mu.Lock()
	inst.data, inst.hasData, inst.fetchedAt = data, true, now
	inst.err, inst.errAt = "", time.Time{}
	inst.mu.Unlock()
}

func (r *Registry) summaryLocked(inst *instance) Summary {
	s := Summary{
		Name: inst.name, Type: inst.def.Type, Config: inst.def.Config,
		Secrets: map[string]string{}, TTL: inst.prov.TTL().String(),
	}
	for k := range r.secrets[inst.name] {
		s.Secrets[k] = "set"
	}
	inst.mu.Lock()
	defer inst.mu.Unlock()
	if inst.hasData {
		at := inst.fetchedAt
		s.FetchedAt = &at
		s.Stale = inst.err != ""
	}
	if inst.err != "" {
		at := inst.errAt
		s.Error, s.ErrorAt = inst.err, &at
	}
	return s
}

func (r *Registry) persistLocked() error {
	defs := make(map[string]definition, len(r.instances))
	for n, inst := range r.instances {
		defs[n] = inst.def
	}
	return r.files.writeJSON(providersFile, defs, 0o600)
}

// withFlags returns a copy of an object with stale/error set.
func withFlags(v any, stale bool, errMsg string) any {
	m, ok := v.(map[string]any)
	if !ok {
		return v
	}
	out := make(map[string]any, len(m)+2)
	for k, x := range m {
		out[k] = x
	}
	out["stale"], out["error"] = stale, errMsg
	return out
}

func compactJSON(raw json.RawMessage) (json.RawMessage, error) {
	var v map[string]any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, errors.New("config must be a JSON object")
	}
	return json.Marshal(v)
}
