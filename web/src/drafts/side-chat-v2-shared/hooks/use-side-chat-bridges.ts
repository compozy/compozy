import { toast } from "@compozy/ui";
import { useCallback, type Dispatch, type RefObject, type SetStateAction } from "react";

import { DEFAULT_MAIN_RUNTIME } from "../fixtures";
import type {
  SideChatStagedAttachment,
  SideChatV2Item,
  SideDraftTab,
  SideTabSelection,
} from "../types";
import {
  applyMcpCheckToSide,
  applySubagentClarificationToSide,
  applySubagentPermissionToSide,
  buildCreatedSideItem,
  formatQuotedExcerpt,
  isDraftEmpty,
  nextSampleAttachment,
} from "../workspace-helpers";

export interface UseSideChatBridgesParams {
  draftTabs: readonly SideDraftTab[];
  mainReadOnly: boolean;
  mainComposerDraft: string;
  mainComposerAttachments: readonly SideChatStagedAttachment[];
  mainComposerRef: RefObject<HTMLTextAreaElement | null>;
  sideCounterRef: RefObject<number>;
  setOpenSides: Dispatch<SetStateAction<SideChatV2Item[]>>;
  setSeenRevisions: Dispatch<SetStateAction<Record<string, number>>>;
  setPanelOpen: Dispatch<SetStateAction<boolean>>;
  setSelection: Dispatch<SetStateAction<SideTabSelection | null>>;
  setSubagentDrillIn: Dispatch<SetStateAction<{ sideId: string; subagentId: string } | null>>;
  setMainComposerDraft: Dispatch<SetStateAction<string>>;
  setMainComposerAttachments: Dispatch<SetStateAction<SideChatStagedAttachment[]>>;
  setSideDraftAttachments: Dispatch<SetStateAction<Record<string, SideChatStagedAttachment[]>>>;
  openNewDraft: (overrides?: Partial<SideDraftTab>) => string;
  updateDraft: (draftId: string, updater: (d: SideDraftTab) => SideDraftTab) => void;
}

export function useSideChatBridges({
  draftTabs,
  mainReadOnly,
  mainComposerDraft,
  mainComposerAttachments,
  mainComposerRef,
  sideCounterRef,
  setOpenSides,
  setSeenRevisions,
  setPanelOpen,
  setSelection,
  setSubagentDrillIn,
  setMainComposerDraft,
  setMainComposerAttachments,
  setSideDraftAttachments,
  openNewDraft,
  updateDraft,
}: UseSideChatBridgesParams) {
  const checkMcpServer = useCallback(
    (sideId: string, serverName: string) => {
      setOpenSides(prev =>
        prev.map(item => (item.id === sideId ? applyMcpCheckToSide(item, serverName) : item))
      );
      toast.message(`Checked ${serverName}: server is ready`);
    },
    [setOpenSides]
  );

  const resolveSubagentPermission = useCallback(
    (sideId: string, subagentId: string, decision: string) => {
      setOpenSides(prev =>
        prev.map(side =>
          side.id === sideId ? applySubagentPermissionToSide(side, subagentId, decision) : side
        )
      );
      toast.message(
        decision.startsWith("allow") ? "Approved subagent action" : "Declined subagent action"
      );
    },
    [setOpenSides]
  );

  const answerSubagentClarification = useCallback(
    (sideId: string, subagentId: string, optionId: string) => {
      setOpenSides(prev =>
        prev.map(side =>
          side.id === sideId ? applySubagentClarificationToSide(side, subagentId, optionId) : side
        )
      );
      toast.message("Sent answer to subagent");
    },
    [setOpenSides]
  );

  const askExcerptInSideChat = useCallback(
    (excerpt: string) => {
      const quoted = formatQuotedExcerpt(excerpt);
      const existingEmpty = draftTabs.find(isDraftEmpty);
      if (existingEmpty) {
        updateDraft(existingEmpty.id, item => ({ ...item, text: quoted, quotedFromMain: true }));
        setPanelOpen(true);
        setSelection({ kind: "draft", draftId: existingEmpty.id });
        setSubagentDrillIn(null);
        return;
      }
      openNewDraft({ text: quoted, quotedFromMain: true });
    },
    [draftTabs, openNewDraft, setPanelOpen, setSelection, setSubagentDrillIn, updateDraft]
  );

  const sendSideAnswerToMain = useCallback(
    (text: string) => {
      if (mainReadOnly) return;
      setMainComposerDraft(prev => (prev.trim() ? `${prev.trimEnd()}\n\n${text}` : text));
      mainComposerRef.current?.focus();
      toast.message("Added to main composer");
    },
    [mainComposerRef, mainReadOnly, setMainComposerDraft]
  );

  const submitMainComposer = useCallback(() => {
    const trimmed = mainComposerDraft.trim();
    const match = /^\/(side|btw)(?:\s+([\s\S]*))?$/i.exec(trimmed);
    if (!match) {
      if (trimmed || mainComposerAttachments.length > 0) toast.message("Sent to main session");
      setMainComposerDraft("");
      setMainComposerAttachments([]);
      return;
    }
    const question = (match[2] ?? "").trim();
    if (!question && mainComposerAttachments.length === 0) {
      openNewDraft();
      setMainComposerDraft("");
      return;
    }
    const consumedAttachments = [...mainComposerAttachments];
    const newId = `sess-side-cmd-${sideCounterRef.current++}`;
    const created = buildCreatedSideItem({
      id: newId,
      title: question.slice(0, 48) || consumedAttachments[0]?.name || "Side chat",
      agentName: "general",
      runtime: { ...DEFAULT_MAIN_RUNTIME },
      speed: "normal",
      userText:
        question ||
        `[${consumedAttachments.length} attachment${consumedAttachments.length === 1 ? "" : "s"}]`,
      assistantText: consumedAttachments.length
        ? "I’ll check the attached files first."
        : "I’ll check that now.",
      attachments: consumedAttachments,
    });
    setOpenSides(prev => [created, ...prev]);
    setSeenRevisions(prev => ({ ...prev, [newId]: 1 }));
    setPanelOpen(true);
    setSelection({ kind: "side", id: newId });
    setSubagentDrillIn(null);
    setMainComposerDraft("");
    setMainComposerAttachments([]);
    toast.message(`Opened side chat via /${match[1]?.toLowerCase()}`);
  }, [
    mainComposerAttachments,
    mainComposerDraft,
    openNewDraft,
    setMainComposerAttachments,
    setMainComposerDraft,
    setOpenSides,
    setPanelOpen,
    setSeenRevisions,
    setSelection,
    setSubagentDrillIn,
    sideCounterRef,
  ]);

  const addSampleAttachmentToDraft = useCallback(
    (draftId: string) => {
      const id = crypto.randomUUID();
      updateDraft(draftId, item => ({
        ...item,
        attachments: [...item.attachments, nextSampleAttachment(item.attachments, "draft", id)],
      }));
    },
    [updateDraft]
  );

  const addSampleAttachmentToSide = useCallback(
    (sideId: string) => {
      const id = crypto.randomUUID();
      setSideDraftAttachments(prev => {
        const current = prev[sideId] ?? [];
        return { ...prev, [sideId]: [...current, nextSampleAttachment(current, "side", id)] };
      });
    },
    [setSideDraftAttachments]
  );

  return {
    checkMcpServer,
    resolveSubagentPermission,
    answerSubagentClarification,
    askExcerptInSideChat,
    sendSideAnswerToMain,
    submitMainComposer,
    addSampleAttachmentToDraft,
    addSampleAttachmentToSide,
  };
}
