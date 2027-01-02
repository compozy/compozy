package automation

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/compozy/compozy/internal/resources"
)

// The resource store persists operator words. Public job responses omit them.
type storedJob struct {
	Job
	AuthorInstance string `json:"author_instance_id,omitempty"`
	Words          string `json:"author_words_json,omitempty"`
}

type jobResourceCodec struct {
	resources.KindCodec[*storedJob]
}

func (c jobResourceCodec) Encode(job Job) ([]byte, error) {
	return c.KindCodec.Encode(&storedJob{Job: job, AuthorInstance: job.AuthorInstanceID, Words: job.AuthorWordsJSON})
}

func (c jobResourceCodec) DecodeAndValidate(
	ctx context.Context,
	scope resources.ResourceScope,
	raw []byte,
) (Job, error) {
	record, err := c.KindCodec.DecodeAndValidate(ctx, scope, raw)
	if err != nil {
		return Job{}, err
	}
	return record.Job, nil
}

func validateStoredJob(ctx context.Context, scope resources.ResourceScope, record *storedJob) (*storedJob, error) {
	// JSON null previously decoded to a zero value. Apply the same validation to it.
	if record == nil {
		record = &storedJob{}
	}
	if record.ActionID != "" && (record.Source == JobSourceConfig || record.Source == JobSourcePackage) {
		record.ActionLinkedBy = string(record.Source)
	}
	if record.DeliveryMode == DeliveryModeAct {
		switch record.Source {
		case JobSourcePackage, JobSourceConfig:
			record.AuthoredBy, record.AuthorLevel, record.Words = string(record.Source), "", "[]"
		case JobSourceDynamic, "":
			if record.AuthoredBy == "" || record.Words == "" {
				return nil, fmt.Errorf("%w: Act mode requires an author", resources.ErrValidation)
			}
		}
	}
	record.AuthorInstanceID = record.AuthorInstance
	record.AuthorWordsJSON = record.Words
	job, err := validateJobResourceSpec(ctx, scope, record.Job)
	return &storedJob{Job: job, AuthorInstance: record.AuthorInstance, Words: record.Words}, err
}

// ValidatePublicResource keeps raw writes from supplying their own Act authority.
func ValidatePublicResource(kind resources.ResourceKind, raw []byte) error {
	if kind.Normalize() != JobResourceKind {
		return nil
	}
	var input storedJob
	if err := json.Unmarshal(raw, &input); err != nil {
		return fmt.Errorf("%w: invalid job: %w", resources.ErrValidation, err)
	}
	if NeedsPrecheckApproval(input.Precheck) {
		return fmt.Errorf("%w: use automation jobs to approve the precheck", resources.ErrValidation)
	}
	if input.ActionLinkedBy != "" {
		return fmt.Errorf("%w: action_linked_by is read-only", resources.ErrValidation)
	}
	if input.DeliveryMode == DeliveryModeAct || input.AuthoredBy != "" || input.AuthorLevel != "" ||
		input.Words != "" ||
		input.AuthorInstance != "" {
		return fmt.Errorf("%w: use automation jobs to set Act mode", resources.ErrValidation)
	}
	return nil
}

// PublicResourceSpec excludes operator messages from generic resource responses.
func PublicResourceSpec(record resources.RawRecord) json.RawMessage {
	if record.Kind != JobResourceKind {
		return append(json.RawMessage(nil), record.SpecJSON...)
	}
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(record.SpecJSON, &fields); err != nil {
		return nil
	}
	delete(fields, "author_words_json")
	delete(fields, "author_instance_id")
	raw, err := json.Marshal(fields)
	if err != nil {
		return nil
	}
	return raw
}
