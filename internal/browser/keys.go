package browser

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	keyNameEnter      = "Enter"
	keyNameTab        = "Tab"
	keyNameEscape     = "Escape"
	keyNameBackspace  = "Backspace"
	keyNameDelete     = "Delete"
	keyNameArrowLeft  = "ArrowLeft"
	keyNameArrowUp    = "ArrowUp"
	keyNameArrowRight = "ArrowRight"
	keyNameArrowDown  = "ArrowDown"
	keyNameHome       = "Home"
	keyNameEnd        = "End"
	keyNamePageUp     = "PageUp"
	keyNamePageDown   = "PageDown"
	keyNameInsert     = "Insert"
	keyNameShift      = "Shift"
	keyNameControl    = "Control"
	keyNameAlt        = "Alt"
	keyNameMeta       = "Meta"
	editSelectAll     = "selectAll"
)

type browserKey struct {
	key, code string
	virtual   int
}

var namedKeys = func() map[string]browserKey {
	keys := map[string]browserKey{
		keyNameEnter:      {keyNameEnter, keyNameEnter, 13},
		keyNameTab:        {keyNameTab, keyNameTab, 9},
		keyNameEscape:     {keyNameEscape, keyNameEscape, 27},
		keyNameBackspace:  {keyNameBackspace, keyNameBackspace, 8},
		keyNameDelete:     {keyNameDelete, keyNameDelete, 46},
		"Space":           {" ", "Space", 32},
		keyNameArrowLeft:  {keyNameArrowLeft, keyNameArrowLeft, 37},
		keyNameArrowUp:    {keyNameArrowUp, keyNameArrowUp, 38},
		keyNameArrowRight: {keyNameArrowRight, keyNameArrowRight, 39},
		keyNameArrowDown:  {keyNameArrowDown, keyNameArrowDown, 40},
		keyNameHome:       {keyNameHome, keyNameHome, 36},
		keyNameEnd:        {keyNameEnd, keyNameEnd, 35},
		keyNamePageUp:     {keyNamePageUp, keyNamePageUp, 33},
		keyNamePageDown:   {keyNamePageDown, keyNamePageDown, 34},
		keyNameInsert:     {keyNameInsert, keyNameInsert, 45},
		keyNameShift:      {keyNameShift, "ShiftLeft", 16},
		keyNameControl:    {keyNameControl, "ControlLeft", 17},
		keyNameAlt:        {keyNameAlt, "AltLeft", 18},
		keyNameMeta:       {keyNameMeta, "MetaLeft", 91},
	}
	for i := 1; i <= 24; i++ {
		name := "F" + strconv.Itoa(i)
		keys[name] = browserKey{name, name, 111 + i}
	}
	return keys
}()

func lookupKey(name string) (browserKey, bool) {
	if key, ok := namedKeys[name]; ok {
		return key, true
	}
	if utf8.RuneCountInString(name) != 1 {
		return browserKey{key: name}, false
	}
	if name == " " {
		return namedKeys["Space"], true
	}
	key := browserKey{key: name}
	if len(name) == 1 {
		upper := strings.ToUpper(name)
		switch {
		case upper >= "A" && upper <= "Z":
			key.code = "Key" + upper
			key.virtual = int(upper[0])
		case name >= "0" && name <= "9":
			key.code = "Digit" + name
			key.virtual = int(name[0])
		default:
			const plain = ";=,-./`[\\]'"
			const shifted = ":+<_>?~{|}\""
			i := strings.Index(plain, name)
			if i < 0 {
				i = strings.Index(shifted, name)
			}
			if i >= 0 {
				key.code = []string{
					"Semicolon", "Equal", "Comma", "Minus", "Period", "Slash",
					"Backquote", "BracketLeft", "Backslash", "BracketRight", "Quote",
				}[i]
				key.virtual = []int{186, 187, 188, 189, 190, 191, 192, 219, 220, 221, 222}[i]
			} else if n := strings.Index(")!@#$%^&*(", name); n >= 0 {
				key.code = "Digit" + strconv.Itoa(n)
				key.virtual = 48 + n
			}
		}
	}
	return key, true
}

// Reject unlisted names in the release after Browser Quality.
func keyWarning(name string) string {
	if _, ok := lookupKey(name); ok {
		return ""
	}
	return fmt.Sprintf(
		"The key name %q is deprecated. Use one character or Enter, Tab, Escape, Backspace, Delete, Space, "+
			"ArrowUp, ArrowDown, ArrowLeft, ArrowRight, Home, End, PageUp, PageDown, Insert, "+
			"Shift, Control, Alt, Meta or F1 to F24.",
		capChars(name, 80),
	)
}

func pressKey(r ActRequest, modifiers int, call func(string, any) error) error {
	key, known := lookupKey(r.Key)
	for _, kind := range []string{cdpKeyDown, cdpKeyUp} {
		params := map[string]any{fieldType: kind, fieldKey: key.key, fieldModifiers: modifiers}
		if known {
			params["code"] = key.code
			params["windowsVirtualKeyCode"] = key.virtual
			if kind == cdpKeyDown && modifiers&7 == 0 {
				if key.key == keyNameEnter {
					params[fieldText] = "\r"
				} else if utf8.RuneCountInString(key.key) == 1 {
					params[fieldText] = key.key
				}
			}
		}
		if err := call(cdpDispatchKeyEvent, params); err != nil {
			return err
		}
	}
	return nil
}
