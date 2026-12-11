import { use, type ReactNode } from "react";

import { AgentIdentityCatalogContext, noAgentCatalog } from "@/systems/agent";

import {
  PreloadedAgentCatalogMapContext,
  PreloadedRuntimeCatalogMapContext,
  SessionAgentDefaultsContext,
  SessionRuntimeCatalogContext,
  usePreloadedAgentDefaults,
  usePreloadedAgentIdentityCatalog,
  usePreloadedRuntimeCatalog,
  useSessionCatalogMetadata,
} from "../hooks/use-session-catalog-metadata";
import type { SessionPayload } from "../types";
import { SessionRowMenus } from "./session-row-actions";

/**
 * Deduplicates provider, model, and agent catalog queries across every card or row in a session
 * surface so a 100-card board registers ~3 TanStack Query observers instead of ~500.
 */
export function SessionCatalogMetadataProvider({
  sessions,
  children,
}: {
  sessions: readonly SessionPayload[];
  children: ReactNode;
}) {
  const parentAgentCatalog = use(AgentIdentityCatalogContext);
  const hasParentAgentCatalog = parentAgentCatalog !== noAgentCatalog;
  const { runtimeByComputer, agentState } = useSessionCatalogMetadata(
    sessions,
    hasParentAgentCatalog
  );

  const inner = (
    <PreloadedRuntimeCatalogMapContext value={runtimeByComputer}>
      <PreloadedAgentCatalogMapContext value={agentState}>
        <SessionRuntimeCatalogContext value={usePreloadedRuntimeCatalog}>
          <SessionAgentDefaultsContext value={usePreloadedAgentDefaults}>
            <SessionRowMenus>{children}</SessionRowMenus>
          </SessionAgentDefaultsContext>
        </SessionRuntimeCatalogContext>
      </PreloadedAgentCatalogMapContext>
    </PreloadedRuntimeCatalogMapContext>
  );

  if (!hasParentAgentCatalog) return inner;

  return (
    <AgentIdentityCatalogContext value={usePreloadedAgentIdentityCatalog}>
      {inner}
    </AgentIdentityCatalogContext>
  );
}
