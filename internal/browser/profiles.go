package browser

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"sync"
	"unicode/utf8"
)

const MaxNamedProfiles = 24

var profileSlug = regexp.MustCompile("^[a-z0-9]+(-[a-z0-9]+)*$")

func WorkspaceStorageID(profileID, workspaceID string) string {
	if workspaceID == "" || workspaceID == userWorkspace {
		return userWorkspacePrefix + profileID
	}
	return workspaceID
}

func ValidateProfile(current, requested string, ephemeral bool) (string, error) {
	if ephemeral {
		if requested != "" && requested != profileIncognito {
			return "", failure(ErrorCodeInvalidRequest, "An ephemeral tab requires an incognito profile.")
		}
		requested = profileIncognito
	}
	if requested == "" {
		requested = current
	}
	if requested == "" {
		requested = profileDefault
	}
	if len(requested) > 64 || !profileSlug.MatchString(requested) {
		return "", failure(ErrorCodeInvalidRequest, "Use a browser profile slug with up to 64 characters.")
	}
	if current != "" && current != requested {
		return "", failure(ErrorCodeProfileImmutable, "Open a new tab to change the browser profile.")
	}
	return requested, nil
}

type ProfileRecord struct {
	ProcessKey
	Name, PartitionHash string
	Generation          uint64
}

func (p ProfileRecord) Partition() string {
	if p.BrowserProfile == profileIncognito {
		return "incognito-" + p.PartitionHash
	}
	return "persist:browser-" + p.PartitionHash
}

func newProfile(a Actor, id, name string) ProfileRecord {
	storage := WorkspaceStorageID(a.ProfileID, a.WorkspaceID)
	digest := sha256.Sum256([]byte(a.ProfileID + "\x00" + storage + "\x00" + id))
	return ProfileRecord{
		ProfileID: a.ProfileID, WorkspaceID: storage, BrowserProfile: id,
		Name:          name,
		PartitionHash: hex.EncodeToString(digest[:10]),
		Generation:    1,
	}
}

type PartitionPurge struct {
	ID, Partition, ProfileID, WorkspaceID string
	Generation                            uint64
}

// ProfileRepository maps to the scoped workspace queries. Clear must compare
// the current generation, increment it and erase the sealed cookie checkpoint.
type ProfileRepository interface {
	Profiles(ctx context.Context, profileID, storageID string) ([]ProfileRecord, error)
	InsertProfile(ctx context.Context, p ProfileRecord) error
	ClearBrowserProfile(ctx context.Context, p ProfileRecord, remove bool) error
}

// PurgeRepository stores the removal journal outside the workspace. Stage and
// finish each use one transaction. Pending excludes staged and acknowledged rows.
type PurgeRepository interface {
	Stage(ctx context.Context, rows []PartitionPurge) error
	FinishStage(ctx context.Context, workspaceID string, commit bool) error
	StagedWorkspaces(ctx context.Context) ([]string, error)
	Enqueue(ctx context.Context, row PartitionPurge) error
	Pending(ctx context.Context) ([]PartitionPurge, error)
	Acknowledge(ctx context.Context, id string) error
}

type ProfileManager struct {
	Profiles ProfileRepository
	Purges   PurgeRepository
	mu       sync.Mutex
}

func profileOperator(a Actor) error {
	if a.Kind != ActorHuman || !a.IsOperator || a.ID == "" || a.ProfileID == "" {
		return failure(ErrorCodeOperatorOnly, "Only an operator can change browser profiles.")
	}
	return nil
}

func (m *ProfileManager) records(ctx context.Context, a Actor) ([]ProfileRecord, error) {
	rows, err := m.Profiles.Profiles(ctx, a.ProfileID, WorkspaceStorageID(a.ProfileID, a.WorkspaceID))
	if err != nil {
		return nil, err
	}
	found := false
	for _, p := range rows {
		if p.ProfileID != a.ProfileID || p.WorkspaceID != WorkspaceStorageID(a.ProfileID, a.WorkspaceID) ||
			p.BrowserProfile == profileIncognito {
			return nil, denied()
		}
		found = found || p.BrowserProfile == profileDefault
	}
	if !found {
		p := newProfile(a, profileDefault, "Default")
		if err := m.Profiles.InsertProfile(ctx, p); err != nil {
			return nil, err
		}
		rows = append(rows, p)
	}
	return rows, nil
}

func (m *ProfileManager) ListProfiles(ctx context.Context, a Actor) ([]ProfileSummary, error) {
	if !validActor(a) || a.ProfileID == "" {
		return nil, denied()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rows, err := m.records(ctx, a)
	if err != nil {
		return nil, err
	}
	out := make([]ProfileSummary, 0, len(rows)+1)
	for _, row := range rows {
		out = append(out, ProfileSummary{ID: row.BrowserProfile, Name: row.Name, Kind: "persistent"})
	}
	return append(out, ProfileSummary{ID: profileIncognito, Name: "Incognito", Kind: "ephemeral"}), nil
}

func (m *ProfileManager) CreateProfile(
	ctx context.Context,
	a Actor,
	r CreateProfileRequest,
) (ProfileSummary, error) {
	var empty ProfileSummary
	if err := profileOperator(a); err != nil {
		return empty, err
	}
	id, err := ValidateProfile("", r.ID, false)
	name := strings.TrimSpace(r.Name)
	if err != nil || id == profileDefault || id == profileIncognito || name == "" || utf8.RuneCountInString(name) > 48 {
		return empty, failure(ErrorCodeInvalidRequest, "Use a unique profile slug and a name of 1 to 48 characters.")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rows, err := m.records(ctx, a)
	if err != nil {
		return empty, err
	}
	for _, p := range rows {
		if p.BrowserProfile == id {
			return empty, failure(ErrorCodeInvalidRequest, "This profile already exists.")
		}
	}
	if len(rows)-1 >= MaxNamedProfiles {
		return empty, failure(ErrorCodeProfileLimitReached, "This workspace already has 24 named browser profiles.")
	}
	p := newProfile(a, id, name)
	if err := m.CanAttach(ctx, p.Partition()); err != nil {
		return empty, err
	}
	if err := m.Profiles.InsertProfile(ctx, p); err != nil {
		return empty, err
	}
	return ProfileSummary{ID: id, Name: name, Kind: "persistent"}, nil
}

func (m *ProfileManager) OpenProfile(ctx context.Context, a Actor, r OpenRequest) (ProfileRecord, error) {
	p, err := m.profileRecord(ctx, a, r)
	if err != nil || p.BrowserProfile == profileIncognito {
		return p, err
	}
	return p, m.CanAttach(ctx, p.Partition())
}

// A pending desktop purge blocks attachment, but the operator can still clear headless data.
func (m *ProfileManager) profileRecord(ctx context.Context, a Actor, r OpenRequest) (ProfileRecord, error) {
	if !validActor(a) || a.ProfileID == "" {
		return ProfileRecord{}, denied()
	}
	id, err := ValidateProfile("", r.BrowserProfile, r.Ephemeral)
	if err != nil {
		return ProfileRecord{}, err
	}
	if id == profileIncognito {
		p := newProfile(a, id, "Incognito")
		p.PartitionHash = rand.Text()
		return p, nil
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rows, err := m.records(ctx, a)
	if err != nil {
		return ProfileRecord{}, err
	}
	for _, p := range rows {
		if p.BrowserProfile == id {
			return p, nil
		}
	}
	return ProfileRecord{}, failure(ErrorCodeInvalidRequest, "The browser profile does not exist.")
}

func purgeRow(p ProfileRecord) PartitionPurge {
	return PartitionPurge{
		ID:          rand.Text(),
		ProfileID:   p.ProfileID,
		WorkspaceID: p.WorkspaceID,
		Partition:   p.Partition(),
		Generation:  p.Generation,
	}
}

func (m *ProfileManager) ClearProfile(ctx context.Context, a Actor, id string) error {
	return m.clear(ctx, a, id, false)
}
func (m *ProfileManager) DeleteProfile(ctx context.Context, a Actor, id string) error {
	return m.clear(ctx, a, id, true)
}
func (m *ProfileManager) clear(ctx context.Context, a Actor, id string, remove bool) error {
	if err := profileOperator(a); err != nil {
		return err
	}
	if id == profileIncognito || remove && id == profileDefault {
		return failure(ErrorCodeInvalidRequest, "Select a persistent profile that permits this operation.")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	rows, err := m.records(ctx, a)
	if err != nil {
		return err
	}
	for _, p := range rows {
		if p.BrowserProfile != id {
			continue
		}
		pending, err := m.pendingPurge(ctx, p.Partition())
		if err != nil {
			return err
		}
		if !pending {
			if err := m.Purges.Enqueue(ctx, purgeRow(p)); err != nil {
				return err
			}
		}
		return m.Profiles.ClearBrowserProfile(ctx, p, remove)
	}
	return failure(ErrorCodeInvalidRequest, "The browser profile does not exist.")
}

func (m *ProfileManager) PrepareWorkspaceRemoval(ctx context.Context, workspaceID string, rows []ProfileRecord) error {
	if workspaceID == "" || workspaceID == userWorkspace {
		return denied()
	}
	staged := make([]PartitionPurge, 0, len(rows))
	for _, p := range rows {
		if p.WorkspaceID != workspaceID {
			return denied()
		}
		if p.BrowserProfile != profileIncognito {
			staged = append(staged, purgeRow(p))
		}
	}
	return m.Purges.Stage(ctx, staged)
}
func (m *ProfileManager) CommitWorkspaceRemoval(ctx context.Context, workspaceID string) error {
	return m.Purges.FinishStage(ctx, workspaceID, true)
}
func (m *ProfileManager) RollbackWorkspaceRemoval(ctx context.Context, workspaceID string) error {
	return m.Purges.FinishStage(ctx, workspaceID, false)
}
func (m *ProfileManager) RecoverPurges(ctx context.Context, exists func(context.Context, string) (bool, error)) error {
	ids, err := m.Purges.StagedWorkspaces(ctx)
	if err != nil {
		return err
	}
	var result error
	for _, id := range ids {
		present, err := exists(ctx, id)
		if err == nil {
			err = m.Purges.FinishStage(ctx, id, !present)
		}
		result = errors.Join(result, err)
	}
	return result
}
func (m *ProfileManager) CanAttach(ctx context.Context, partition string) error {
	pending, err := m.pendingPurge(ctx, partition)
	if pending {
		return failure(ErrorCodeDesktopUnavailable, "Wait for the desktop to clear this partition.")
	}
	return err
}

func (m *ProfileManager) pendingPurge(ctx context.Context, partition string) (bool, error) {
	rows, err := m.Purges.Pending(ctx)
	if err != nil {
		return false, err
	}
	for _, p := range rows {
		if p.Partition == partition {
			return true, nil
		}
	}
	return false, nil
}
func (m *ProfileManager) AcknowledgePurge(ctx context.Context, id string, ok bool) error {
	if !ok {
		return nil
	}
	return m.Purges.Acknowledge(ctx, id)
}
