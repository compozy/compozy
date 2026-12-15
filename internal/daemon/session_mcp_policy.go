package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"

	"github.com/compozy/compozy/internal/session"
	"github.com/compozy/compozy/internal/store"
	toolspkg "github.com/compozy/compozy/internal/tools"
)

func (r *nativeToolPolicyResolver) applyEffectiveSessionToolPolicy(
	ctx context.Context,
	inputs *toolspkg.PolicyInputs,
	info *session.Info,
) error {
	if info == nil || info.Type == session.SessionTypeTriage {
		return applySessionToolPolicy(inputs, info)
	}
	inputs.AlwaysOnLineage = inputs.AlwaysOnLineage || info.InstanceID != ""
	ctx = session.WithMCPAuthoritySession(ctx, info)
	if toolspkg.IsHostedCatalogRead(ctx) && !mcpAuthorityRead(ctx) {
		return r.applyHostedSessionToolPolicy(ctx, inputs, info.ID)
	}
	policy, err := r.EffectiveMCPAuthority(ctx, info.ID)
	if err != nil {
		return err
	}
	if err := applyNormalizedSessionToolPolicy(inputs, info.ID, policy); err != nil {
		return err
	}
	toolspkg.StampSessionToolPolicyDigest(&inputs.Session)
	return nil
}

func applyNormalizedSessionToolPolicy(
	inputs *toolspkg.PolicyInputs,
	sessionID string,
	policy store.SessionPermissionPolicy,
) error {
	ids := make([]toolspkg.ToolID, 0, len(policy.Tools))
	for i, raw := range policy.Tools {
		id := toolspkg.ToolID(strings.TrimSpace(raw))
		if err := id.Validate(); err != nil {
			return fmt.Errorf("daemon: session %q lineage tools[%d]: %w", sessionID, i, err)
		}
		ids = append(ids, id)
	}
	inputs.Session = toolspkg.SessionToolPolicy{
		Enforced:          true,
		Tools:             ids,
		MCPServers:        slices.Clone(policy.MCPServers),
		MCPByServer:       true,
		ExtensionsInherit: policy.ToolsMode == store.PermissionInherit,
	}
	return nil
}

func (r *nativeToolPolicyResolver) applyHostedSessionToolPolicy(
	ctx context.Context, inputs *toolspkg.PolicyInputs, id string,
) error {
	plan, err := r.planMCPAuthority(ctx, id)
	if err != nil {
		return err
	}
	ceilingTools := plan.policy.Tools
	if plan.root && plan.policy.ToolsMode != store.PermissionList {
		ceilingTools = nil
	}
	ceiling := hostedCeilingKey(ceilingTools, plan.policy.MCPServers, string(plan.policy.ToolsMode), plan.root)
	// Authority enumeration depends on the profile, workspace, and resolved policy, not session identity.
	scope := plan.scope
	scope.SessionID, scope.AgentName = "", ""
	inputs.Session, err = toolspkg.CachedHostedSessionPolicy(ctx, scope, plan.inputs, ceiling,
		func() (toolspkg.SessionToolPolicy, error) {
			policy, cached, err := r.materializeMCPAuthorityWithTools(ctx, &plan)
			if err != nil {
				return toolspkg.SessionToolPolicy{}, err
			}
			if cached != nil && cached.toolsValid {
				sessionPolicy := toolspkg.SessionToolPolicy{
					Enforced:          true,
					Tools:             slices.Clone(cached.validatedToolIDs),
					MCPServers:        slices.Clone(policy.MCPServers),
					MCPByServer:       true,
					ExtensionsInherit: policy.ToolsMode == store.PermissionInherit,
				}
				return sessionPolicy, nil
			}
			var concrete toolspkg.PolicyInputs
			err = applyConcreteSessionToolPolicy(&concrete, id, policy)
			return concrete.Session, err
		})
	return err
}

func hostedCeilingKey(tools, servers []string, intent string, root bool) string {
	hasher := sha256.New()
	var buf [256]byte
	writeInt := func(n int) {
		binary.LittleEndian.PutUint64(buf[:8], uint64(n))
		_, _ = hasher.Write(buf[:8])
	}
	writeStr := func(s string) {
		writeInt(len(s))
		for len(s) > 0 {
			n := copy(buf[:], s)
			_, _ = hasher.Write(buf[:n])
			s = s[n:]
		}
	}
	if root {
		buf[0] = 1
	} else {
		buf[0] = 0
	}
	_, _ = hasher.Write(buf[:1])
	writeStr(intent)
	writeInt(len(tools))
	for _, t := range tools {
		writeStr(t)
	}
	writeInt(len(servers))
	for _, s := range servers {
		writeStr(s)
	}
	var sum [sha256.Size]byte
	hasher.Sum(sum[:0])
	return hex.EncodeToString(sum[:])
}
