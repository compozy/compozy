import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import { notifyUser } from "@/lib/user-feedback";
import type { FileReference } from "@/systems/files";
import {
  attachToSessionComposer,
  canPromptSession,
  getSessionDisplayTitle,
  isSideChatSession,
  sessionDetailOptions,
  sessionFileReferenceText,
  type SessionPayload,
} from "@/systems/session";
import { USER_SCOPE_SELECTOR } from "@/systems/workspace";

import { useAttentionJump } from "../../../hooks/use-attention-jump";
import { useOsShell } from "../../../hooks/use-os-shell";
import { filesChatTargets, type FilesChatTarget } from "../../../lib/files-chat-target";
import { recentSessionWindows, sessionWindowsBeside } from "../../../lib/session-windows";
import { filesWindowOpener } from "../../../stores/files-window-openers-store";

interface Delivery {
  session: SessionPayload;
  reference: FileReference;
}

/**
 * Add to chat for one Files window. It picks the session, puts the text after the draft in that
 * session's composer, and shows the session. Nothing is sent: the operator finishes the message.
 * With no session to pick, `choosing` holds the file until the operator chooses one.
 */
export function useFilesAddToChat(windowId: string, workspaceId: string, computerId: ComputerId) {
  const locale = useLocale();
  const queryClient = useQueryClient();
  const { coordinator, manager } = useOsShell();
  const jump = useAttentionJump();
  const [choosing, setChoosing] = useState<FileReference | null>(null);

  /** Hands the text to a session on `sessionComputer`, and names the session in a toast. */
  const stage = async ({ session, reference }: Delivery, sessionComputer: ComputerId) => {
    const text = await sessionFileReferenceText(
      queryClient,
      {
        sessionId: session.id,
        workspaceId: session.workspace_id || USER_SCOPE_SELECTOR,
        computerId: sessionComputer,
      },
      reference
    );
    attachToSessionComposer(session.id, sessionComputer, { text });
    notifyUser({
      message: m.shell_apps_added_to_session(
        { session: getSessionDisplayTitle(session, undefined, locale) },
        { locale }
      ),
      tone: "success",
    });
  };

  const show = (session: SessionPayload) => {
    const state = manager.getState();
    const open = [
      ...sessionWindowsBeside(state, windowId, computerId),
      ...recentSessionWindows(state, computerId),
    ].find(item => item.sessionId === session.id);
    if (open) {
      void coordinator.userActivateWindow(open.window.id);
      return;
    }
    jump({
      sessionId: session.id,
      computerId,
      agentName: session.agent_name,
      workspaceId: session.workspace_id ?? "",
      placement: "split",
    });
  };

  /** The session, while its composer can take text; null for one that is gone or read-only. */
  const promptable = async (target: FilesChatTarget): Promise<SessionPayload | null> => {
    try {
      const session = await queryClient.fetchQuery(
        sessionDetailOptions(target.workspaceId, target.sessionId, computerId)
      );
      return canPromptSession(session) && !isSideChatSession(session) ? session : null;
    } catch {
      return null;
    }
  };

  const onError = () =>
    notifyUser({ message: m.shell_apps_couldnt_add_to_chat({}, { locale }), tone: "error" });

  const deliver = async (delivery: Delivery) => {
    await stage(delivery, computerId);
    show(delivery.session);
  };

  const { mutate: add } = useMutation({
    mutationFn: async (reference: FileReference) => {
      const openerSessionId = filesWindowOpener(windowId);
      const source = { windowId, workspaceId, computerId, openerSessionId };
      for (const target of filesChatTargets(manager.getState(), source)) {
        const session = await promptable(target);
        if (!session) continue;
        await deliver({ session, reference });
        return;
      }
      setChoosing(reference);
    },
    onError,
  });
  const { mutate: addTo } = useMutation({ mutationFn: deliver, onError });

  return {
    /** Adds the file to the best session, or asks which one. */
    add: (reference: FileReference) => add(reference),
    choosing,
    choose: (session: SessionPayload) => {
      if (choosing) addTo({ session, reference: choosing });
      setChoosing(null);
    },
    cancel: () => setChoosing(null),
    /** The create dialog opens the new session itself; its composer takes the waiting text. */
    addToCreated: (reference: FileReference, session: SessionPayload, created: ComputerId) =>
      void stage({ session, reference }, created).catch(onError),
  };
}
