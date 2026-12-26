import {
  type SessionPayload,
  type SessionSideDraft,
  SessionSideDraftComposer,
  SessionSidePanelBody,
  useSessionCommands,
  useSideDraftComposer,
} from "@/systems/session";

import type { SessionWindowSideChat } from "./use-session-window-side-chat";

/**
 * A side chat draft in the panel (`_uiux.md` S2): who will answer and on what, the question
 * it sent until its side chat opens (after a failure, Retry sends the same request and Edit puts it
 * back in the composer), and its composer. A viewer reads the
 * draft but cannot send it.
 */
export function SessionSideDraftPane({
  chat,
  draft,
  parent,
  workspaceId,
  readOnly,
}: {
  chat: SessionWindowSideChat;
  draft: SessionSideDraft;
  parent: SessionPayload;
  workspaceId: string;
  readOnly: boolean;
}) {
  const model = useSideDraftComposer({
    parent,
    workspaceId,
    draft,
    store: chat.store,
    openDraft: chat.opener.openDraft,
    enabled: !readOnly,
  });
  const commands = useSessionCommands(workspaceId, parent.id, { enabled: !readOnly });
  const runtime = model.runtimeValue;
  const modelLabel =
    model.runtimeOptions.models.find(
      option => option.provider === runtime.provider && option.id === runtime.model
    )?.name ?? runtime.model;
  return (
    <SessionSidePanelBody
      state={{
        kind: "draft",
        hero: {
          agentName: model.agentName,
          agent: model.agents.find(agent => agent.name === model.agentName),
          provider: runtime.provider,
          modelLabel,
          quoted: draft.text.trimStart().startsWith(">"),
        },
        question: draft.opening
          ? {
              message: draft.opening.message,
              attachments: draft.opening.attachments.flatMap(({ serverId, name, mimeType }) =>
                serverId ? [{ id: serverId, name, mimeType }] : []
              ),
              error: draft.opening.error,
              workspaceId,
              sessionId: parent.id,
              computerId: parent.computerId,
            }
          : null,
        onRetry: () => chat.opener.retry(draft.id),
        onEdit: () => chat.opener.edit(draft.id),
        readOnly,
        composer: (
          <SessionSideDraftComposer
            commands={commands.catalog?.inlineSkills ?? []}
            disabled={readOnly}
            draft={draft}
            model={model}
            parent={parent}
            workspaceId={workspaceId}
          />
        ),
      }}
    />
  );
}
