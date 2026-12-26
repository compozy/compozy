package credential

import "context"

// MarkStdinIncomplete annotates a delivered use. If its receipt still needs a retry,
// the transaction can commit both the original delivery and the error together.
func (l *lease) MarkStdinIncomplete(ctx context.Context, terminalID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.done || l.record.Result != UseStarting {
		return ErrApprovalRequired
	}
	c := completion{record: l.record, published: &l.published, receipt: Receipt{
		Outcome: Delivered, TerminalID: terminalID, ErrorCode: StdinIncompleteCode,
	}}
	err := l.engine.complete(ctx, c)
	if err != nil {
		l.engine.mu.Lock()
		l.engine.retries[l.record.UseID] = c
		l.engine.mu.Unlock()
		return err
	}
	return nil
}
