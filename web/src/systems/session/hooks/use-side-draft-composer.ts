import { useLocale } from "@compozy/i18n/react";
import { isRemoteComputerId } from "@/lib/computer-scope";
import { createClientId } from "@/lib/client-id";
import type { RuntimeSpeed } from "@/lib/api-contract";
import { useAgents } from "@/systems/agent";
import { normalizeRuntimeACPSelections, type RuntimeSelectorValue } from "@/systems/runtime";

import { uploadSessionAttachment } from "../adapters/session-attachment-api";
import type { SessionSideDraft } from "../contexts/session-side-panel-state";
import type { SessionWindowDrawerStore } from "../contexts/session-window-drawer-store";
import {
  resolveSessionContinueRuntime,
  SESSION_CONTINUE_DEFAULT_ROUTE,
  type SessionContinueRuntimeOverride,
} from "../lib/session-continue-runtime";
import type { SessionPayload } from "../types";
import type { SideChatOpenInput } from "./use-open-side-chat";
import { useSessionContinueRuntimeOptions } from "./use-session-continue-runtime-options";

/**
 * The source session's own runtime, shown while the draft keeps its agent: the daemon then opens
 * the side chat on that runtime (`_spec.md` S1), so the picker states what will run.
 */
function parentRuntime(parent: SessionPayload): SessionContinueRuntimeOverride | null {
  const selected = parent.runtime.selected ?? parent.runtime.requested;
  if (!selected?.provider) return null;
  const acpOptions = normalizeRuntimeACPSelections(selected.acp_options);
  const value: RuntimeSelectorValue = {
    provider: selected.provider,
    model: selected.model ?? "",
    reasoning_effort: selected.reasoning_effort ?? "",
    ...(acpOptions ? { acp_options: acpOptions } : {}),
  };
  return { value, speed: selected.speed ?? "normal" };
}

/**
 * A draft's composer model (`_uiux.md` S2): the agent and runtime it opens with, files staged under
 * the source session, and the send. An untouched agent and runtime send no override, so the daemon
 * resolves them; a changed agent starts from that agent's runtime.
 */
export function useSideDraftComposer({
  parent,
  workspaceId,
  draft,
  store,
  openDraft,
  enabled,
}: {
  parent: SessionPayload;
  workspaceId: string;
  draft: SessionSideDraft;
  store: SessionWindowDrawerStore;
  openDraft: (draftId: string, input: SideChatOpenInput) => void;
  enabled: boolean;
}) {
  const locale = useLocale();

  const computerId = parent.computerId;
  const scope = {
    computerId,
    ...(isRemoteComputerId(computerId) ? { profile: parent.profile_name } : {}),
  };
  const agentsQuery = useAgents(workspaceId, { enabled, ...scope });
  const agents = (agentsQuery.data ?? []).filter(agent => agent.kind !== "always_on");
  const agentName = draft.agentName ?? parent.agent_name;
  const agent = agents.find(candidate => candidate.name === agentName);
  const runtimeOptions = useSessionContinueRuntimeOptions(workspaceId, enabled, scope);
  const inherited = draft.agentName === null ? parentRuntime(parent) : null;
  const selection = resolveSessionContinueRuntime(
    {
      agent,
      override: draft.runtime ?? inherited,
      models: runtimeOptions.models,
      providers: runtimeOptions.providers,
      route: SESSION_CONTINUE_DEFAULT_ROUTE,
      // The daemon fills a kept agent's omitted values from the parent's runtime, not the agent's:
      // a choice equal to the agent default but not to the parent's must travel explicitly.
      ...(inherited ? { baseline: inherited.value } : {}),
    },
    locale
  );
  const ready = draft.attachments.filter(item => item.state === "ready" && item.serverId);
  const uploading = draft.attachments.some(item => item.state === "uploading");
  // A failed file blocks the send until the operator removes it: it never leaves silently.
  const failed = draft.attachments.some(item => item.state === "error");
  // The sent question owns the agent, runtime and files until it opens its side chat or returns to
  // the composer. The next message can be typed meanwhile, and it goes to that side chat.
  const sent = draft.opening !== null;
  const canSend =
    !sent &&
    !uploading &&
    !failed &&
    (draft.text.trim() !== "" || ready.length > 0) &&
    !selection.error;

  const edit = (patch: Partial<Pick<SessionSideDraft, "text" | "agentName" | "runtime">>) =>
    store.trigger.sideDraftEdited({ draftId: draft.id, ...patch });

  const upload = (file: File) => {
    const draftId = draft.id;
    const localId = `local-${createClientId()}`;
    store.trigger.sideDraftAttachmentStaged({
      draftId,
      attachment: {
        localId,
        name: file.name,
        mimeType: file.type,
        bytes: file.size,
        serverId: null,
        state: "uploading",
      },
    });
    uploadSessionAttachment(workspaceId, parent.id, file, undefined, computerId).then(
      saved =>
        store.trigger.sideDraftAttachmentSettled({
          draftId,
          localId,
          result: { serverId: saved.id, state: "ready" },
        }),
      (error: unknown) =>
        store.trigger.sideDraftAttachmentSettled({
          draftId,
          localId,
          result: {
            serverId: null,
            state: "error",
            error: error instanceof Error ? error.message : undefined,
          },
        })
    );
  };

  const input = (): SideChatOpenInput => ({
    message: draft.text,
    attachments: ready.map(item => item.serverId ?? ""),
    ...(draft.agentName ? { agentName: draft.agentName } : {}),
    ...(draft.runtime ? { runtime: selection.request } : {}),
  });

  return {
    agents,
    agentsLoading: agentsQuery.isLoading,
    agentsError: agentsQuery.error?.message ?? null,
    agentName,
    runtimeOptions,
    runtimeValue: selection.value,
    runtimeSpeed: selection.speed,
    runtimeError: selection.error,
    canSend,
    sent,
    onTextChange: (text: string) => edit({ text }),
    onAgentChange: (next: string) =>
      edit({ agentName: next === parent.agent_name ? null : next, runtime: null }),
    onRuntimeChange: (value: RuntimeSelectorValue, speed?: RuntimeSpeed) =>
      edit({ runtime: { value, speed: speed ?? selection.speed } }),
    onSpeedChange: (speed: RuntimeSpeed) => edit({ runtime: { value: selection.value, speed } }),
    onAttach: (files: readonly File[]) => files.forEach(upload),
    /** Lossless discard: the draft lets go of the file; the daemon keeps nothing it was sent. */
    onRemoveAttachment: (localId: string) =>
      store.trigger.sideDraftAttachmentsReleased({ draftId: draft.id, localIds: [localId] }),
    send: () => {
      if (canSend) openDraft(draft.id, input());
    },
  };
}

export type SideDraftComposerModel = ReturnType<typeof useSideDraftComposer>;
