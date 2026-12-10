import { LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { GLOBAL_SCOPE, type AgentPayload } from "@/systems/agent";
import type { ProviderModelPayload } from "@/systems/model-catalog";
import type { ProviderSummary } from "@/systems/providers";

import { sessionComputerOf } from "./session-row-ref";
import { sessionRuntimeProjection } from "./session-runtime-projection";
import type { SessionPayload } from "../types";

export interface SessionRuntimeCatalogEntry {
  providers: readonly ProviderSummary[] | undefined;
  models: readonly ProviderModelPayload[] | undefined;
}

export interface PreloadedAgentCatalogState {
  byKey: Readonly<Record<string, readonly AgentPayload[] | undefined>>;
  selectedWorkspace: string | null;
  currentProfile: string;
}

export interface ComputerCatalogRequirement {
  computerId: ComputerId;
  hasProvider: boolean;
  hasModel: boolean;
}

export interface AgentScopeCatalogRequirement {
  key: string;
  layer: string | null;
  profile: string;
  computerId: ComputerId;
}

export const EMPTY_RUNTIME_CATALOG: SessionRuntimeCatalogEntry = {
  providers: undefined,
  models: undefined,
};

const SCOPE_LIST_SEP = "\x1f";

export function agentScopeKey(
  computerId: ComputerId | undefined,
  layer: string | null,
  profile: string
): string {
  return `${computerId ?? LOCAL_COMPUTER_ID}\0${layer ?? ""}\0${profile}`;
}

export function resolveAgentLayer(
  workspace: string | null | undefined,
  selectedWorkspace: string | null
): string | null {
  const target = workspace === undefined ? selectedWorkspace : workspace;
  return target === GLOBAL_SCOPE ? null : target || null;
}

export function collectSessionCatalogRequirements(
  sessions: readonly SessionPayload[],
  selectedWorkspace: string | null,
  currentProfile: string,
  includeAgentIdentity: boolean
): {
  computerKey: string;
  agentScopeKeyList: string;
} {
  const computers = new Map<string, ComputerCatalogRequirement>();
  const agentScopes = new Set<string>();

  for (const session of sessions) {
    const computerId = sessionComputerOf(session);
    const { current, next } = sessionRuntimeProjection(session.runtime);
    const needsDefaults = !current && Boolean(session.profile_name);
    const hasProvider = Boolean(current?.provider.trim() || next?.provider.trim() || needsDefaults);
    const hasModel = Boolean(
      (current?.provider.trim() && current.model?.trim()) ||
      (next?.provider.trim() && next.model?.trim()) ||
      needsDefaults
    );
    const existingComputer = computers.get(computerId);
    if (existingComputer) {
      existingComputer.hasProvider = existingComputer.hasProvider || hasProvider;
      existingComputer.hasModel = existingComputer.hasModel || hasModel;
    } else {
      computers.set(computerId, { computerId, hasProvider, hasModel });
    }

    if (includeAgentIdentity || needsDefaults) {
      const layer = resolveAgentLayer(session.workspace_id, selectedWorkspace);
      const profile = session.profile_name || currentProfile;
      agentScopes.add(agentScopeKey(computerId, layer, profile));
    }
  }

  const computerKey = [...computers.values()]
    .sort((a, b) => a.computerId.localeCompare(b.computerId))
    .map(entry => `${entry.computerId}\0${entry.hasProvider ? 1 : 0}\0${entry.hasModel ? 1 : 0}`)
    .join(SCOPE_LIST_SEP);
  const agentScopeKeyList = [...agentScopes].sort().join(SCOPE_LIST_SEP);
  return { computerKey, agentScopeKeyList };
}

export function parseComputerCatalogRequirements(
  computerKey: string
): ComputerCatalogRequirement[] {
  if (!computerKey) return [];
  return computerKey.split(SCOPE_LIST_SEP).map(item => {
    const [computerId = LOCAL_COMPUTER_ID, hasProvider = "0", hasModel = "0"] = item.split("\0");
    return {
      computerId: computerId as ComputerId,
      hasProvider: hasProvider === "1",
      hasModel: hasModel === "1",
    };
  });
}

export function parseAgentScopeCatalogRequirements(
  agentScopeKeyList: string
): AgentScopeCatalogRequirement[] {
  if (!agentScopeKeyList) return [];
  return agentScopeKeyList.split(SCOPE_LIST_SEP).map(key => {
    const [computerId = LOCAL_COMPUTER_ID, layerRaw = "", profile = "default"] = key.split("\0");
    return {
      key,
      computerId: computerId as ComputerId,
      layer: layerRaw || null,
      profile,
    };
  });
}
