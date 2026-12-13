package app

import "fyne.io/fyne/v2/internal/driver/mobile/event/key"

// Маски мета-состояния Android (android.view.KeyEvent AMETA_*): нажатые
// модификаторы приходят из AKeyEvent_getMetaState.
const (
	androidMetaShiftOn = 0x01
	androidMetaAltOn   = 0x02
	androidMetaCtrlOn  = 0x1000
	androidMetaMetaOn  = 0x10000
)

// androidKeyModifiers переводит мета-состояние Android в модификаторы
// события клавиши; по ним приложение отличает Shift+Tab от Tab на
// аппаратной клавиатуре.
func androidKeyModifiers(metaState int32) key.Modifiers {
	meta := uint32(metaState)
	var mods key.Modifiers
	if meta&androidMetaShiftOn != 0 {
		mods |= key.ModShift
	}
	if meta&androidMetaAltOn != 0 {
		mods |= key.ModAlt
	}
	if meta&androidMetaCtrlOn != 0 {
		mods |= key.ModControl
	}
	if meta&androidMetaMetaOn != 0 {
		mods |= key.ModMeta
	}
	return mods
}
