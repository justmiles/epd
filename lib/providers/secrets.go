package providers

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

// Secrets are write-only: set through set_provider, stored in secrets.json
// (mode 0600, apart from providers.json), referenced from an instance's
// config as ${secrets.NAME}, and never returned. Anything the registry
// hands out passes through redact, which replaces every secret value
// (from any instance) with Redacted.

const secretsFile = "secrets.json"

// Redacted replaces secret values in anything the registry returns.
const Redacted = "[redacted]"

// secretRecord is secrets.json: instance name -> secret name -> value.
type secretRecord map[string]map[string]string

func (s secretRecord) clone() secretRecord {
	out := make(secretRecord, len(s))
	for n, m := range s {
		c := make(map[string]string, len(m))
		for k, v := range m {
			c[k] = v
		}
		out[n] = c
	}
	return out
}

// secretRef matches ${secrets.NAME} in config strings.
var secretRef = regexp.MustCompile(`\$\{secrets\.([A-Za-z_][A-Za-z0-9_]*)\}`)

// expandSecrets replaces ${secrets.NAME} references with secret values.
func expandSecrets(s string, env Env) (string, error) {
	var missing []string
	out := secretRef.ReplaceAllStringFunc(s, func(m string) string {
		name := secretRef.FindStringSubmatch(m)[1]
		v, ok := env.Secret(name)
		if !ok {
			missing = append(missing, name)
			return ""
		}
		return v
	})
	if len(missing) > 0 {
		return "", fmt.Errorf("secret %q is not set; set it with set_provider's secrets", missing[0])
	}
	return out, nil
}

// redactorLocked replaces every secret value (from any instance) with
// Redacted, including the forms it takes when JSON- or URL-escaped.
// Longer values go first so a secret containing another is replaced whole.
// Caller holds r.mu.
func (r *Registry) redactorLocked() *strings.Replacer {
	seen := map[string]bool{}
	var forms []string
	for _, m := range r.secrets {
		for _, v := range m {
			if v == "" {
				continue
			}
			cands := []string{v, url.QueryEscape(v), url.PathEscape(v)}
			if b, err := json.Marshal(v); err == nil {
				cands = append(cands, string(b[1:len(b)-1]))
			}
			for _, f := range cands {
				if f != "" && !seen[f] {
					seen[f] = true
					forms = append(forms, f)
				}
			}
		}
	}
	sort.Slice(forms, func(i, j int) bool { return len(forms[i]) > len(forms[j]) })
	pairs := make([]string, 0, 2*len(forms))
	for _, f := range forms {
		pairs = append(pairs, f, Redacted)
	}
	return strings.NewReplacer(pairs...)
}

func (r *Registry) redact(s string) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.redactLocked(s)
}

func (r *Registry) redactLocked(s string) string { return r.redactorLocked().Replace(s) }

// redactValue redacts secret values anywhere inside JSON-like data.
func (r *Registry) redactValue(v any) any {
	r.mu.Lock()
	rep := r.redactorLocked()
	r.mu.Unlock()
	return redactWith(rep, v)
}

func redactWith(rep *strings.Replacer, v any) any {
	switch t := v.(type) {
	case string:
		return rep.Replace(t)
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			out[rep.Replace(k)] = redactWith(rep, x)
		}
		return out
	case []any:
		out := make([]any, len(t))
		for i, x := range t {
			out[i] = redactWith(rep, x)
		}
		return out
	default:
		return v
	}
}

// files reads and atomically writes the registry's state files.
type files struct {
	dir    string
	noSync bool
}

// tmpPrefix matches the daemon store's, whose startup sweep removes
// debris from interrupted writes.
const tmpPrefix = ".tmp-"

func (f *files) readJSON(name string, v any) (bool, error) {
	data, err := os.ReadFile(filepath.Join(f.dir, name))
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("%s: %w", name, err)
	}
	return true, nil
}

func (f *files) writeSecrets(s secretRecord) error {
	return f.writeJSON(secretsFile, s, 0o600)
}

// writeJSON writes name atomically with the given permissions.
func (f *files) writeJSON(name string, v any, perm os.FileMode) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(f.dir, tmpPrefix+"*") // created 0600
	if err != nil {
		return err
	}
	name = filepath.Join(f.dir, name)
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(perm); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if !f.noSync {
		if err := tmp.Sync(); err != nil {
			tmp.Close()
			return err
		}
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmp.Name(), name); err != nil {
		return err
	}
	if f.noSync {
		return nil
	}
	d, err := os.Open(f.dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}
