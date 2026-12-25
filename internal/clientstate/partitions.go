package clientstate

import (
	"context"
	"fmt"
	"strings"

	bolt "go.etcd.io/bbolt"
)

// PartitionKeys names the live keys that one workspace stores in a domain.
type PartitionKeys struct {
	WorkspaceID WorkspaceID
	Keys        []string
}

// PartitionKeys lists the live keys of a domain in every retained workspace, for daemon lifecycle
// reconciliation. It reads no value, so its cost does not grow with the stored documents. The result
// can contain workspaces that are no longer registered.
func (e *Engine) PartitionKeys(ctx context.Context, domain string) ([]PartitionKeys, error) {
	if err := contextError(ctx); err != nil {
		return nil, err
	}
	if err := validateDomain(domain); err != nil {
		return nil, err
	}
	if err := e.ensureOpen(); err != nil {
		return nil, err
	}
	partitions := []PartitionKeys{}
	err := e.store.db.View(func(tx *bolt.Tx) error {
		return tx.ForEach(func(name []byte, workspace *bolt.Bucket) error {
			id, ok := strings.CutPrefix(string(name), "ws:")
			if !ok {
				return nil
			}
			if err := contextError(ctx); err != nil {
				return err
			}
			keys, err := liveDomainKeys(workspace.Bucket([]byte(domain)), domain)
			if err != nil {
				return fmt.Errorf("workspace %q: %w", id, err)
			}
			if len(keys) > 0 {
				partitions = append(partitions, PartitionKeys{WorkspaceID: WorkspaceID(id), Keys: keys})
			}
			return nil
		})
	})
	if err != nil {
		// Close can end the read. Report it as a closed store.
		if closedErr := e.ensureOpen(); closedErr != nil {
			return nil, closedErr
		}
		return nil, fmt.Errorf("clientstate: list keys of domain %q: %w", domain, err)
	}
	return partitions, nil
}

func liveDomainKeys(bucket *bolt.Bucket, domain string) ([]string, error) {
	if bucket == nil {
		return nil, nil
	}
	var keys []string
	err := bucket.ForEach(func(key, encoded []byte) error {
		if encoded == nil {
			return fmt.Errorf("clientstate: nested bucket in domain %q is invalid", domain)
		}
		deleted, err := entryDeleted(domain, string(key), encoded)
		if err != nil {
			return err
		}
		if !deleted {
			keys = append(keys, string(key))
		}
		return nil
	})
	return keys, err
}
