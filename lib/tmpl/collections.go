package tmpl

import (
	"fmt"
	"reflect"
	"sort"
	"strings"
	"time"
)

// Collection functions for provider data (decoded JSON: []any of
// map[string]any). Each takes the list last so they chain in pipelines:
//
//	{{ range .tasks | where "status" "open" | sortBy "-priority" | groupBy "project" }}
//
// Keys may be dotted paths ("meta.tag"). Missing fields are nil.

// where returns the items whose field equals value. Numbers compare by
// value across types (JSON's float64 equals a template's int).
func where(key string, value any, list any) ([]any, error) {
	items, err := toList(list)
	if err != nil {
		return nil, fmt.Errorf("where: %w", err)
	}
	out := []any{}
	for _, it := range items {
		if equal(field(it, key), value) {
			out = append(out, it)
		}
	}
	return out, nil
}

// sortBy returns a copy sorted by field, ascending; prefix the key with
// "-" for descending. Numbers sort numerically, times chronologically,
// everything else as strings; items missing the field sort last. The sort
// is stable.
func sortBy(key string, list any) ([]any, error) {
	items, err := toList(list)
	if err != nil {
		return nil, fmt.Errorf("sortBy: %w", err)
	}
	desc := strings.HasPrefix(key, "-")
	key = strings.TrimPrefix(key, "-")
	out := append([]any(nil), items...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := field(out[i], key), field(out[j], key)
		if a == nil || b == nil {
			return a != nil && b == nil // nil last in both directions
		}
		if desc {
			return less(b, a)
		}
		return less(a, b)
	})
	return out, nil
}

// groupBy splits items by field into groups {key, items}, in order of each
// key's first appearance (so a preceding sortBy controls group order).
func groupBy(key string, list any) ([]map[string]any, error) {
	items, err := toList(list)
	if err != nil {
		return nil, fmt.Errorf("groupBy: %w", err)
	}
	out := []map[string]any{}
	index := map[string]int{}
	for _, it := range items {
		k := field(it, key)
		id := fmt.Sprint(k)
		i, ok := index[id]
		if !ok {
			i = len(out)
			index[id] = i
			out = append(out, map[string]any{"key": k, "items": []any{}})
		}
		out[i]["items"] = append(out[i]["items"].([]any), it)
	}
	return out, nil
}

func toList(v any) ([]any, error) {
	if v == nil {
		return nil, nil
	}
	if l, ok := v.([]any); ok {
		return l, nil
	}
	rv := reflect.ValueOf(v)
	if rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return nil, fmt.Errorf("want a list, got %T", v)
	}
	out := make([]any, rv.Len())
	for i := range out {
		out[i] = rv.Index(i).Interface()
	}
	return out, nil
}

// field looks up a dotted path in maps (string keys) and structs.
func field(v any, path string) any {
	for _, k := range strings.Split(path, ".") {
		if v == nil {
			return nil
		}
		if m, ok := v.(map[string]any); ok {
			v = m[k]
			continue
		}
		rv := reflect.Indirect(reflect.ValueOf(v))
		switch rv.Kind() {
		case reflect.Map:
			if rv.Type().Key().Kind() != reflect.String {
				return nil
			}
			e := rv.MapIndex(reflect.ValueOf(k).Convert(rv.Type().Key()))
			if !e.IsValid() {
				return nil
			}
			v = e.Interface()
		case reflect.Struct:
			f := rv.FieldByName(k)
			if !f.IsValid() || !f.CanInterface() {
				return nil
			}
			v = f.Interface()
		default:
			return nil
		}
	}
	return v
}

func number(v any) (float64, bool) {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return float64(rv.Int()), true
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return float64(rv.Uint()), true
	case reflect.Float32, reflect.Float64:
		return rv.Float(), true
	}
	return 0, false
}

func equal(a, b any) bool {
	if x, ok := number(a); ok {
		if y, ok := number(b); ok {
			return x == y
		}
	}
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return fmt.Sprint(a) == fmt.Sprint(b)
}

func less(a, b any) bool {
	if x, ok := number(a); ok {
		if y, ok := number(b); ok {
			return x < y
		}
	}
	if x, ok := a.(time.Time); ok {
		if y, ok := b.(time.Time); ok {
			return x.Before(y)
		}
	}
	return fmt.Sprint(a) < fmt.Sprint(b)
}
