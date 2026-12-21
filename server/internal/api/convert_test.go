package api

import (
	"reflect"
	"testing"

	"github.com/Zoyhar/FamilyHub/server/internal/store"
)

// nilLists reports the lists of a response that would be sent as null instead of [].
func nilLists(t *testing.T, at string, v reflect.Value) {
	t.Helper()
	switch v.Kind() {
	case reflect.Pointer:
		if !v.IsNil() {
			nilLists(t, at, v.Elem())
		}
	case reflect.Struct:
		for i := range v.NumField() {
			if v.Type().Field(i).IsExported() {
				nilLists(t, at+"."+v.Type().Field(i).Name, v.Field(i))
			}
		}
	case reflect.Slice:
		if v.IsNil() {
			t.Errorf("%s is null: the web app can't iterate over it", at)
		}
		for i := range v.Len() {
			nilLists(t, at+"[]", v.Index(i))
		}
	}
}

// Whatever the store leaves out, the API sends every list, if only an empty one.
func TestListsAreNeverNull(t *testing.T) {
	for name, res := range map[string]any{
		"empty sync": toSyncResponse(store.SyncResult{}),
		"sync": toSyncResponse(store.SyncResult{
			Lists:     []store.ListSnapshot{{}},
			Calendars: []store.Calendar{{Events: []store.Event{{}}}},
			Results:   []store.MutationResult{{}},
		}),
		"me":        toMe(store.Me{}),
		"person":    toPerson(store.Person{}),
		"household": toHousehold(store.Household{}),
		"group":     toGroup(store.Group{}),
	} {
		nilLists(t, name, reflect.ValueOf(res))
	}
}
