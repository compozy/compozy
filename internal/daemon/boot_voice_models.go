package daemon

import (
	"context"
	"errors"
	"path/filepath"
	"strings"

	compozyconfig "github.com/compozy/compozy/internal/config"
	"github.com/compozy/compozy/internal/voice/localmodel"
)

// bootVoiceModels creates the one on-device dictation model store every transport shares, so a
// download started over HTTP is the one a removal over UDS stops. Nothing is downloaded at boot.
func (d *Daemon) bootVoiceModels(ctx context.Context, state *bootState, cleanup *bootCleanup) error {
	if state == nil {
		return errors.New("daemon: boot voice models state is required")
	}
	home := strings.TrimSpace(d.homePaths.HomeDir)
	if home == "" {
		return nil
	}
	// The download outlives the request that started it and the boot context; shutdown closes it.
	store := localmodel.NewStore(context.WithoutCancel(ctx), filepath.Join(home, compozyconfig.VoiceModelsDirName))
	if cleanup != nil {
		cleanup.add(store.Close)
	}
	state.voiceModels = store
	state.deps.VoiceModels = store
	return nil
}
