package ui

import (
	"fmt"
	"sort"

	"charm.land/huh/v2"
)

func newMetaFormCreate(n int) *huh.Form {
	fields := make([]huh.Field, 0, n*2)
	for i := range n {
		fields = append(fields,
			huh.NewInput().Key(fmt.Sprintf("meta_key_%d", i)).Title(fmt.Sprintf("Ключ %d", i+1)),
			huh.NewInput().Key(fmt.Sprintf("meta_value_%d", i)).Title(fmt.Sprintf("Значение %d", i+1)),
		)
	}
	return newForm(huh.NewGroup(fields...))
}

func newMetaFormEdit(meta map[string]string, total int) *huh.Form {
	keys := make([]string, 0, len(meta))
	for k := range meta {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	fields := make([]huh.Field, 0, total)
	for i, k := range keys {
		vv := meta[k]
		fields = append(fields,
			huh.NewInput().Key(fmt.Sprintf("meta_value_%d", i)).Title(k).Value(&vv),
		)
	}
	for i := len(keys); i < total; i++ {
		fields = append(fields,
			huh.NewInput().Key(fmt.Sprintf("meta_key_%d", i)).Title(fmt.Sprintf("Новый ключ %d", i+1)),
			huh.NewInput().Key(fmt.Sprintf("meta_value_%d", i)).Title(fmt.Sprintf("Значение %d", i+1)),
		)
	}
	return newForm(huh.NewGroup(fields...))
}
