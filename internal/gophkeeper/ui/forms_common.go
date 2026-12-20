package ui

import (
	"charm.land/bubbles/v2/key"
	"charm.land/huh/v2"
)

func newForm(groups ...*huh.Group) *huh.Form {
	return huh.NewForm(groups...).
		WithWidth(40).
		WithShowHelp(true)
}

func filePickerKeyMap() *huh.KeyMap {
	km := huh.NewDefaultKeyMap()
	km.FilePicker.Back = key.NewBinding(
		key.WithKeys("h", "backspace", "left", "esc"),
		key.WithHelp("h", "back"),
	)
	return km
}
