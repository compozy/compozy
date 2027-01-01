package model

import (
	"errors"
	"strings"

	"github.com/compozy/compozy/internal/tools"
)

var ErrInvalidRequiredRead = errors.New("invalid_required_read_spec")

type RequiredReadSpec = tools.RequiredReadSpec

type UnsatisfiedRead struct {
	CallSeq  int64  `json:"call_seq,omitzero"`
	Observed bool   `json:"observed,omitzero"`
	ReadID   string `json:"read_id"`
	Reason   string `json:"reason"`
}

func ValidateRequiredReads(reads []RequiredReadSpec) error {
	if len(reads) > 64 {
		return ErrInvalidRequiredRead
	}
	seen := make(map[string]bool, len(reads))
	for _, rule := range reads {
		if rule.ID == "" || strings.TrimSpace(rule.ID) != rule.ID || len(rule.ID) > 128 || seen[rule.ID] ||
			!rule.ValidSelector() {
			return ErrInvalidRequiredRead
		}
		seen[rule.ID] = true
		for key := range rule.ExpectedArgs {
			if strings.TrimSpace(key) == "" {
				return ErrInvalidRequiredRead
			}
		}
	}
	return nil
}
