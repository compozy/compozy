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
	hostDarwin        = "darwin"
	viewerPlatformMac = "mac"

	keyAlt   = 1
	keyCtrl  = 2
	keyMeta  = 4
	keyShift = 8
)

func (msg *streamInput) editingCommand(host string) string {
	if msg.Platform != viewerPlatformMac && msg.Platform != "linux" && msg.Platform != "windows" {
		return ""
	}
	code := msg.Code
	if code == "" {
		key, _ := lookupKey(msg.Key)
		code = key.code
	}
	primary := keyCtrl
	if msg.Platform == viewerPlatformMac {
		primary = keyMeta
	}
	mods := msg.Modifiers &^ keyShift
	shift := msg.Modifiers & keyShift
	if mods == primary {
		if command := primaryEditCommand(code, primary, shift); command != "" {
			if host == hostDarwin {
				msg.Modifiers = keyMeta | shift
				return command
			}
			msg.Modifiers = keyCtrl | shift
			return ""
		}
	}
	if msg.Platform != viewerPlatformMac {
		return ""
	}
	return msg.macEditingCommand(host, code, mods, shift)
}

func primaryEditCommand(code string, primary, shift int) string {
	switch code {
	case "KeyA":
		if shift == 0 {
			return editSelectAll
		}
	case "KeyC":
		if shift == 0 {
			return inputCopy
		}
	case "KeyX":
		if shift == 0 {
			return "cut"
		}
	case "KeyZ":
		if shift != 0 {
			return "redo"
		}
		return "undo"
	case "KeyY":
		if shift == 0 && primary == keyCtrl {
			return "redo"
		}
	}
	return ""
}

func (msg *streamInput) macEditingCommand(host, code string, mods, shift int) string {
	var command string
	switch mods {
	case keyAlt:
		switch code {
		case keyNameArrowLeft:
			command = "moveWordLeft"
		case keyNameArrowRight:
			command = "moveWordRight"
		case keyNameBackspace:
			command = "deleteWordBackward"
		case keyNameDelete:
			command = "deleteWordForward"
		}
		if command != "" && host != hostDarwin {
			msg.Modifiers = keyCtrl | shift
			return ""
		}
	case keyMeta:
		switch code {
		case keyNameArrowLeft:
			command = "moveToBeginningOfLine"
		case keyNameArrowRight:
			command = "moveToEndOfLine"
		case keyNameArrowUp:
			command = "moveToBeginningOfDocument"
		case keyNameArrowDown:
			command = "moveToEndOfDocument"
		case keyNameBackspace:
			command = "deleteToBeginningOfLine"
		}
	}
	if command != "" && shift != 0 && code != keyNameBackspace && code != keyNameDelete {
		command += "AndModifySelection"
	}
	return command
}
