package terminal

func (s *session) capturedOutput() ([]byte, bool, int64) {
	s.captureMu.Lock()
	defer s.captureMu.Unlock()
	if !s.captureTruncated || len(s.capture) == 0 {
		return append([]byte(nil), s.capture...), s.captureTruncated, s.captureBytes
	}
	head, tail := s.capture[:execCaptureHead], s.capture[execCaptureHead:]
	content := make([]byte, 0, len(s.capture))
	content = append(content, head...)
	content = append(content, tail[s.captureTailStart:]...)
	content = append(content, tail[:s.captureTailStart]...)
	return content, true, s.captureBytes
}

const (
	execCaptureHead = execCaptureLimit / 2
	execCaptureTail = execCaptureLimit - execCaptureHead
)

// appendCaptureLocked keeps the first and last half of the capture limit. After truncation the
// tail is a ring, so the cost of a write does not depend on the size of the retained tail.
func (s *session) appendCaptureLocked(input []byte) {
	s.captureBytes += int64(len(input))
	if !s.captureTruncated && len(s.capture)+len(input) <= execCaptureLimit {
		s.capture = append(s.capture, input...)
		return
	}
	if !s.captureTruncated {
		// Fill the ring once. The remaining bytes follow the normal wrap path.
		fill := execCaptureLimit - len(s.capture)
		if cap(s.capture) < execCaptureLimit {
			buffer := make([]byte, len(s.capture), execCaptureLimit)
			copy(buffer, s.capture)
			s.capture = buffer
		}
		s.capture = append(s.capture, input[:fill]...)
		input = input[fill:]
		s.captureTruncated = true
	}
	if len(input) > execCaptureTail {
		input = input[len(input)-execCaptureTail:]
	}
	tail := s.capture[execCaptureHead:]
	written := copy(tail[s.captureTailStart:], input)
	copy(tail, input[written:])
	s.captureTailStart = (s.captureTailStart + len(input)) % execCaptureTail
}

func (s *session) releaseCapture() {
	s.captureMu.Lock()
	defer s.captureMu.Unlock()
	s.capture = nil
	s.captureTailStart = 0
}
