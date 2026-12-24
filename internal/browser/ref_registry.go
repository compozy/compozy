package browser

import (
	"maps"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
)

type NodeRef struct {
	CDPSessionID, FrameID string
	BackendNodeID         int64
}

type SnapshotStamp struct {
	Epoch, DocSeq, Generation uint64
	actor                     string
	registry                  *RefRegistry
}

type refSlot struct {
	generation uint64
	nodes      map[int]NodeRef
}

// RefRegistry belongs to exactly one tab. Generations never repeat across
// actors, so a ref copied from another observer cannot alias a local node.
type RefRegistry struct {
	mu            sync.Mutex
	epoch, docSeq uint64
	next          *atomic.Uint64
	slots         map[string]refSlot
}

func NewRefRegistry() *RefRegistry {
	return &RefRegistry{epoch: 1, next: new(atomic.Uint64), slots: make(map[string]refSlot)}
}

func (r *RefRegistry) Begin(actor Actor) SnapshotStamp {
	r.mu.Lock()
	defer r.mu.Unlock()
	return SnapshotStamp{
		Epoch:      r.epoch,
		DocSeq:     r.docSeq,
		Generation: r.next.Add(1),
		actor:      actor.OwnerKey(),
		registry:   r,
	}
}

func staleRef() error { return failure(ErrorCodeStaleRef, "Request a new browser snapshot.") }
func (r *RefRegistry) Publish(s SnapshotStamp, nodes map[int]NodeRef) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if s.registry != r || s.Epoch != r.epoch || s.DocSeq != r.docSeq || s.Generation <= r.slots[s.actor].generation {
		return staleRef()
	}
	r.slots[s.actor] = refSlot{s.Generation, maps.Clone(nodes)}
	return nil
}

func (r *RefRegistry) Resolve(actor Actor, ref string) (NodeRef, error) {
	g, index, ok := strings.Cut(strings.TrimPrefix(ref, "ref="), ":")
	gen, err := strconv.ParseUint(g, 10, 64)
	n, nerr := strconv.Atoi(index)
	if !ok || err != nil || nerr != nil || n < 1 {
		return NodeRef{}, staleRef()
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	slot := r.slots[actor.OwnerKey()]
	target, ok := slot.nodes[n]
	if !ok || slot.generation != gen {
		return NodeRef{}, staleRef()
	}
	return target, nil
}

// Invalidate also fences snapshots that started before a runtime switch.
func (r *RefRegistry) Invalidate() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.docSeq++
	clear(r.slots)
}

func (r *RefRegistry) HandleEvent(event CDPEvent) {
	switch event.Method {
	case cdpPageFrameNavigated,
		cdpPageNavigatedWithinDocument,
		"Page.frameDetached",
		"Page.frameAttached",
		cdpTargetDetachedFromTarget,
		"DOM.documentUpdated":
		r.Invalidate()
	}
}

func (r *RefRegistry) takeover(epoch uint64) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.epoch = epoch
	clear(r.slots)
}

// Keep existing references valid. A newer snapshot or a document change wins the race.
func (r *RefRegistry) coverRef(s SnapshotStamp, hit NodeRef) string {
	r.mu.Lock()
	defer r.mu.Unlock()
	slot := r.slots[s.actor]
	if s.Epoch != r.epoch || s.DocSeq != r.docSeq || slot.generation > s.Generation {
		return ""
	}
	if slot.nodes == nil {
		slot = refSlot{s.Generation, make(map[int]NodeRef)}
		r.slots[s.actor] = slot
	}
	prefix := strconv.FormatUint(slot.generation, 10) + ":"
	index := 1
	for id, n := range slot.nodes {
		if n.CDPSessionID == hit.CDPSessionID && n.BackendNodeID == hit.BackendNodeID {
			return prefix + strconv.Itoa(id)
		}
		index = max(index, id+1)
	}
	if len(slot.nodes) >= SnapshotBudget {
		return ""
	}
	slot.nodes[index] = hit
	return prefix + strconv.Itoa(index)
}
