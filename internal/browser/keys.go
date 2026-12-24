package browser

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

type browserKey struct {
	key, code string
	virtual   int
}

var namedKeys = func() map[string]browserKey {
	keys := map[string]browserKey{
		"Enter":      {"Enter", "Enter", 13},
		"Tab":        {"Tab", "Tab", 9},
		"Escape":     {"Escape", "Escape", 27},
		"Backspace":  {"Backspace", "Backspace", 8},
		"Delete":     {"Delete", "Delete", 46},
		"Space":      {" ", "Space", 32},
		"ArrowLeft":  {"ArrowLeft", "ArrowLeft", 37},
		"ArrowUp":    {"ArrowUp", "ArrowUp", 38},
		"ArrowRight": {"ArrowRight", "ArrowRight", 39},
		"ArrowDown":  {"ArrowDown", "ArrowDown", 40},
		"Home":       {"Home", "Home", 36},
		"End":        {"End", "End", 35},
		"PageUp": {
			"PageUp",
			"PageUp",
			33,
		},
		"PageDown": {"PageDown", "PageDown", 34},
		"Insert":   {"Insert", "Insert", 45},
		"Shift":    {"Shift", "ShiftLeft", 16},
		"Control":  {"Control", "ControlLeft", 17},
		"Alt":      {"Alt", "AltLeft", 18},
		"Meta":     {"Meta", "MetaLeft", 91},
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
				key.code = []string{"Semicolon", "Equal", "Comma", "Minus", "Period", "Slash", "Backquote", "BracketLeft", "Backslash", "BracketRight", "Quote"}[i]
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
			"ArrowUp, ArrowDown, ArrowLeft, ArrowRight, Home, End, PageUp, PageDown, Insert, Shift, Control, Alt, Meta or F1 to F24.",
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
				if key.key == "Enter" {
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
