package settings

import (
	"reflect"
	"strings"

	"gopkg.in/ini.v1"
)

// A list setting is a slice field. app.ini stores it as one key holding a
// comma separated value or, with allowshadow, as one key per element.
//
// ini.v1 writes nothing for an empty slice and maps nothing from a key without
// a value. On its own it can therefore not save a list as empty: ReflectFrom
// leaves the elements stored before in app.ini, and the next load brings them
// back. A list saved empty is stored as its key without a value instead, and
// such a key loads as an empty list, also for a list whose default has
// elements. Only a missing key leaves a list at its default. Every save
// writes an empty list this way, so a list that has or gets a default with
// elements reads an empty list as that default through a getter, as
// Ingress.GetAllowedBackends does.

type listSetting struct {
	section string
	name    string
	field   reflect.Value
	shadows bool
}

// listSettings returns every list setting written to app.ini.
func listSettings() []listSetting {
	var lists []listSetting
	for _, target := range settingsTargets() {
		value := reflect.ValueOf(target.ptr).Elem()
		for i := 0; i < value.NumField(); i++ {
			field := value.Type().Field(i)
			name := iniFieldName(field)
			if name == "" || !field.IsExported() || field.Type.Kind() != reflect.Slice {
				continue
			}
			lists = append(lists, listSetting{
				section: target.name,
				name:    name,
				field:   value.Field(i),
				shadows: strings.Contains(field.Tag.Get("ini"), "allowshadow"),
			})
		}
	}
	return lists
}

// clearEmptyListKeys removes the stored elements of every list setting that is
// empty, so that ReflectFrom leaves its key without a value.
func clearEmptyListKeys(conf *ini.File) {
	for _, list := range listSettings() {
		if list.field.Len() > 0 {
			continue
		}
		section, err := conf.GetSection(list.section)
		if err != nil {
			continue
		}
		key, err := section.GetKey(list.name)
		if err != nil {
			continue
		}
		// ValueWithShadows skips empty values, so a key without a value of
		// its own but with a repeated one also holds a single value here.
		values := key.ValueWithShadows()
		if len(values) == 0 || (len(values) == 1 && values[0] == key.Value()) {
			// Clearing the value in place keeps the key where it is.
			key.SetValue("")
			continue
		}
		// The repeated keys of a list cannot be removed one by one;
		// ReflectFrom adds the key again.
		section.DeleteKey(list.name)
	}
}

// emptyListsStoredEmpty empties every list setting whose key conf stores
// without a value, which MapTo leaves as it is.
func emptyListsStoredEmpty(conf *ini.File) {
	for _, list := range listSettings() {
		section, err := conf.GetSection(list.section)
		if err != nil {
			continue
		}
		key, err := section.GetKey(list.name)
		if err != nil || !keyHoldsNoValue(key, list.shadows) {
			continue
		}
		list.field.Set(reflect.MakeSlice(list.field.Type(), 0, 0))
	}
}

// keyHoldsNoValue reports whether MapTo finds no element in key, reading the
// repeated keys only for a list that allows them.
func keyHoldsNoValue(key *ini.Key, shadows bool) bool {
	if shadows {
		return len(key.ValueWithShadows()) == 0
	}
	return key.String() == ""
}
