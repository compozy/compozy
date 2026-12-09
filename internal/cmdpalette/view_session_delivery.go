package cmdpalette

const viewSessionFrameBuffer = 16

type viewFrameSubscriber struct {
	frames     chan ViewFrame
	coalescing bool
}

// offer runs under viewSessionMu. The reader can drain frames, but only the owner sends or closes.
func (s *viewFrameSubscriber) offer(frame ViewFrame, resync bool) bool {
	next := cloneViewFrame(frame)
	if s.coalescing {
		select {
		case <-s.frames:
			next.Resync = true
		default:
			s.coalescing = false
		}
	}
	select {
	case s.frames <- next:
		return true
	default:
		if !resync {
			return false
		}
	}
	// Once a gap exists, keep a single marked frame until the reader catches up.
	for len(s.frames) > 0 {
		select {
		case <-s.frames:
		default:
		}
	}
	s.coalescing = true
	next.Resync = true
	s.frames <- next
	return true
}

func (s *Service) deliverViewFrameLocked(session *viewSession, frame ViewFrame) {
	frame = panelClientFrame(session, frame)
	for id, subscriber := range session.subscribers {
		wasCoalescing := subscriber.coalescing
		if !subscriber.offer(frame, session.resync) {
			close(subscriber.frames)
			delete(session.subscribers, id)
			continue
		}
		if !wasCoalescing && subscriber.coalescing {
			s.logger.Debug(
				"cmd palette view subscriber needs resync",
				"view_session", session.id, "workspace_id", session.workspace, "revision", frame.Revision,
			)
		}
	}
}
