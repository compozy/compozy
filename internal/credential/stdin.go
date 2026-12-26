package credential

import (
	"context"
	"time"
)

// MarkStdinIncomplete annotates a delivered use. If its receipt still needs a retry,
// the transaction can commit both the original delivery and the error together.
func (l *lease) MarkStdinIncomplete(ctx context.Context, terminalID string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !l.done || l.record.Result != "starting" {
		return ErrApprovalRequired
	}
	c := completion{record: l.record, receipt: Receipt{
		Outcome: Delivered, TerminalID: terminalID, ErrorCode: "credential_stdin_incomplete",
	}}
	err := l.engine.transact(ctx, func(tx Transaction, _ time.Time) error {
		return tx.Finish(c.record.UseID, c.record.Result, c.receipt)
	})
	if err != nil {
		l.engine.mu.Lock()
		l.engine.retries[l.record.UseID] = c
		l.engine.mu.Unlock()
		return err
	}
	return nil
}
