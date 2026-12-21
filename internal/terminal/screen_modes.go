package terminal

import (
	"bytes"
	"strconv"

	terminalvt "github.com/compozy/compozy/internal/terminal/vt"
)

// Retain the last applied state as well as every write waiting in the VT mailbox.
const screenModeHistoryLimit = terminalvt.WriteQueueCapacity + 1

type screenModes struct {
	through uint64
	value   string
}

// The default ring replay deliberately excludes mouse reporting. Only the
// opt-in screen projection can restore it in an interactive emulator.
func (r *Ring) rememberScreenModes(input []byte) {
	encoded := bytes.Clone(r.preamble)
	for _, mode := range []int{r.modes.mouseProtocol, r.modes.mouseEncoding} {
		if mode != 0 {
			encoded = append(encoded, "\x1b[?"...)
			encoded = strconv.AppendInt(encoded, int64(mode), 10)
			encoded = append(encoded, 'h')
		}
	}
	n := len(r.modeHistory)
	if n > 0 && r.modeHistory[n-1].value == string(encoded) {
		return
	}
	if n == 0 && len(encoded) == 0 {
		return
	}
	// SetModePreamble runs before Append. The actor withholds a partial final
	// rune, so use the same sequence boundary as its completed write.
	complete, _ := splitCompleteUTF8(input)
	if n == screenModeHistoryLimit {
		r.modeHistory = r.modeHistory[1:]
	}
	r.modeHistory = append(r.modeHistory, screenModes{
		through: r.next + uint64(len(complete)),
		value:   string(encoded),
	})
}

func (r *Ring) screenModesAt(seq uint64) string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for index := len(r.modeHistory) - 1; index >= 0; index-- {
		if change := r.modeHistory[index]; change.through <= seq {
			return change.value
		}
	}
	return ""
}
