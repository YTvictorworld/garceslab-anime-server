package catalogcache

import (
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
)

// keyOf builds the cache key of a request from its parameters: nil pointers are null, pointers
// are read, lists of ids and of plain strings (genres, tags) are sorted (their order doesn't
// change AniList's answer; the order of other lists, like sorts, does and is kept), and the
// parts are written as a JSON array, so every parameter keeps its place ("" and nil, or [1,2]
// and 1-2, never share a key).
func keyOf(parts ...any) string {
	norm := make([]any, len(parts))
	for i, p := range parts {
		norm[i] = normalize(p)
	}
	b, err := json.Marshal(norm)
	if err != nil {
		return fmt.Sprint(norm...) // not reached: the parts are plain values
	}
	return string(b)
}

func normalize(p any) any {
	v := reflect.ValueOf(p)
	if !v.IsValid() {
		return nil
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		return normalize(v.Elem().Interface())
	case reflect.Slice:
		if v.IsNil() {
			return nil
		}
		items := make([]string, 0, v.Len())
		for i := 0; i < v.Len(); i++ {
			item := normalize(v.Index(i).Interface())
			if item == nil {
				continue
			}
			items = append(items, fmt.Sprint(item))
		}
		if setLike(v.Type().Elem()) {
			sort.Strings(items)
		}
		return items
	default:
		return p
	}
}

// setLike: a list of these is a set for AniList (ids, genres, tags).
func setLike(t reflect.Type) bool {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	return t == reflect.TypeFor[int]() || t == reflect.TypeFor[string]()
}
