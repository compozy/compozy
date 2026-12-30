package resources

import (
	"context"
	"errors"

	"github.com/compozy/compozy/internal/store"
)

// PutInTx joins a write to the resource database without starting a nested
// transaction. It applies the same codec, actor and version checks as Put.
func PutInTx[T any](
	ctx context.Context,
	target Store[T],
	tx *store.WriteTx,
	actor MutationActor,
	draft Draft[T],
) (Record[T], error) {
	typed, ok := target.(*typedStore[T])
	if !ok || tx == nil {
		return Record[T]{}, errors.New("resources: a typed store and write transaction are required")
	}
	kernel, ok := typed.raw.(*Kernel)
	if !ok {
		return Record[T]{}, errors.New("resources: a kernel is required for a transactional write")
	}
	bound := typedStore[T]{raw: transactionWriter{RawStore: kernel, kernel: kernel, tx: tx}, codec: typed.codec}
	return bound.Put(ctx, actor, draft)
}

type transactionWriter struct {
	RawStore
	kernel *Kernel
	tx     *store.WriteTx
}

func (w transactionWriter) PutRaw(ctx context.Context, actor MutationActor, draft RawDraft) (RawRecord, error) {
	actor, draft, err := w.kernel.preparePutRaw(actor, draft)
	if err != nil {
		return RawRecord{}, err
	}
	return w.kernel.putRawWithExecutor(ctx, w.tx, actor, draft)
}
