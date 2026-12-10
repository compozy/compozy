import type { OpenUIFenceHost, OpenUIResolveRequest } from "@compozy/ui";
import { useQuery } from "@tanstack/react-query";
import { use } from "react";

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

/**
 * The `openui` fence host of one assistant text part: the session library, the message's
 * snapshots, and a resolver that persists each extension node through the daemon. Text without
 * an `openui` fence, or text outside a session transcript, gets no host and reads nothing.
 */
export function useSessionOpenUIHost(partId: string, text: string): OpenUIFenceHost | undefined {
  const message = use(SessionOpenUIMessageContext);
  const render = useSessionRuntimeRenderContext();
  const computerId = useCurrentComputerId();
  const active = message !== null && render !== null && hasOpenUIFence(text);
  const workspaceId = render?.workspaceId ?? "";
  const sessionId = render?.sessionId ?? "";
  // The detail read is already live for an open session; `select` keeps rerenders to the profile.
  const profile = useQuery({
    ...sessionDetailOptions(workspaceId, sessionId, computerId),
    select: selectProfileName,
  });
  const library = useQuery(
    sessionComponentLibraryOptions(workspaceId, sessionId, profile.data ?? "", {
      enabled: active && profile.isSuccess,
      computerId,
    })
  );
  if (!active || message === null) return undefined;
  const profileName = profile.data || undefined;
  // The entry key must name a transcript entry: a live message that is not yet durable shows
  // skeletons until the transcript read reconciles it, so the daemon routes each snapshot.
  const durable = render?.durableMessageIds.has(message.entryKey) === true;
  const resolveExtensionNode = (request: OpenUIResolveRequest) =>
    resolveSessionComponent(
      sessionId,
      profileName,
      {
        entry_key: message.entryKey,
        fence_index: request.fenceIndex,
        node_path: request.nodePath,
        component: request.component,
        props: request.props,
      },
      undefined,
      computerId
    ).then(resolvedRecordOutcome, refusedResolveOutcome);
  return {
    library: profile.isError || library.isError ? null : library.data,
    snapshots: message.snapshots,
    fenceIndexOffset: message.fenceOffsets.get(partId) ?? 0,
    messageFences: message.fenceCodes,
    ...(durable ? { resolveExtensionNode } : {}),
    provenance: fenceComponentProvenance,
  };
}
