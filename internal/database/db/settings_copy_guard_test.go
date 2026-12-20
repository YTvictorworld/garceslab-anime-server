package db_test

import (
	"reflect"
	"seanime/internal/database/db"
	"seanime/internal/database/models"
	"testing"
)

// Guard for #331: copySettings must share no pointer, slice or map with the settings it copies,
// or a caller that changes its copy changes the cached settings every other reader holds. The
// test fills every exported pointer, slice and map of models.Settings, at any depth, by
// reflection, so a section or list added later that copySettings forgets fails here.
func TestCopySettingsSharesNothingWithTheOriginal(t *testing.T) {
	orig := &models.Settings{}
	fillReferences(reflect.ValueOf(orig).Elem())

	cp := db.CopySettings(orig)
	if cp == orig {
		t.Fatal("copySettings returned the original")
	}
	var shared []string
	findShared(reflect.ValueOf(orig).Elem(), reflect.ValueOf(cp).Elem(), "Settings", &shared)
	for _, path := range shared {
		t.Errorf("%s is shared between the copy and the original", path)
	}
	if !reflect.DeepEqual(orig, cp) {
		t.Error("the copy doesn't hold the same values as the original")
	}
}

// fillReferences sets every exported pointer, slice and map in v (a settable struct) to a new
// non-empty value, recursively.
func fillReferences(v reflect.Value) {
	switch v.Kind() {
	case reflect.Struct:
		for i := 0; i < v.NumField(); i++ {
			if v.Type().Field(i).IsExported() {
				fillReferences(v.Field(i))
			}
		}
	case reflect.Pointer:
		if v.IsNil() {
			v.Set(reflect.New(v.Type().Elem()))
		}
		fillReferences(v.Elem())
	case reflect.Slice:
		v.Set(reflect.MakeSlice(v.Type(), 1, 1))
		fillReferences(v.Index(0))
	case reflect.Map:
		m := reflect.MakeMap(v.Type())
		key := reflect.New(v.Type().Key()).Elem()
		val := reflect.New(v.Type().Elem()).Elem()
		fillReferences(val)
		m.SetMapIndex(key, val)
		v.Set(m)
	}
}

// findShared appends the path of every pointer, slice or map that a and b share.
func findShared(a, b reflect.Value, path string, shared *[]string) {
	switch a.Kind() {
	case reflect.Struct:
		for i := 0; i < a.NumField(); i++ {
			f := a.Type().Field(i)
			if f.IsExported() {
				findShared(a.Field(i), b.Field(i), path+"."+f.Name, shared)
			}
		}
	case reflect.Pointer:
		if a.IsNil() || b.IsNil() {
			return
		}
		if a.Pointer() == b.Pointer() {
			*shared = append(*shared, path)
			return
		}
		findShared(a.Elem(), b.Elem(), path, shared)
	case reflect.Slice:
		if a.Len() == 0 || b.Len() == 0 {
			return
		}
		if a.Pointer() == b.Pointer() {
			*shared = append(*shared, path)
			return
		}
		for i := 0; i < a.Len() && i < b.Len(); i++ {
			findShared(a.Index(i), b.Index(i), path+"[]", shared)
		}
	case reflect.Map:
		if a.IsNil() || b.IsNil() {
			return
		}
		if a.Pointer() == b.Pointer() {
			*shared = append(*shared, path)
		}
	}
}
