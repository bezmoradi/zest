package tui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

const (
	keysArrows    = "↑↓"
	keysMove      = "↑↓ to move"
	keysScroll    = "↑↓ to scroll"
	keysAllMove   = "↑↓ PgUp PgDn Home End to move"
	keysPages     = "PgUp PgDn to scroll"
	keysAllScroll = "↑↓ PgUp PgDn Home End to scroll"
	keysFilter    = "type to filter"
	keysChoose    = keysEnterTo + "choose"
	keysGoOn      = keysEnterTo + "go on"
	keysSave      = keysEnterTo + "save"
	keysChange    = keysEnterTo + "change"
	keysNewKey    = "K to change the key"
	keysRemove    = "X to remove"
	keysEnterTo   = "Enter to "
	keysToInput   = keysEnterTo + "put it in the input"
	keysClose     = "Esc to close"
	keysBack      = "Esc to go back"
	keysClear     = "Esc to clear"
	keysStopIt    = "X to stop"
	keysStop      = "Esc to stop"
	keysStopRun   = "Ctrl+C to stop"

	keysOpenWork    = "Enter opens it"
	keysToMainModel = "Enter sends to the main model"
	keysStopAnswer  = "Ctrl+C stops the answer"
	keysClearText   = "Ctrl+C clears your text"
	keysStopBuilder = "Ctrl+C stops the builder"
	keysQuitAtOnce  = "Ctrl+C quits Zest at once"
	stoppingAnswer  = "stopping the answer"

	keysPick      = keysMove + separator + keysChoose
	keysPickShort = "↑↓" + separator + "Enter"
	keysPickBack  = keysPick + separator + keysBack
	keysPickClose = keysPick + separator + keysClose
	keysNextBack  = keysGoOn + separator + keysBack
	keysSaveBack  = keysSave + separator + keysBack
	keysSavingNow = "saving"
	keysWorking   = "working"
	keysSaving    = keysSavingNow + separator + keysStop
)

func strokeOf(k tea.KeyPressMsg) string {
	stroke := k.Keystroke()
	key := strings.TrimPrefix(stroke, "shift+")
	if letter, size := utf8.DecodeRuneInString(key); size == len(key) && unicode.IsLetter(letter) {
		return string(unicode.ToLower(letter))
	}
	return stroke
}
