package cases

import "context"

type Change struct {
	CaseID   string `json:"case_id"`
	Revision int64  `json:"revision"`
}

func (s *Service) Changes(ctx context.Context, access AccessFilter) ([]Change, error) {
	if s == nil || s.ledger == nil {
		return nil, ErrUnavailable
	}
	reader, ok := s.ledger.(interface {
		Changes(context.Context, AccessFilter) ([]Change, error)
	})
	if !ok {
		return nil, ErrUnavailable
	}
	return reader.Changes(ctx, access)
}
