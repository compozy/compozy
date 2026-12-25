package terminal

import (
	"bytes"
	"slices"
	"strconv"
)

const (
	modeSequenceCarryLimit = 128
	enterAlternateScreen   = "\x1b[?1049h"
	leaveAlternateScreen   = "\x1b[?1049l"
)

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
		combined = slices.Concat(t.carry, input)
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
		t.mouseProtocol = activeMouseMode(mode, on)
	case 1006, 1016:
		t.mouseEncoding = activeMouseMode(mode, on)
	default:
		if replayableDECMode(mode) {
			if alternateScreenMode(mode) {
				delete(t.decModes, 47)
				delete(t.decModes, 1047)
				delete(t.decModes, 1049)
			}
			t.decModes[mode] = on
		}
	}
}

// xterm resets the whole protocol or encoding family on a supported reset.
func activeMouseMode(mode int, on bool) int {
	if on {
		return mode
	}
	return 0
}

func alternateScreenMode(mode int) bool {
	return mode == 47 || mode == 1047 || mode == 1049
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

// replayPreambleLocked returns the reset and the modes that apply before the retained output. The
// tracker knows the modes at the end of that output. The replay applies its own mode changes again,
// but it must start on the screen that its first switch leaves. Otherwise the output of a closed
// full-screen program covers the shell, or the shell history lands on the alternate screen.
func (r *Ring) replayPreambleLocked() []byte {
	preamble := make([]byte, 0, len(resetSequence)+len(r.preamble)+len(enterAlternateScreen))
	preamble = append(preamble, resetSequence...)
	preamble = append(preamble, r.preamble...)
	enters, found := r.firstAlternateSwitchLocked()
	if !found {
		return preamble
	}
	if enters {
		return append(preamble, leaveAlternateScreen...)
	}
	return append(preamble, enterAlternateScreen...)
}

func (r *Ring) firstAlternateSwitchLocked() (enters, found bool) {
	for index := range r.segments {
		if r.segments[index].kind != OutputSegmentBytes {
			continue
		}
		if enters, found = firstAlternateSwitch(r.segments[index].retained()); found {
			return enters, true
		}
	}
	return false, false
}

// firstAlternateSwitch reports the direction of the first switch between the normal and the alternate
// screen in data.
func firstAlternateSwitch(data []byte) (enters, found bool) {
	for {
		_, params, more := bytes.Cut(data, []byte("\x1b[?"))
		if !more {
			return false, false
		}
		end := 0
		for end < len(params) && (params[end] >= '0' && params[end] <= '9' || params[end] == ';') {
			end++
		}
		data = params[end:]
		if len(data) == 0 || data[0] != 'h' && data[0] != 'l' {
			continue
		}
		for raw := range bytes.SplitSeq(params[:end], []byte{';'}) {
			if mode, err := strconv.Atoi(string(raw)); err == nil && alternateScreenMode(mode) {
				return data[0] == 'h', true
			}
		}
	}
}
