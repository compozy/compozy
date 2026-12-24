package cases

import "context"

type Change struct {
	CaseID   string `json:"case_id"`
	Revision int64  `json:"revision"`
}

type changeReader interface {
	ChangeHead(context.Context) (int64, error)
	Changes(context.Context, AccessFilter, int64) ([]Change, int64, error)
}

func (s *Service) changeReader() (changeReader, error) {
	if s == nil || s.ledger == nil {
		return nil, ErrUnavailable
	}
	reader, ok := s.ledger.(changeReader)
	if !ok {
		return nil, ErrUnavailable
	}
	return reader, nil
}

// ChangeHead returns the position after the last committed change.
func (s *Service) ChangeHead(ctx context.Context) (int64, error) {
	reader, err := s.changeReader()
	if err != nil {
		return 0, err
	}
	return reader.ChangeHead(ctx)
}

// Changes returns the readable cases that changed after a position, and the position to read from next.
func (s *Service) Changes(ctx context.Context, access AccessFilter, after int64) ([]Change, int64, error) {
	reader, err := s.changeReader()
	if err != nil {
		return nil, after, err
	}
	return reader.Changes(ctx, access, after)
}
