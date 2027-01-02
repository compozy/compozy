package automation

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/compozy/compozy/internal/automation/model"
)

// ActOwnerWords reads only the operator evidence saved when the job was authored.
// Never substitute the scheduled prompt, which an agent, trigger or hook can change.
func (m *Manager) ActOwnerWords(ctx context.Context, sessionID, turnID string) ([]string, time.Time, error) {
	repo, ok := m.store.(actStore)
	if !ok {
		return nil, time.Time{}, nil
	}
	run, err := repo.ActByTurn(ctx, sessionID, turnID)
	if errors.Is(err, model.ErrRunNotFound) {
		return nil, time.Time{}, nil
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	job, err := m.actJob(ctx, run)
	if err != nil {
		return nil, time.Time{}, err
	}
	return actOwnerWords(job)
}

func actOwnerWords(job Job) ([]string, time.Time, error) {
	if job.AuthoredBy != jobAuthorOperator && job.AuthoredBy != jobAuthorAgent {
		return nil, time.Time{}, nil
	}
	var words []string
	if err := json.Unmarshal([]byte(job.AuthorWordsJSON()), &words); err != nil {
		return nil, time.Time{}, err
	}
	return words, job.UpdatedAt, nil
}
