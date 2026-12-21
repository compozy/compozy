package terminal

import (
	"bytes"
	"slices"
	"strconv"
)

const modeSequenceCarryLimit = 128

var replayableDECModeOrder = []int{1, 7, 25, 47, 1047, 1049, 1004, 2004}

type modePreambleTracker struct {
	carry         []byte
	decModes      map[int]bool
	keypad        bool
	keypadKnown   bool
	mouseProtocol int
	mouseEncoding int
}

func newModePreambleTracker() *modePreambleTracker {
	return &modePreambleTracker{decModes: make(map[int]bool)}
}

func (t *modePreambleTracker) Observe(input []byte) []byte {
	if t == nil || len(input) == 0 {
		return t.preamble()
	}
	combined := input
	if len(t.carry) != 0 {
		combined = append(t.carry, input...)
		t.carry = nil
	}
	incomplete := len(combined)
	for index := 0; index < len(combined); index++ {
		if combined[index] != 0x1b {
			continue
		}
		if index+1 >= len(combined) {
			incomplete = index
			break
		}
		switch combined[index+1] {
		case 'c':
			clear(t.decModes)
			t.keypadKnown = false
			t.mouseProtocol, t.mouseEncoding = 0, 0
			index++
		case '=':
			t.keypad, t.keypadKnown = true, true
			index++
		case '>':
			t.keypad, t.keypadKnown = false, true
			index++
		case '[':
			end := t.observeCSI(combined, index+2)
			if end == len(combined) {
				incomplete = index
				break
			}
			index = end
		}
	}
	if incomplete < len(combined) && len(combined)-incomplete <= modeSequenceCarryLimit {
		t.carry = bytes.Clone(combined[incomplete:])
	}
	return t.preamble()
}

func (t *modePreambleTracker) observeCSI(input []byte, start int) int {
	if start >= len(input) {
		return len(input)
	}
	if input[start] != '?' {
		return start - 1
	}
	paramsStart := start + 1
	for index := paramsStart; index < len(input); index++ {
		value := input[index]
		if value >= '0' && value <= '9' || value == ';' {
			continue
		}
		if value != 'h' && value != 'l' {
			return index
		}
		on := value == 'h'
		for raw := range bytes.SplitSeq(input[paramsStart:index], []byte{';'}) {
			mode, err := strconv.Atoi(string(raw))
			if err == nil {
				t.observeMode(mode, on)
			}
		}
		return index
	}
	return len(input)
}

func (t *modePreambleTracker) observeMode(mode int, on bool) {
	switch mode {
	case 9, 1000, 1002, 1003:
		t.mouseProtocol = activeMouseMode(t.mouseProtocol, mode, on)
	case 1005, 1006, 1015, 1016:
		t.mouseEncoding = activeMouseMode(t.mouseEncoding, mode, on)
	default:
		if replayableDECMode(mode) {
			if mode == 47 || mode == 1047 || mode == 1049 {
				delete(t.decModes, 47)
				delete(t.decModes, 1047)
				delete(t.decModes, 1049)
			}
			t.decModes[mode] = on
		}
	}
}

func activeMouseMode(current, mode int, on bool) int {
	if on {
		return mode
	}
	if mode == current {
		return 0
	}
	return current
}

func replayableDECMode(mode int) bool {
	return slices.Contains(replayableDECModeOrder, mode)
}

func (t *modePreambleTracker) preamble() []byte {
	if t == nil {
		return nil
	}
	result := make([]byte, 0, 96)
	for _, mode := range replayableDECModeOrder {
		on, known := t.decModes[mode]
		if !known {
			continue
		}
		result = append(result, "\x1b[?"...)
		result = strconv.AppendInt(result, int64(mode), 10)
		if on {
			result = append(result, 'h')
		} else {
			result = append(result, 'l')
		}
	}
	if t.keypadKnown {
		result = append(result, 0x1b)
		if t.keypad {
			result = append(result, '=')
		} else {
			result = append(result, '>')
		}
	}
	return result
}
