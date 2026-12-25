package cli

import (
	"fmt"
	"maps"
	"reflect"
	"slices"
	"strings"
)

// A config file may have a key this CLI does not know: a typing mistake, or a setting of a newer Servera.
// Left out silently, half of the file would be applied and the plan would say that everything matches it.

// unknownKey is the sentence about a key that is not among the known ones of its place in the file.
func unknownKey(where, key string, known []string) string {
	known = slices.DeleteFunc(slices.Clone(known), func(k string) bool { return strings.HasPrefix(k, "$") })
	hint := "There are " + strings.Join(known, ", ")
	if near := slices.MinFunc(known, func(a, b string) int { return typos(key, a) - typos(key, b) }); typos(key, near) <= max(1, len(near)/3) {
		hint = "Did you mean " + near + "?"
	} else {
		hint += "."
	}
	return fmt.Sprintf("%s is not a key this CLI knows. %s A newer one may know it: run servera upgrade", under(where, key), hint)
}

func under(where, key string) string {
	if where == "" {
		return key
	}
	return where + "." + key
}

// typos counts the letters to add, remove or change to make one word of another.
func typos(a, b string) int {
	a, b = strings.ToLower(a), strings.ToLower(b)
	row := make([]int, len(b)+1)
	for j := range row {
		row[j] = j
	}
	for i := range len(a) {
		before := row[0]
		row[0] = i + 1
		for j := range len(b) {
			change := before
			if a[i] != b[j] {
				change++
			}
			before = row[j+1]
			row[j+1] = min(change, before+1, row[j]+1)
		}
	}
	return row[len(b)]
}

// unknownIn says which key of v has no field in t, the type it is read into; "" when each has one. A
// service's config is open: the server knows its keys.
func unknownIn(v any, t reflect.Type, where string) string {
	switch t.Kind() {
	case reflect.Struct:
		m, _ := v.(map[string]any)
		var known []string
		for i := range t.NumField() {
			name, _, _ := strings.Cut(t.Field(i).Tag.Get("json"), ",")
			known = append(known, name)
		}
		for _, k := range slices.Sorted(maps.Keys(m)) {
			// In any case, as encoding/json reads them.
			i := slices.IndexFunc(known, func(name string) bool { return strings.EqualFold(name, k) })
			if i < 0 {
				return unknownKey(where, k, known)
			}
			if said := unknownIn(m[k], t.Field(i).Type, under(where, k)); said != "" {
				return said
			}
		}
	case reflect.Map:
		m, _ := v.(map[string]any)
		for _, k := range slices.Sorted(maps.Keys(m)) {
			if said := unknownIn(m[k], t.Elem(), under(where, k)); said != "" {
				return said
			}
		}
	case reflect.Slice:
		list, _ := v.([]any)
		for i, e := range list {
			if said := unknownIn(e, t.Elem(), fmt.Sprintf("%s[%d]", where, i)); said != "" {
				return said
			}
		}
	}
	return ""
}
