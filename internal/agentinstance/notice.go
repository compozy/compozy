package agentinstance

import "time"

const (
	NoticeSent      = "sent"
	NoticeHeldKind  = "held_kind"
	NoticeHeldDaily = "held_daily"
	NoticeNone      = "none"
)

type Notice struct {
	ID, InstanceID, Producer, Day, Decision string
	Counted                                 bool
	At                                      time.Time
}
