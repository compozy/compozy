package cmdpalette

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

func (s *Service) RecordUsage(ctx context.Context, usage Usage) error {
	if err := requirePersonalizationRequest(ctx, usage.WorkspaceID); err != nil {
		return err
	}
	if s.personalization == nil {
		return errors.New("cmd palette: personalization service is unavailable")
	}
	if err := usage.ProfileLens.Validate(); err != nil {
		return err
	}
	usage.CommandID = CommandID(strings.TrimSpace(string(usage.CommandID)))
	if usage.CommandID == "" {
		return errors.New("cmd palette: command ID is required")
	}
	profileLens := usage.ProfileLens
	if err := s.requireCatalogCommand(ctx, profileLens, usage.WorkspaceID, usage.CommandID); err != nil {
		return err
	}
	enabled, err := s.personalizationEnabled(ctx, profileLens, usage.WorkspaceID)
	if err != nil {
		return err
	}
	if !enabled {
		return nil
	}
	usage.Query = NormalizeQuery(usage.Query)
	if usage.UsedAt.IsZero() {
		usage.UsedAt = s.now().UTC()
	} else {
		usage.UsedAt = usage.UsedAt.UTC()
	}
	if err := s.personalization.RecordCmdPaletteUsage(ctx, usage, WeightsV1); err != nil {
		return fmt.Errorf("cmd palette: record usage for %q: %w", usage.CommandID, err)
	}
	return nil
}

func (s *Service) recordDaemonUsage(ctx context.Context, execution ExecutionRequest) {
	if execution.Descriptor.Action.Kind != ActionKindTool || s.personalization == nil {
		return
	}
	enabled, err := s.personalizationEnabled(ctx, execution.ProfileLens, execution.WorkspaceID)
	if err != nil {
		s.logger.WarnContext(ctx, "resolve command palette personalization policy",
			"workspace_id", execution.WorkspaceID,
			"command_id", execution.Descriptor.ID,
			"error", err,
		)
		return
	}
	if !enabled {
		return
	}
	usage := Usage{
		ProfileLens: execution.ProfileLens,
		WorkspaceID: execution.WorkspaceID,
		CommandID:   execution.Descriptor.ID,
		UsedAt:      s.now().UTC(),
	}
	if err := s.personalization.RecordCmdPaletteUsage(ctx, usage, WeightsV1); err != nil {
		s.logger.WarnContext(ctx, "record command palette usage",
			"workspace_id", execution.WorkspaceID,
			"command_id", execution.Descriptor.ID,
			"error", err,
		)
	}
}

func (s *Service) Personalization(
	ctx context.Context,
	profileLens ProfileLens,
	workspaceID WorkspaceID,
) (Snapshot, error) {
	if err := requirePersonalizationRequest(ctx, workspaceID); err != nil {
		return Snapshot{}, err
	}
	if err := profileLens.Validate(); err != nil {
		return Snapshot{}, err
	}
	if s.personalization == nil {
		return Snapshot{}, errors.New("cmd palette: personalization service is unavailable")
	}
	enabled, err := s.personalizationEnabled(ctx, profileLens, workspaceID)
	if err != nil {
		return Snapshot{}, err
	}
	if !enabled {
		return newPersonalizationSnapshotForLens(profileLens, nil, nil, nil)
	}
	descriptors, sources, _, err := s.collectDescriptors(ctx, CatalogRequest{
		ProfileLens: profileLens,
		WorkspaceID: workspaceID,
	})
	if err != nil {
		return Snapshot{}, err
	}
	rows, err := s.personalization.CmdPalettePersonalization(ctx, profileLens.ID, workspaceID)
	if err != nil {
		s.logPersonalizationDegraded(workspaceID, err)
		return newPersonalizationSnapshotForLens(profileLens, nil, nil, nil)
	}
	usage, queryHits, pins := s.maintainPersonalization(
		ctx, profileLens.ID, workspaceID, newCommandPresence(descriptors, sources), rows,
	)
	return newPersonalizationSnapshotForLens(profileLens, usage, queryHits, pins)
}

func (s *Service) personalizationEnabled(
	ctx context.Context,
	profileLens ProfileLens,
	workspaceID WorkspaceID,
) (bool, error) {
	if s.policy == nil {
		return true, nil
	}
	enabled, err := s.policy.PersonalizationEnabled(ctx, profileLens, workspaceID)
	if err != nil {
		return false, fmt.Errorf("cmd palette: resolve personalization policy: %w", err)
	}
	return enabled, nil
}

func (s *Service) PersonalizationSummary(
	ctx context.Context,
	profileLens ProfileLens,
	workspaceID WorkspaceID,
) (PersonalizationSummary, error) {
	snapshot, err := s.Personalization(ctx, profileLens, workspaceID)
	if err != nil {
		return PersonalizationSummary{}, err
	}
	pins := make([]CommandID, 0, len(snapshot.Pins))
	for _, pin := range snapshot.Pins {
		pins = append(pins, pin.CommandID)
	}
	return PersonalizationSummary{
		ProfileLens: profileLens,
		Workspace:   workspaceID, Pins: pins, Recents: len(snapshot.Usage),
		FrecencyEntries: len(snapshot.Usage), QueryAssociations: len(snapshot.QueryHits),
	}, nil
}

func newPersonalizationSnapshotForLens(
	profileLens ProfileLens,
	usage []UsageSignal,
	queryHits []QueryHit,
	pins []Pin,
) (Snapshot, error) {
	snapshot, err := newPersonalizationSnapshot(usage, queryHits, pins)
	if err != nil {
		return Snapshot{}, err
	}
	snapshot.ProfileLens = profileLens
	return snapshot, nil
}

func (s *Service) Pin(
	ctx context.Context,
	profileLens ProfileLens,
	workspaceID WorkspaceID,
	commandID CommandID,
) error {
	return s.changePin(ctx, profileLens, workspaceID, commandID, true)
}

func (s *Service) Unpin(
	ctx context.Context,
	profileLens ProfileLens,
	workspaceID WorkspaceID,
	commandID CommandID,
) error {
	return s.changePin(ctx, profileLens, workspaceID, commandID, false)
}

func (s *Service) changePin(
	ctx context.Context,
	profileLens ProfileLens,
	workspaceID WorkspaceID,
	commandID CommandID,
	pinned bool,
) error {
	if err := requirePersonalizationRequest(ctx, workspaceID); err != nil {
		return err
	}
	if err := profileLens.Validate(); err != nil {
		return err
	}
	if s.personalization == nil {
		return errors.New("cmd palette: personalization service is unavailable")
	}
	commandID = CommandID(strings.TrimSpace(string(commandID)))
	if err := s.requireCatalogCommand(ctx, profileLens, workspaceID, commandID); err != nil {
		return err
	}
	var err error
	if pinned {
		err = s.personalization.PutCmdPalettePin(
			ctx, profileLens.ID, workspaceID, commandID, s.now().UTC(),
		)
	} else {
		err = s.personalization.DeleteCmdPalettePin(ctx, profileLens.ID, workspaceID, commandID)
	}
	if err != nil {
		return fmt.Errorf("cmd palette: change pin for %q: %w", commandID, err)
	}
	s.emit(ctx, Event{
		Name: EventPinChanged, ProfileLens: profileLens,
		WorkspaceID: workspaceID, CommandID: commandID,
		Pinned: &pinned, OccurredAt: s.now().UTC(),
	})
	return s.NotifyCatalogChanged(ctx, profileLens, workspaceID)
}

func (s *Service) ResetPersonalization(
	ctx context.Context,
	profileLens ProfileLens,
	workspaceID WorkspaceID,
) error {
	if err := requirePersonalizationRequest(ctx, workspaceID); err != nil {
		return err
	}
	if err := profileLens.Validate(); err != nil {
		return err
	}
	if s.personalization == nil {
		return errors.New("cmd palette: personalization service is unavailable")
	}
	if err := s.personalization.ResetCmdPalettePersonalization(
		ctx, profileLens.ID, workspaceID,
	); err != nil {
		return fmt.Errorf("cmd palette: reset personalization: %w", err)
	}
	s.emit(ctx, Event{
		Name: EventPersonalizationReset, ProfileLens: profileLens,
		WorkspaceID: workspaceID, OccurredAt: s.now().UTC(),
	})
	return s.NotifyCatalogChanged(ctx, profileLens, workspaceID)
}

// commandPresence separates a command that is absent now from a command that was removed.
type commandPresence struct {
	listed      map[CommandID]struct{}
	coreHealthy bool
}

func newCommandPresence(descriptors []Descriptor, sources []SourceStatus) commandPresence {
	listed := make(map[CommandID]struct{}, len(descriptors))
	for _, descriptor := range descriptors {
		listed[descriptor.ID] = struct{}{}
	}
	core := Source{Kind: SourceKindCore}.ID()
	return commandPresence{
		listed: listed,
		coreHealthy: slices.ContainsFunc(sources, func(status SourceStatus) bool {
			return status.Source == core && status.Status == SourceHealthy
		}),
	}
}

func (p commandPresence) lists(commandID CommandID) bool {
	_, ok := p.listed[commandID]
	return ok
}

// removed reports that no source can give the command again. A healthy core catalog is complete, so a core
// command that it does not list was removed. An extension command is also absent while its extension is
// disabled, loads or has an error, so its signals stay stored and hidden until the command returns.
func (p commandPresence) removed(commandID CommandID) bool {
	return !p.lists(commandID) && p.coreHealthy &&
		!strings.HasPrefix(string(commandID), extensionSourcePrefix)
}

// maintainPersonalization returns the signals of the listed commands. It deletes the signals of a removed
// command and each weak old signal. A pin of an absent command has no age limit.
func (s *Service) maintainPersonalization(
	ctx context.Context,
	profileLensID ProfileLensID,
	workspaceID WorkspaceID,
	presence commandPresence,
	rows PersonalizationRows,
) ([]UsageSignal, []QueryHit, []Pin) {
	now := s.now().UTC()
	usage := make([]UsageSignal, 0, len(rows.Usage))
	queryHits := make([]QueryHit, 0, len(rows.QueryHits))
	pins := make([]Pin, 0, len(rows.Pins))
	removedCommands := make(map[CommandID]struct{})
	for _, signal := range rows.Usage {
		if presence.removed(signal.CommandID) {
			removedCommands[signal.CommandID] = struct{}{}
			continue
		}
		last := time.UnixMilli(signal.LastUsedAt)
		signal.Weight = DecayFrecency(signal.Weight, last, now, WeightsV1.frecencyHalfLife())
		if shouldPruneSignal(signal.Weight, last, now) {
			if err := s.personalization.PruneCmdPaletteUsage(
				ctx, profileLensID, workspaceID, signal.CommandID,
			); err != nil {
				s.logPruneError(ctx, workspaceID, signal.CommandID, err)
			}
			continue
		}
		if presence.lists(signal.CommandID) {
			usage = append(usage, signal)
		}
	}
	for _, hit := range rows.QueryHits {
		if presence.removed(hit.CommandID) {
			removedCommands[hit.CommandID] = struct{}{}
			continue
		}
		last := time.UnixMilli(hit.LastUsedAt)
		hit.Weight = DecayFrecency(hit.Weight, last, now, WeightsV1.queryHalfLife())
		if shouldPruneSignal(hit.Weight, last, now) {
			if err := s.personalization.PruneCmdPaletteQueryHit(
				ctx, profileLensID, workspaceID, hit.Query, hit.CommandID,
			); err != nil {
				s.logPruneQueryError(ctx, workspaceID, hit.Query, hit.CommandID, err)
			}
			continue
		}
		if presence.lists(hit.CommandID) {
			queryHits = append(queryHits, hit)
		}
	}
	for _, pin := range rows.Pins {
		if presence.removed(pin.CommandID) {
			removedCommands[pin.CommandID] = struct{}{}
			continue
		}
		if presence.lists(pin.CommandID) {
			pins = append(pins, pin)
		}
	}
	for commandID := range removedCommands {
		if err := s.personalization.PruneCmdPaletteCommand(
			ctx, profileLensID, workspaceID, commandID,
		); err != nil {
			s.logPruneError(ctx, workspaceID, commandID, err)
		}
	}
	return usage, queryHits, pins
}

func (s *Service) logPruneError(
	ctx context.Context,
	workspaceID WorkspaceID,
	commandID CommandID,
	err error,
) {
	s.logger.WarnContext(ctx, "prune stale command palette personalization",
		"workspace_id", workspaceID, "command_id", commandID, "error", err)
}

func (s *Service) logPruneQueryError(
	ctx context.Context,
	workspaceID WorkspaceID,
	query string,
	commandID CommandID,
	err error,
) {
	s.logger.WarnContext(ctx, "prune stale command palette personalization",
		"workspace_id", workspaceID, "query", query, "command_id", commandID, "error", err)
}

func shouldPruneSignal(weight float64, last, now time.Time) bool {
	return now.Sub(last) >= time.Duration(WeightsV1.PruneAfterDays)*24*time.Hour &&
		weight < WeightsV1.PruneThreshold
}

func (s *Service) requireCatalogCommand(
	ctx context.Context,
	profileLens ProfileLens,
	workspaceID WorkspaceID,
	commandID CommandID,
) error {
	if commandID == "" {
		return errors.New("cmd palette: command ID is required")
	}
	descriptors, _, _, err := s.collectDescriptors(ctx, CatalogRequest{
		ProfileLens: profileLens,
		WorkspaceID: workspaceID,
	})
	if err != nil {
		return err
	}
	for _, descriptor := range descriptors {
		if descriptor.ID == commandID {
			return nil
		}
	}
	return ErrCommandNotFound
}

func requirePersonalizationRequest(ctx context.Context, workspaceID WorkspaceID) error {
	if ctx == nil {
		return errors.New("cmd palette: personalization context is required")
	}
	if strings.TrimSpace(string(workspaceID)) == "" {
		return errors.New("cmd palette: workspace ID is required")
	}
	return nil
}

func (s *Service) logPersonalizationDegraded(workspaceID WorkspaceID, err error) {
	s.degradedOnce.Do(func() {
		s.logger.Warn("command palette personalization degraded to empty signals",
			"workspace_id", workspaceID, "error", err)
	})
}

func newPersonalizationSnapshot(
	usage []UsageSignal,
	queryHits []QueryHit,
	pins []Pin,
) (Snapshot, error) {
	weights := WeightsV1
	weights.GroupOrder = append([]string(nil), WeightsV1.GroupOrder...)
	snapshot := Snapshot{
		Weights:   weights,
		Usage:     append(make([]UsageSignal, 0, len(usage)), usage...),
		QueryHits: append(make([]QueryHit, 0, len(queryHits)), queryHits...),
		Pins:      append(make([]Pin, 0, len(pins)), pins...),
	}
	slices.SortFunc(snapshot.Usage, func(a, b UsageSignal) int {
		return cmp.Or(cmp.Compare(b.LastUsedAt, a.LastUsedAt), cmp.Compare(a.CommandID, b.CommandID))
	})
	slices.SortFunc(snapshot.QueryHits, func(a, b QueryHit) int {
		return cmp.Or(cmp.Compare(a.Query, b.Query), cmp.Compare(a.CommandID, b.CommandID))
	})
	slices.SortFunc(snapshot.Pins, func(a, b Pin) int {
		return cmp.Or(cmp.Compare(a.PinnedAt, b.PinnedAt), cmp.Compare(a.CommandID, b.CommandID))
	})
	payload, err := json.Marshal(struct {
		Weights Weights       `json:"weights"`
		Usage   []UsageSignal `json:"usage"`
		Hits    []QueryHit    `json:"query_hits"`
		Pins    []Pin         `json:"pins"`
	}{Weights: snapshot.Weights, Usage: snapshot.Usage, Hits: snapshot.QueryHits, Pins: snapshot.Pins})
	if err != nil {
		return Snapshot{}, fmt.Errorf("cmd palette: encode personalization snapshot: %w", err)
	}
	digest := sha256.Sum256(payload)
	snapshot.Revision = "ps_" + hex.EncodeToString(digest[:])
	return snapshot, nil
}
