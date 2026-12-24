package browser

// Blink applies editing commands after the page has had a chance to cancel
// the trusted keydown. Never issue the edit as a second page command.
func (msg *streamInput) keyParams(host string) map[string]any {
	command := msg.editingCommand(host)
	down := msg.Action == cdpRawKeyDown || msg.Action == cdpKeyDown
	params := map[string]any{
		fieldType: msg.Action, fieldKey: msg.Key, "code": msg.Code,
		"windowsVirtualKeyCode": msg.virtualKey(), fieldModifiers: msg.Modifiers, fieldText: msg.Text,
	}
	if down && command != "" {
		params["commands"] = []string{command}
	}
	if down && msg.Repeat {
		params["autoRepeat"] = true
	}
	if msg.Keypad || msg.Location == 3 {
		params["isKeypad"] = true
	} else if msg.Location == 1 || msg.Location == 2 {
		params["location"] = msg.Location
	}
	return params
}

const (
	keyAlt   = 1
	keyCtrl  = 2
	keyMeta  = 4
	keyShift = 8
)

func (msg *streamInput) editingCommand(host string) string {
	if msg.Platform != "mac" && msg.Platform != "linux" && msg.Platform != "windows" {
		return ""
	}
	code := msg.Code
	if code == "" {
		key, _ := lookupKey(msg.Key)
		code = key.code
	}
	primary := keyCtrl
	if msg.Platform == "mac" {
		primary = keyMeta
	}
	mods := msg.Modifiers &^ keyShift
	shift := msg.Modifiers & keyShift
	var command string
	if mods == primary {
		switch code {
		case "KeyA":
			if shift == 0 {
				command = "selectAll"
			}
		case "KeyZ":
			command = "undo"
			if shift != 0 {
				command = "redo"
			}
		case "KeyY":
			if shift == 0 && primary == keyCtrl {
				command = "redo"
			}
		}
		if command != "" {
			if host == "darwin" {
				msg.Modifiers = keyMeta | shift
				return command
			}
			msg.Modifiers = keyCtrl | shift
			return ""
		}
	}
	if msg.Platform != "mac" {
		return ""
	}
	switch mods {
	case keyAlt:
		switch code {
		case "ArrowLeft":
			command = "moveWordLeft"
		case "ArrowRight":
			command = "moveWordRight"
		case "Backspace":
			command = "deleteWordBackward"
		case "Delete":
			command = "deleteWordForward"
		}
		if command != "" && host != "darwin" {
			msg.Modifiers = keyCtrl | shift
			return ""
		}
	case keyMeta:
		switch code {
		case "ArrowLeft":
			command = "moveToBeginningOfLine"
		case "ArrowRight":
			command = "moveToEndOfLine"
		case "ArrowUp":
			command = "moveToBeginningOfDocument"
		case "ArrowDown":
			command = "moveToEndOfDocument"
		case "Backspace":
			command = "deleteToBeginningOfLine"
		}
	}
	if command != "" && shift != 0 && code != "Backspace" && code != "Delete" {
		command += "AndModifySelection"
	}
	return command
}
