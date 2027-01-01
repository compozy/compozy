package remotehost

import (
	"context"
	"net/http"
	"time"

	"github.com/compozy/compozy/internal/remoteproto"
)

var errInvalidComputerName = &Failure{
	http.StatusBadRequest,
	"invalid_computer_name",
	"Use a name of 1 to 128 bytes without control characters.",
	nil,
}

func (p Patch) configChanged() bool {
	return p.Enabled != nil || p.Direct != nil || p.CloudRoute != nil || p.RequireDeviceApproval != nil
}

// Name reports the name this computer advertises: the custom name when set, else the hostname.
func (h *Host) Name() string {
	if name := h.customName.Load(); name != nil && *name != "" {
		return *name
	}
	return h.hostname
}

func (h *Host) setCustomName(name string) {
	h.customName.Store(&name)
}

// rename renames the linked computer at Cloud and then records the Cloud-normalized name locally.
func (h *Host) rename(ctx context.Context, value string) error {
	name, ok := remoteproto.NormalizeName(value)
	if !ok || name == "auto" {
		return errInvalidComputerName
	}
	h.linkMu.Lock()
	defer h.linkMu.Unlock()
	identity, err := h.renameTarget(ctx)
	if err != nil {
		return err
	}
	keys, err := loadHostKeys(h.account, identity, h.opts.Now())
	if err != nil {
		return err
	}
	computer, err := h.cloud.RenameComputerWithKey(ctx, identity.ComputerID, keys.signing, name)
	if err != nil {
		return err
	}
	if computer.Name != "" {
		name = computer.Name
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return context.Canceled
	}
	h.forgetUnlinkedLocked()
	if h.identity.ComputerID != identity.ComputerID {
		return ErrNotLinked
	}
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if err := h.store.UpdateRemoteName(save, identity.ComputerID, name); err != nil {
		return err
	}
	h.identity.Name = name
	h.setCustomName(name)
	return nil
}

func (h *Host) renameTarget(ctx context.Context) (Identity, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return Identity{}, context.Canceled
	}
	h.forgetUnlinkedLocked()
	if h.identity.ComputerID == "" {
		return Identity{}, ErrNotLinked
	}
	if _, remote := PrincipalFromContext(ctx); remote {
		if h.run == nil {
			return Identity{}, ErrNotLinked
		}
		if err := h.run.sessions.validateCommit(ctx); err != nil {
			return Identity{}, err
		}
	}
	return h.identity, nil
}
