import { useLocale } from "@compozy/i18n/react";
import type { OpenUIFenceHost, OpenUIResolveRequest } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";
import { use, useCallback, useMemo } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";

import { resolveSessionComponent } from "../adapters/session-component-api";
import { fenceComponentProvenance } from "../lib/component-provenance";
import { sessionDetailOptions } from "../lib/query-options";
import { sessionComponentLibraryOptions } from "../lib/session-component-query-options";
import {
  hasOpenUIFence,
  refusedResolveOutcome,
  resolvedRecordOutcome,
} from "../lib/session-openui";
import { SessionOpenUIMessageContext } from "../lib/session-openui-message-context-value";
import type { SessionPayload } from "../types";
import { useSessionRuntimeRenderContext } from "./use-session-runtime-render-context";

function selectProfileName(session: SessionPayload): string {
  return session.profile_name;
}

function useOpenUIProfileState(
  active: boolean,
  render: ReturnType<typeof useSessionRuntimeRenderContext>,
  workspaceId: string,
  sessionId: string,
  computerId: string | undefined
) {
  const profileResolved = render?.sessionResolved === true;
  // Prefer the profile already resolved by the enclosing session runtime; fall back to
  // a single non-polling detail read only when rendered inside an active openui fence without one.
  const profile = useQuery({
    ...sessionDetailOptions(workspaceId, sessionId, computerId),
    select: selectProfileName,
    enabled: active && !profileResolved && workspaceId !== "" && sessionId !== "",
    refetchInterval: false,
  });
  return {
    resolvedProfileName: profileResolved
      ? (render?.sessionProfileName ?? "")
      : (profile.data ?? ""),
    profileReady: profileResolved || profile.isSuccess,
    profileErrored: !profileResolved && profile.isError,
  };
}

/**
 * The `openui` fence host of one assistant text part: the session library, the message's
 * snapshots, and a resolver that persists each extension node through the daemon. Text without
 * an `openui` fence, or text outside a session transcript, gets no host and reads nothing.
 */
export function useSessionOpenUIHost(partId: string, text: string): OpenUIFenceHost | undefined {
  const locale = useLocale();
  const message = use(SessionOpenUIMessageContext);
  const render = useSessionRuntimeRenderContext();
  const computerId = useCurrentComputerId();
  const active = message !== null && render !== null && hasOpenUIFence(text);
  const workspaceId = render?.workspaceId ?? "";
  const sessionId = render?.sessionId ?? "";
  const { resolvedProfileName, profileReady, profileErrored } = useOpenUIProfileState(
    active,
    render,
    workspaceId,
    sessionId,
    computerId
  );
  const library = useQuery(
    sessionComponentLibraryOptions(workspaceId, sessionId, resolvedProfileName, {
      enabled: active && profileReady,
      computerId,
    })
  );
  const profileName = resolvedProfileName || undefined;
  // The entry key must name a transcript entry: a live message that is not yet durable shows
  // skeletons until the transcript read reconciles it, so the daemon routes each snapshot.
  const entryKey = message?.entryKey ?? "";
  const durable = active && entryKey !== "" && render?.durableMessageIds.has(entryKey) === true;
  const resolveExtensionNode = useCallback(
    (request: OpenUIResolveRequest) =>
      resolveSessionComponent(
        sessionId,
        profileName,
        {
          entry_key: entryKey,
          fence_index: request.fenceIndex,
          node_path: request.nodePath,
          component: request.component,
          props: request.props,
        },
        undefined,
        computerId
      ).then(resolvedRecordOutcome, refusedResolveOutcome),
    [computerId, entryKey, profileName, sessionId]
  );
  const fenceIndexOffset = message?.fenceOffsets.get(partId) ?? 0;
  const resolvedLibrary = profileErrored || library.isError ? null : library.data;
  const snapshots = message?.snapshots;
  const messageFences = message?.fenceCodes;
  return useMemo(() => {
    if (!active || snapshots === undefined || messageFences === undefined) return undefined;
    return {
      library: resolvedLibrary,
      snapshots,
      fenceIndexOffset,
      messageFences,
      ...(durable ? { resolveExtensionNode } : {}),
      provenance: (componentId: string, block: Parameters<typeof fenceComponentProvenance>[1]) =>
        fenceComponentProvenance(componentId, block, locale),
    };
  }, [
    active,
    durable,
    fenceIndexOffset,
    locale,
    messageFences,
    resolveExtensionNode,
    resolvedLibrary,
    snapshots,
  ]);
}
