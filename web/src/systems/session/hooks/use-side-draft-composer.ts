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
import type { SideChatOpenInput, SideChatOpenOutcome } from "./use-open-side-chat";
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
  openDraft: (draftId: string, input: SideChatOpenInput) => Promise<SideChatOpenOutcome>;
  enabled: boolean;
}) {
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
  const selection = resolveSessionContinueRuntime({
    agent,
    override: draft.runtime ?? inherited,
    models: runtimeOptions.models,
    providers: runtimeOptions.providers,
    route: SESSION_CONTINUE_DEFAULT_ROUTE,
  });
  const ready = draft.attachments.filter(item => item.state === "ready" && item.serverId);
  const uploading = draft.attachments.some(item => item.state === "uploading");
  const opening = draft.opening !== null && draft.opening.error === null;
  const canSend =
    !opening && !uploading && (draft.text.trim() !== "" || ready.length > 0) && !selection.error;

  const edit = (patch: Partial<Pick<SessionSideDraft, "text" | "agentName" | "runtime">>) =>
    store.trigger.sideDraftEdited({ draftId: draft.id, ...patch });

  const upload = (file: File) => {
    const localId = `local-${createClientId()}`;
    const base = { localId, name: file.name, mimeType: file.type, bytes: file.size };
    const stage = (
      patch: Pick<SessionSideDraft["attachments"][number], "serverId" | "state"> & {
        error?: string;
      }
    ) =>
      store.trigger.sideDraftAttachmentStaged({
        draftId: draft.id,
        attachment: { ...base, ...patch },
      });
    stage({ serverId: null, state: "uploading" });
    uploadSessionAttachment(workspaceId, parent.id, file, undefined, computerId).then(
      saved => stage({ serverId: saved.id, state: "ready" }),
      (error: unknown) =>
        stage({
          serverId: null,
          state: "error",
          error: error instanceof Error ? error.message : undefined,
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
    runtimeError: draft.runtime ? selection.error : null,
    canSend,
    opening,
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
    /** The open payload, for Send and for Retry with the same key. */
    input,
    send: () => {
      if (canSend) void openDraft(draft.id, input());
    },
  };
}

export type SideDraftComposerModel = ReturnType<typeof useSideDraftComposer>;
