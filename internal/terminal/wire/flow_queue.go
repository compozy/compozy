package wire

import (
	"fmt"
	"slices"
	"sync"
	"time"
)

const slowConsumerTimeout = 10 * time.Second

type QueueOptions struct {
	Flow        Flow
	Now         func() time.Time
	SlowTimeout time.Duration
	Demoted     func(reason string)
	Evicted     func(reason string)
}

type queuedFrame struct {
	frame     Frame
	end       uint64
	size      int
	credit    int
	dropped   uint64
	sequenced bool
	replay    bool
}

type Queue struct {
	now       func() time.Time
	slowAfter time.Duration
	onDemoted func(string)
	onEvicted func(string)

	mu    sync.Mutex
	flow  Flow
	items []queuedFrame
	// replay counts the leading items that belong to the attach replay.
	replay          int
	inflight        *queuedFrame
	queuedBytes     int
	pendingAck      int
	deliveredAck    int
	deliveredReplay int
	high            bool
	closed          bool
	closeReason     string
	closing         bool
	fullSince       time.Time
	ackSlowTimer    *time.Timer
	wake            chan struct{}
	out             chan Frame
	done            chan struct{}
}

func NewQueue(options QueueOptions) *Queue {
	flow := options.Flow
	if flow != FlowAck {
		flow = FlowDrop
	}
	now := options.Now
	if now == nil {
		now = time.Now
	}
	slowAfter := options.SlowTimeout
	if slowAfter <= 0 {
		slowAfter = slowConsumerTimeout
	}
	queue := &Queue{
		flow: flow, now: now, slowAfter: slowAfter,
		onDemoted: options.Demoted, onEvicted: options.Evicted,
		wake: make(chan struct{}, 1), out: make(chan Frame), done: make(chan struct{}),
	}
	go queue.deliver()
	return queue
}

func (q *Queue) Frames() <-chan Frame { return q.out }

func (q *Queue) CloseReason() string {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.closeReason
}

func (q *Queue) Flow() Flow {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.flow
}

func (q *Queue) PendingBytes() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return q.pendingAck
}

// EnqueueReplay queues one frame of the attach replay and takes ownership of its payload. Call it
// before the first Enqueue. The retained output of the terminal bounds a replay, so a replay does not
// count against the limits for live output, and neither a trim nor a demotion drops it.
func (q *Queue) EnqueueReplay(frame Frame, end uint64) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.closed || q.closing {
		return
	}
	q.items = append(q.items, queuedFrame{frame: frame, end: end, credit: outputBytes(frame), replay: true})
	q.replay++
	q.notifyLocked()
}

func (q *Queue) Enqueue(frame Frame, end uint64) {
	demoted := false
	q.mu.Lock()
	if q.closed || q.closing {
		q.mu.Unlock()
		return
	}
	size := frameBytes(frame)
	credit := outputBytes(frame)
	q.items = append(q.items, queuedFrame{
		frame: cloneFrame(frame), end: end, size: size, credit: credit, sequenced: end > frame.Seq,
	})
	q.queuedBytes += size
	if q.flow == FlowAck {
		q.pendingAck += credit
		if !q.high && q.pendingAck >= AckHighWatermark {
			q.high = true
			q.startAckSlowTimerLocked()
		}
		if q.pendingAck > AckPendingLimit || q.queuedBytes > AckPendingLimit {
			demoted = q.demoteLocked()
		}
	}
	if q.flow == FlowDrop {
		q.trimDropQueueLocked()
	}
	q.notifyLocked()
	q.mu.Unlock()
	if demoted {
		q.notifyDemoted()
	}
}

func (q *Queue) Ack(bytes int) {
	if bytes <= 0 {
		return
	}
	q.mu.Lock()
	if !q.closed && q.flow == FlowAck {
		// A client consumes the replay first, so its first credit belongs to the replay.
		replayed := min(bytes, q.deliveredReplay)
		q.deliveredReplay -= replayed
		credited := min(bytes-replayed, q.deliveredAck)
		q.deliveredAck -= credited
		q.pendingAck = max(0, q.pendingAck-credited)
		if q.high && q.pendingAck <= AckLowWatermark {
			q.high = false
			q.stopAckSlowTimerLocked()
		}
	}
	q.mu.Unlock()
}

func (q *Queue) Close() {
	q.mu.Lock()
	q.closed = true
	q.stopAckSlowTimerLocked()
	q.notifyLocked()
	q.mu.Unlock()
	<-q.done
}

func (q *Queue) Finish() {
	q.mu.Lock()
	if !q.closed {
		q.closing = true
		q.notifyLocked()
	}
	q.mu.Unlock()
}

func (q *Queue) deliver() {
	defer close(q.done)
	defer close(q.out)
	for {
		q.mu.Lock()
		if q.closed {
			q.mu.Unlock()
			return
		}
		if q.inflight == nil && len(q.items) == 0 {
			if q.closing {
				q.closed = true
				q.mu.Unlock()
				return
			}
			q.mu.Unlock()
			<-q.wake
			continue
		}
		if q.inflight == nil {
			item := q.items[0]
			q.items[0] = queuedFrame{}
			q.items = q.items[1:]
			q.queuedBytes -= item.size
			if item.replay {
				q.replay--
			}
			q.inflight = &item
		}
		item := *q.inflight
		q.mu.Unlock()
		select {
		case q.out <- item.frame:
			q.mu.Lock()
			q.inflight = nil
			if item.replay {
				q.deliveredReplay += item.credit
			} else if q.flow == FlowAck {
				q.deliveredAck += item.credit
			}
			if q.queuedBytes < DropQueueLimit {
				q.fullSince = time.Time{}
			}
			q.mu.Unlock()
		case <-q.wake:
		}
	}
}

func (q *Queue) demoteLocked() bool {
	if q.flow != FlowAck {
		return false
	}
	q.flow = FlowDrop
	q.high = false
	q.stopAckSlowTimerLocked()
	q.pendingAck = 0
	q.deliveredAck = 0
	live := q.items[q.replay:]
	var from, to, dropped uint64
	sequenced := false
	for _, item := range live {
		if item.sequenced && !sequenced {
			from = item.frame.Seq
			sequenced = true
		}
		if item.sequenced {
			to = item.end
		}
		// #nosec G115 -- credit is the nonnegative encoded output length.
		dropped += uint64(item.credit) + item.dropped
	}
	q.queuedBytes = 0
	if sequenced {
		q.replaceWithGapLocked(len(q.items), from, to, dropped)
	} else {
		q.items = slices.Delete(q.items, q.replay, len(q.items))
	}
	return true
}

func (q *Queue) trimDropQueueLocked() {
	if q.queuedBytes <= DropQueueLimit {
		return
	}
	now := q.now()
	if q.fullSince.IsZero() {
		q.fullSince = now
	}
	var from, to uint64
	var dropped uint64
	sequenced := false
	cut := q.replay
	for q.queuedBytes > DropQueueLimit && cut < len(q.items) {
		item := q.items[cut]
		cut++
		q.queuedBytes -= item.size
		if item.sequenced && !sequenced {
			from = item.frame.Seq
			sequenced = true
		}
		if item.sequenced {
			to = item.end
		}
		// #nosec G115 -- credit is the nonnegative encoded output length.
		dropped += uint64(item.credit) + item.dropped
	}
	if sequenced {
		q.replaceWithGapLocked(cut, from, to, dropped)
	} else {
		q.items = slices.Delete(q.items, q.replay, cut)
	}
	if now.Sub(q.fullSince) >= q.slowAfter {
		q.closed = true
		q.closeReason = "slow_consumer"
		if q.onEvicted != nil {
			go q.onEvicted("slow_consumer")
		}
	}
}

func (q *Queue) startAckSlowTimerLocked() {
	q.stopAckSlowTimerLocked()
	q.ackSlowTimer = time.AfterFunc(q.slowAfter, q.demoteSlowAck)
}

func (q *Queue) stopAckSlowTimerLocked() {
	if q.ackSlowTimer != nil {
		q.ackSlowTimer.Stop()
		q.ackSlowTimer = nil
	}
}

func (q *Queue) demoteSlowAck() {
	q.mu.Lock()
	demoted := !q.closed && q.high && q.demoteLocked()
	if demoted {
		q.notifyLocked()
	}
	q.mu.Unlock()
	if !demoted {
		return
	}
	q.notifyDemoted()
}

func (q *Queue) notifyDemoted() {
	if q.onDemoted != nil {
		q.onDemoted("demoted")
	}
}

// Replace the lost live range in one move. Keep replay first and retain loss metadata for later trims.
func (q *Queue) replaceWithGapLocked(cut int, from, to, dropped uint64) {
	payload := []byte(fmt.Sprintf(
		`{"dropped_bytes":%d,"from_seq":"%d","to_seq":"%d"}`,
		dropped, from, to,
	))
	frame := Frame{Op: ServerOpGap, Seq: from, Payload: payload}
	size := frameBytes(frame)
	q.items = slices.Replace(q.items, q.replay, cut, queuedFrame{
		frame: frame, end: to, size: size, dropped: dropped, sequenced: true,
	})
	q.queuedBytes += size
}

func (q *Queue) notifyLocked() {
	select {
	case q.wake <- struct{}{}:
	default:
	}
}

func outputBytes(frame Frame) int {
	if frame.Op != ServerOpOutput {
		return 0
	}
	return len(frame.Payload)
}

func frameBytes(frame Frame) int {
	return 1 + 8 + len(frame.Payload)
}

func cloneFrame(frame Frame) Frame {
	frame.Payload = append([]byte(nil), frame.Payload...)
	return frame
}
