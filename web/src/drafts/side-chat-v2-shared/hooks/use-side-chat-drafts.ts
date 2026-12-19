import { useCallback, type Dispatch, type RefObject, type SetStateAction } from "react";

import type { RuntimeSpeed } from "@/lib/api-contract";
import type { RuntimeSelectorValue } from "@/systems/runtime/components/runtime-selector";

import { createEmptyDraftTab } from "../fixtures";
import type {
  SideChatStagedAttachment,
  SideChatV2Item,
  SideDraftTab,
  SideTabSelection,
} from "../types";
import {
  applyAgentSwitchToSide,
  applyReplyToSide,
  buildDraftSideItem,
  isDraftEmpty,
} from "../workspace-helpers";

export interface UseSideChatDraftsParams {
  openSides: readonly SideChatV2Item[];
  draftTabs: readonly SideDraftTab[];
  selection: SideTabSelection | null;
  sideDraftText: Readonly<Record<string, string>>;
  sideDraftAttachments: Readonly<Record<string, SideChatStagedAttachment[]>>;
  agentSwitchTarget: Readonly<Record<string, string | null>>;
  simulateCreateFailureOnDraftId?: string | null;
  draftCounterRef: RefObject<number>;
  sideCounterRef: RefObject<number>;
  setPanelOpen: Dispatch<SetStateAction<boolean>>;
  setOpenSides: Dispatch<SetStateAction<SideChatV2Item[]>>;
  setDraftTabs: Dispatch<SetStateAction<SideDraftTab[]>>;
  setSelection: Dispatch<SetStateAction<SideTabSelection | null>>;
  setSeenRevisions: Dispatch<SetStateAction<Record<string, number>>>;
  setSubagentDrillIn: Dispatch<SetStateAction<{ sideId: string; subagentId: string } | null>>;
  setRenamingSideId: Dispatch<SetStateAction<string | null>>;
  setSideDraftText: Dispatch<SetStateAction<Record<string, string>>>;
  setSideDraftAttachments: Dispatch<SetStateAction<Record<string, SideChatStagedAttachment[]>>>;
  setAgentSwitchTarget: Dispatch<SetStateAction<Record<string, string | null>>>;
  setAgentSwitchRefusal: Dispatch<SetStateAction<Record<string, string | null>>>;
}

export function useSideChatDrafts({
  openSides,
  draftTabs,
  selection,
  sideDraftText,
  sideDraftAttachments,
  agentSwitchTarget,
  simulateCreateFailureOnDraftId,
  draftCounterRef,
  sideCounterRef,
  setPanelOpen,
  setOpenSides,
  setDraftTabs,
  setSelection,
  setSeenRevisions,
  setSubagentDrillIn,
  setRenamingSideId,
  setSideDraftText,
  setSideDraftAttachments,
  setAgentSwitchTarget,
  setAgentSwitchRefusal,
}: UseSideChatDraftsParams) {
  const selectSide = useCallback(
    (sideId: string) => {
      setPanelOpen(true);
      setSelection({ kind: "side", id: sideId });
      setSubagentDrillIn(null);
      setRenamingSideId(null);
      const found = openSides.find(item => item.id === sideId);
      if (found) {
        setSeenRevisions(prev =>
          (prev[sideId] ?? 0) >= found.last_reply_revision
            ? prev
            : { ...prev, [sideId]: found.last_reply_revision }
        );
      }
    },
    [openSides, setPanelOpen, setRenamingSideId, setSeenRevisions, setSelection, setSubagentDrillIn]
  );

  const selectDraft = useCallback(
    (draftId: string) => {
      setPanelOpen(true);
      setSelection({ kind: "draft", draftId });
      setSubagentDrillIn(null);
      setRenamingSideId(null);
    },
    [setPanelOpen, setRenamingSideId, setSelection, setSubagentDrillIn]
  );

  const openNewDraft = useCallback(
    (overrides?: Partial<SideDraftTab>) => {
      setPanelOpen(true);
      setSubagentDrillIn(null);
      setRenamingSideId(null);
      if (!overrides) {
        const existingEmpty = draftTabs.find(isDraftEmpty);
        if (existingEmpty) {
          setSelection({ kind: "draft", draftId: existingEmpty.id });
          return existingEmpty.id;
        }
      }
      const nextId = `draft-${draftCounterRef.current++}`;
      setDraftTabs(prev => [...prev, createEmptyDraftTab(nextId, overrides)]);
      setSelection({ kind: "draft", draftId: nextId });
      return nextId;
    },
    [
      draftCounterRef,
      draftTabs,
      setDraftTabs,
      setPanelOpen,
      setRenamingSideId,
      setSelection,
      setSubagentDrillIn,
    ]
  );

  const discardDraft = useCallback(
    (draftId: string) => {
      const remaining = draftTabs.filter(item => item.id !== draftId);
      setDraftTabs(remaining);
      if (selection?.kind === "draft" && selection.draftId === draftId) {
        if (remaining[0]) setSelection({ kind: "draft", draftId: remaining[0].id });
        else if (openSides[0]) setSelection({ kind: "side", id: openSides[0].id });
        else setSelection(null);
      }
    },
    [draftTabs, openSides, selection, setDraftTabs, setSelection]
  );

  const updateDraft = useCallback(
    (draftId: string, updater: (draft: SideDraftTab) => SideDraftTab) => {
      setDraftTabs(prev => prev.map(item => (item.id === draftId ? updater(item) : item)));
    },
    [setDraftTabs]
  );

  const submitDraft = useCallback(
    (draftId: string) => {
      const draft = draftTabs.find(item => item.id === draftId);
      if (!draft || (draft.text.trim() === "" && draft.attachments.length === 0)) return;
      if (simulateCreateFailureOnDraftId === draftId && !draft.openingError) {
        updateDraft(draftId, item => ({
          ...item,
          openingError: "Couldn’t open the side chat. Try again.",
        }));
        return;
      }
      const newId = `sess-side-new-${sideCounterRef.current++}`;
      const created = buildDraftSideItem(newId, draft);
      setOpenSides(prev => [created, ...prev]);
      setDraftTabs(prev => prev.filter(item => item.id !== draftId));
      setSeenRevisions(prev => ({ ...prev, [newId]: 1 }));
      setSelection({ kind: "side", id: newId });
    },
    [
      draftTabs,
      setDraftTabs,
      setOpenSides,
      setSeenRevisions,
      setSelection,
      sideCounterRef,
      simulateCreateFailureOnDraftId,
      updateDraft,
    ]
  );

  const sendActiveSideMessage = useCallback(
    (sideId: string) => {
      const side = openSides.find(item => item.id === sideId);
      if (!side) return;
      const text = (sideDraftText[sideId] ?? "").trim();
      const attachments = sideDraftAttachments[sideId] ?? [];
      const pendingAgent = agentSwitchTarget[sideId] ?? null;
      if (text === "" && attachments.length === 0) return;

      if (pendingAgent && pendingAgent !== side.agent_name) {
        if (attachments.length > 0) {
          setAgentSwitchRefusal(prev => ({
            ...prev,
            [sideId]: "Files can't go to another agent yet. Send the message alone.",
          }));
          return;
        }
        if (side.busy_switch_refusal) {
          setAgentSwitchRefusal(prev => ({ ...prev, [sideId]: side.busy_switch_refusal ?? null }));
          return;
        }
        setOpenSides(prev =>
          prev.map(item =>
            item.id === sideId ? applyAgentSwitchToSide(item, pendingAgent, text) : item
          )
        );
        // The reply lands on the side chat on screen: the operator sees it, so it is not unread.
        setSeenRevisions(prev => ({ ...prev, [sideId]: side.last_reply_revision + 1 }));
        setSideDraftText(prev => ({ ...prev, [sideId]: "" }));
        setAgentSwitchTarget(prev => ({ ...prev, [sideId]: null }));
        setAgentSwitchRefusal(prev => ({ ...prev, [sideId]: null }));
        return;
      }

      if (side.prompting) {
        const queued = {
          id: crypto.randomUUID(),
          text: [text, ...attachments.map(file => file.name)].filter(Boolean).join(" · "),
        };
        setSideDraftAttachments(prev => ({ ...prev, [sideId]: [] }));
        setOpenSides(prev =>
          prev.map(item =>
            item.id === sideId
              ? {
                  ...item,
                  queued_prompts: [...item.queued_prompts, queued],
                }
              : item
          )
        );
        setSideDraftText(prev => ({ ...prev, [sideId]: "" }));
        return;
      }

      setOpenSides(prev =>
        prev.map(item => (item.id === sideId ? applyReplyToSide(item, text, attachments) : item))
      );
      setSeenRevisions(prev => ({ ...prev, [sideId]: side.last_reply_revision + 1 }));
      setSideDraftText(prev => ({ ...prev, [sideId]: "" }));
      setSideDraftAttachments(prev => ({ ...prev, [sideId]: [] }));
    },
    [
      agentSwitchTarget,
      openSides,
      setAgentSwitchRefusal,
      setAgentSwitchTarget,
      setOpenSides,
      setSeenRevisions,
      setSideDraftAttachments,
      setSideDraftText,
      sideDraftAttachments,
      sideDraftText,
    ]
  );

  const removeQueuedPrompt = useCallback(
    (sideId: string, promptId: string) => {
      setOpenSides(prev =>
        prev.map(item =>
          item.id === sideId
            ? {
                ...item,
                queued_prompts: item.queued_prompts.filter(prompt => prompt.id !== promptId),
              }
            : item
        )
      );
    },
    [setOpenSides]
  );

  const updateSideRuntime = useCallback(
    (sideId: string, next: RuntimeSelectorValue, speed?: RuntimeSpeed) => {
      setOpenSides(prev =>
        prev.map(item =>
          item.id === sideId ? { ...item, runtime: next, speed: speed ?? item.speed } : item
        )
      );
    },
    [setOpenSides]
  );

  return {
    selectSide,
    selectDraft,
    openNewDraft,
    discardDraft,
    updateDraft,
    submitDraft,
    sendActiveSideMessage,
    removeQueuedPrompt,
    updateSideRuntime,
  };
}
