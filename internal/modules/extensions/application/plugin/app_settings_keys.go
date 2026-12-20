package plugin

import (
	"fmt"
	"reflect"
	"seanime/internal/database/models"
	"strings"
)

// The settings a plugin writes are decoded with go-json, which matches JSON keys to fields
// without regard to case: "debrid.APIKEY" sets DebridSettings.ApiKey. The prompt's wording and
// redaction (and the "ask every time" rule for the debrid API key, #277) look at the keys as
// written, so a key spelled differently from its field could change a setting the prompt doesn't
// name, or show a secret. A plugin must spell every key exactly as the settings' JSON does.

// appSettingsRootFields lists the top level of the settings a plugin sees: the app settings' fields
// and the secondary roots. Built on each call: the extensions module keeps no package variables
// (refactor step S-18b), and it only runs when a plugin saves settings.
func appSettingsRootFields() map[string]reflect.Type {
	ret := jsonFields(reflect.TypeOf(models.Settings{}))
	ret[appSettingsMediastreamRoot] = reflect.TypeOf(models.MediastreamSettings{})
	ret[appSettingsTorrentstreamRoot] = reflect.TypeOf(models.TorrentstreamSettings{})
	ret[appSettingsDebridRoot] = reflect.TypeOf(models.DebridSettings{})
	return ret
}

// checkSettingKeys fails when a key of in (a plugin's settings input, from the root) matches a
// settings field only when case is ignored.
func checkSettingKeys(in map[string]interface{}) error {
	return checkKeys(in, appSettingsRootFields(), "")
}

func checkKeys(in map[string]interface{}, fields map[string]reflect.Type, prefix string) error {
	for key, value := range in {
		path := key
		if prefix != "" {
			path = prefix + "." + key
		}
		fieldType, exact := fields[key]
		if !exact {
			for name := range fields {
				if strings.EqualFold(name, key) {
					return fmt.Errorf("setting %q is spelled %q: use the exact name", path, joinPath(prefix, name))
				}
			}
			continue // unknown keys are ignored when decoding, as before
		}
		if sub, ok := value.(map[string]interface{}); ok {
			if t := structType(fieldType); t != nil {
				if err := checkKeys(sub, jsonFields(t), path); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func joinPath(prefix, name string) string {
	if prefix == "" {
		return name
	}
	return prefix + "." + name
}

func structType(t reflect.Type) reflect.Type {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct {
		return nil
	}
	return t
}

// jsonFields maps the JSON names of t's fields (embedded structs included) to their types.
func jsonFields(t reflect.Type) map[string]reflect.Type {
	ret := map[string]reflect.Type{}
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		tag := f.Tag.Get("json")
		name := strings.Split(tag, ",")[0]
		if f.Anonymous && name == "" {
			if st := structType(f.Type); st != nil {
				for k, v := range jsonFields(st) {
					ret[k] = v
				}
			}
			continue
		}
		if !f.IsExported() || name == "-" {
			continue
		}
		if name == "" {
			name = f.Name
		}
		ret[name] = f.Type
	}
	return ret
}

// checkSettingPath is checkSettingKeys for a write by path.
func checkSettingPath(path string, value interface{}) error {
	in := map[string]interface{}{}
	if err := setPath(in, path, value); err != nil {
		return err
	}
	return checkSettingKeys(in)
}
