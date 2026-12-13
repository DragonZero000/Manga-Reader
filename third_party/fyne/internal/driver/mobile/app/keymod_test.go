package app

import (
	"testing"

	"fyne.io/fyne/v2/internal/driver/mobile/event/key"
)

// Shift+Tab с аппаратной клавиатуры Android приходит с мета-состоянием
// AMETA_SHIFT_ON; без переноса в Modifiers поле поиска видело обычный Tab.
func TestAndroidKeyModifiers(t *testing.T) {
	cases := []struct {
		meta int32
		want key.Modifiers
	}{
		{0, 0},
		{androidMetaShiftOn, key.ModShift},
		{androidMetaAltOn, key.ModAlt},
		{androidMetaCtrlOn, key.ModControl},
		{androidMetaMetaOn, key.ModMeta},
		{androidMetaShiftOn | androidMetaCtrlOn, key.ModShift | key.ModControl},
		{androidMetaShiftOn | androidMetaAltOn | androidMetaCtrlOn | androidMetaMetaOn,
			key.ModShift | key.ModAlt | key.ModControl | key.ModMeta},
		// биты, не относящиеся к модификаторам, игнорируются
		{0x04 /* AMETA_SYM_ON */, 0},
	}
	for _, c := range cases {
		if got := androidKeyModifiers(c.meta); got != c.want {
			t.Errorf("androidKeyModifiers(%#x) = %v, want %v", c.meta, got, c.want)
		}
	}
}
