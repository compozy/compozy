// SPDX-License-Identifier: FSL-1.1-MIT

package control

import (
	"context"

	"github.com/compozy/compozy/internal/cloud/store"
)

// ConsumeComputerProof records a computer-key proof once so the push relay rejects replays.
func (s *Service) ConsumeComputerProof(
	ctx context.Context, computer store.ControlComputer, proof ComputerRequestAuth,
) error {
	return s.consumeComputerProof(ctx, computer, proof)
}
