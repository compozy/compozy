import { toast } from "@compozy/ui";
import { useCallback, useRef, useState } from "react";

import type { RuntimeSpeed } from "@/lib/api-contract";
import type { RuntimeSelectorValue } from "@/systems/runtime/components/runtime-selector";
import type { SideMainStatusKind } from "@/systems/session/lib/session-side";

import {
  createEmptyDraftTab,
  createInitialClosedSides,
  createInitialOpenSides,
  createInitialSeenRevisions,
} from "./fixtures";
import type {
  SideChatStagedAttachment,
  SideChatV2Item,
  SideDraftTab,
  SideTabSelection,
} from "./types";
import { useSideChatBridges } from "./use-side-chat-bridges";
import {
  applyAgentSwitchToSide,
  applyReplyToSide,
  buildDraftSideItem,
  buildStoppedSideItem,
  isDraftEmpty,
} from "./workspace-helpers";

export interface SideChatDeleteConflict {
  kind: "family_changed" | "not_side";
  message: string;
  updatedSubagentCount?: number;
}

export interface SideChatWorkspaceInit {
  openSides?: SideChatV2Item[];
  closedSides?: SideChatV2Item[];
  draftTabs?: SideDraftTab[];
  selection?: SideTabSelection | null;
  panelOpen?: boolean;
  mainStatusKind?: SideMainStatusKind;
  mainReadOnly?: boolean;
  mainComposerDraft?: string;
  mainComposerAttachments?: SideChatStagedAttachment[];
  initialRenameSideId?: string | null;
  initialDeleteSideId?: string | null;
  initialDeleteConflict?: SideChatDeleteConflict | null;
  initialCloseConfirmSideId?: string | null;
  initialClosedPopoverOpen?: boolean;
  initialMoreActionsOpen?: boolean;
  initialMcpPopoverOpen?: boolean;
  initialSubagentDrillIn?: { sideId: string; subagentId: string } | null;
  initialPromotedBanner?: { title: string } | null;
  initialAgentSwitchTarget?: Record<string, string | null>;
  initialAgentSwitchRefusal?: Record<string, string | null>;
  initialSideDraftText?: Record<string, string>;
  initialSideDraftAttachments?: Record<string, SideChatStagedAttachment[]>;
  simulateCreateFailureOnDraftId?: string | null;
}

export function useSideChatWorkspace(init: SideChatWorkspaceInit = {}) {
  const initialSides = init.openSides ?? createInitialOpenSides();
  const initialDrafts = init.draftTabs ?? [];
  const defaultSelection: SideTabSelection | null =
    init.selection !== undefined
      ? init.selection
      : initialSides[0]
        ? { kind: "side", id: initialSides[0].id }
        : initialDrafts[0]
          ? { kind: "draft", draftId: initialDrafts[0].id }
          : null;

  const [panelOpen, setPanelOpen] = useState(init.panelOpen ?? true);
  const [openSides, setOpenSides] = useState<SideChatV2Item[]>(initialSides);
  const [closedSides, setClosedSides] = useState<SideChatV2Item[]>(
    () => init.closedSides ?? createInitialClosedSides()
  );
  const [draftTabs, setDraftTabs] = useState<SideDraftTab[]>(initialDrafts);
  const [selection, setSelection] = useState<SideTabSelection | null>(defaultSelection);
  const [seenRevisions, setSeenRevisions] = useState<Record<string, number>>(() =>
    createInitialSeenRevisions(initialSides)
  );
  const [sideDraftText, setSideDraftText] = useState<Record<string, string>>(
    init.initialSideDraftText ?? {}
  );
  const [sideDraftAttachments, setSideDraftAttachments] = useState<
    Record<string, SideChatStagedAttachment[]>
  >(init.initialSideDraftAttachments ?? {});
  const [agentSwitchTarget, setAgentSwitchTarget] = useState<Record<string, string | null>>(
    init.initialAgentSwitchTarget ?? {}
  );
  const [agentSwitchRefusal, setAgentSwitchRefusal] = useState<Record<string, string | null>>(
    init.initialAgentSwitchRefusal ?? {}
  );
  const [renamingSideId, setRenamingSideId] = useState<string | null>(
    init.initialRenameSideId ?? null
  );
  const [deleteDialogSideId, setDeleteDialogSideId] = useState<string | null>(
    init.initialDeleteSideId ?? null
  );
  const [deleteConflict, setDeleteConflict] = useState<SideChatDeleteConflict | null>(
    init.initialDeleteConflict ?? null
  );
  const [closeConfirmSideId, setCloseConfirmSideId] = useState<string | null>(
    init.initialCloseConfirmSideId ?? null
  );
  const [closedPopoverOpen, setClosedPopoverOpen] = useState(
    init.initialClosedPopoverOpen ?? false
  );
  const [moreActionsOpen, setMoreActionsOpen] = useState(init.initialMoreActionsOpen ?? false);
  const [mcpPopoverOpen, setMcpPopoverOpen] = useState(init.initialMcpPopoverOpen ?? false);
  const [subagentDrillIn, setSubagentDrillIn] = useState<{
    sideId: string;
    subagentId: string;
  } | null>(init.initialSubagentDrillIn ?? null);
  const [promotedBanner, setPromotedBanner] = useState<{ title: string } | null>(
    init.initialPromotedBanner ?? null
  );
  const [mainStatusKind] = useState<SideMainStatusKind>(init.mainStatusKind ?? "working");
  const [mainReadOnly] = useState(init.mainReadOnly ?? false);
  const [mainComposerDraft, setMainComposerDraft] = useState(init.mainComposerDraft ?? "");
  const [mainComposerAttachments, setMainComposerAttachments] = useState<
    SideChatStagedAttachment[]
  >(init.mainComposerAttachments ?? []);

  const draftCounterRef = useRef(initialDrafts.length + 1);
  const sideCounterRef = useRef(1);
  const mainComposerRef = useRef<HTMLTextAreaElement | null>(null);

  const advanceAfterRemoval = useCallback(
    (removedId: string, remaining: readonly SideChatV2Item[], ensureDraft = false) => {
      if (selection?.kind === "side" && selection.id === removedId) {
        if (remaining[0]) setSelection({ kind: "side", id: remaining[0].id });
        else if (draftTabs[0]) setSelection({ kind: "draft", draftId: draftTabs[0].id });
        else if (ensureDraft) {
          const nextDraft = createEmptyDraftTab(`draft-${draftCounterRef.current++}`);
          setDraftTabs([nextDraft]);
          setSelection({ kind: "draft", draftId: nextDraft.id });
        } else setSelection(null);
      }
      if (subagentDrillIn?.sideId === removedId) setSubagentDrillIn(null);
    },
    [draftTabs, selection, subagentDrillIn]
  );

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
    [openSides]
  );

  const selectDraft = useCallback((draftId: string) => {
    setPanelOpen(true);
    setSelection({ kind: "draft", draftId });
    setSubagentDrillIn(null);
    setRenamingSideId(null);
  }, []);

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
    [draftTabs]
  );

  const discardDraft = useCallback(
    (draftId: string) => {
      setDraftTabs(prev => {
        const remaining = prev.filter(item => item.id !== draftId);
        if (selection?.kind === "draft" && selection.draftId === draftId) {
          if (remaining[0]) setSelection({ kind: "draft", draftId: remaining[0].id });
          else if (openSides[0]) setSelection({ kind: "side", id: openSides[0].id });
          else setSelection(null);
        }
        return remaining;
      });
    },
    [openSides, selection]
  );

  const updateDraft = useCallback((draftId: string, updater: (d: SideDraftTab) => SideDraftTab) => {
    setDraftTabs(prev => prev.map(item => (item.id === draftId ? updater(item) : item)));
  }, []);

  const submitDraft = useCallback(
    (draftId: string) => {
      const draft = draftTabs.find(item => item.id === draftId);
      if (!draft || (draft.text.trim() === "" && draft.attachments.length === 0)) return;
      if (init.simulateCreateFailureOnDraftId === draftId && !draft.openingError) {
        updateDraft(draftId, item => ({
          ...item,
          openingError:
            "Couldn't open the side chat. The daemon rejected the pre-commit staging batch.",
        }));
        return;
      }
      const newId = `sess-side-new-${sideCounterRef.current++}`;
      setOpenSides(prev => [buildDraftSideItem(newId, draft), ...prev]);
      setDraftTabs(prev => prev.filter(item => item.id !== draftId));
      setSeenRevisions(prev => ({ ...prev, [newId]: 1 }));
      setSelection({ kind: "side", id: newId });
    },
    [draftTabs, init.simulateCreateFailureOnDraftId, updateDraft]
  );

  const renameSide = useCallback((sideId: string, nextTitle: string): string | null => {
    const trimmed = nextTitle.trim();
    if (trimmed.length === 0) return "Name cannot be blank.";
    if (trimmed.length > 64) return "Name must be 64 characters or fewer.";
    setOpenSides(prev =>
      prev.map(item => (item.id === sideId ? { ...item, name: trimmed } : item))
    );
    setRenamingSideId(null);
    return null;
  }, []);

  const stopSide = useCallback((sideId: string) => {
    setOpenSides(prev =>
      prev.map(item => (item.id === sideId ? buildStoppedSideItem(item) : item))
    );
    toast("Side chat stopped");
  }, []);

  const archiveSideImmediate = useCallback(
    (sideId: string) => {
      const target = openSides.find(item => item.id === sideId);
      if (!target) return;
      const remaining = openSides.filter(item => item.id !== sideId);
      setOpenSides(remaining);
      setClosedSides(prev => [
        {
          ...target,
          state: "stopped",
          badge: "stopped",
          prompting: false,
          archived_at: new Date().toISOString(),
        },
        ...prev,
      ]);
      setCloseConfirmSideId(null);
      advanceAfterRemoval(sideId, remaining, true);
    },
    [advanceAfterRemoval, openSides]
  );

  const requestCloseSide = useCallback(
    (sideId: string) => {
      const target = openSides.find(item => item.id === sideId);
      if (!target) return;
      if (target.prompting || (target.subagent_summary?.live ?? 0) > 0)
        setCloseConfirmSideId(sideId);
      else archiveSideImmediate(sideId);
    },
    [archiveSideImmediate, openSides]
  );

  const reopenClosedSide = useCallback(
    (sideId: string) => {
      const target = closedSides.find(item => item.id === sideId);
      if (!target) return;
      const reopened: SideChatV2Item = {
        ...target,
        archived_at: null,
        state: "active",
        badge: "done",
      };
      setClosedSides(prev => prev.filter(item => item.id !== sideId));
      setOpenSides(prev => [reopened, ...prev]);
      setSeenRevisions(prev => ({ ...prev, [reopened.id]: reopened.last_reply_revision }));
      setSelection({ kind: "side", id: reopened.id });
      setClosedPopoverOpen(false);
    },
    [closedSides]
  );

  const requestDeleteSide = useCallback((sideId: string) => {
    setDeleteConflict(null);
    setDeleteDialogSideId(sideId);
  }, []);

  const confirmDeleteSide = useCallback(
    (sideId: string) => {
      setDeleteConflict(null);
      const remaining = openSides.filter(item => item.id !== sideId);
      setOpenSides(remaining);
      setClosedSides(prev => prev.filter(item => item.id !== sideId));
      setDeleteDialogSideId(null);
      advanceAfterRemoval(sideId, remaining);
      toast("Side chat permanently deleted");
    },
    [advanceAfterRemoval, openSides]
  );

  const simulateNotSideConflict = useCallback(() => {
    setDeleteDialogSideId(null);
    setDeleteConflict(null);
    toast.error("This side chat was already promoted or is not a side chat.");
  }, []);

  const promoteSide = useCallback(
    (sideId: string) => {
      const target = openSides.find(item => item.id === sideId);
      if (!target) return;
      const remaining = openSides.filter(item => item.id !== sideId);
      setOpenSides(remaining);
      advanceAfterRemoval(sideId, remaining);
      setPromotedBanner({ title: target.name });
      toast("Promoted to session", {
        description: target.name,
        action: {
          label: "Open session",
          onClick: () => toast(`Opening top-level session "${target.name}"`),
        },
      });
    },
    [advanceAfterRemoval, openSides]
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
        setSideDraftText(prev => ({ ...prev, [sideId]: "" }));
        setAgentSwitchTarget(prev => ({ ...prev, [sideId]: null }));
        setAgentSwitchRefusal(prev => ({ ...prev, [sideId]: null }));
        return;
      }

      if (side.prompting) {
        setOpenSides(prev =>
          prev.map(item =>
            item.id === sideId
              ? {
                  ...item,
                  queued_prompts: [...item.queued_prompts, { id: `q-${Date.now()}`, text }],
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
      setSideDraftText(prev => ({ ...prev, [sideId]: "" }));
      setSideDraftAttachments(prev => ({ ...prev, [sideId]: [] }));
    },
    [agentSwitchTarget, openSides, sideDraftAttachments, sideDraftText]
  );

  const updateSideRuntime = useCallback(
    (sideId: string, next: RuntimeSelectorValue, speed?: RuntimeSpeed) => {
      setOpenSides(prev =>
        prev.map(item =>
          item.id === sideId ? { ...item, runtime: next, speed: speed ?? item.speed } : item
        )
      );
    },
    []
  );

  const bridges = useSideChatBridges({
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
  });

  return {
    panelOpen,
    setPanelOpen,
    openSides,
    closedSides,
    draftTabs,
    selection,
    seenRevisions,
    sideDraftText,
    setSideDraftText,
    sideDraftAttachments,
    setSideDraftAttachments,
    agentSwitchTarget,
    setAgentSwitchTarget,
    agentSwitchRefusal,
    setAgentSwitchRefusal,
    renamingSideId,
    setRenamingSideId,
    deleteDialogSideId,
    setDeleteDialogSideId,
    deleteConflict,
    setDeleteConflict,
    closeConfirmSideId,
    setCloseConfirmSideId,
    closedPopoverOpen,
    setClosedPopoverOpen,
    moreActionsOpen,
    setMoreActionsOpen,
    mcpPopoverOpen,
    setMcpPopoverOpen,
    subagentDrillIn,
    setSubagentDrillIn,
    promotedBanner,
    setPromotedBanner,
    mainStatusKind,
    mainReadOnly,
    mainComposerDraft,
    setMainComposerDraft,
    mainComposerAttachments,
    setMainComposerAttachments,
    mainComposerRef,
    selectSide,
    selectDraft,
    openNewDraft,
    discardDraft,
    updateDraft,
    submitDraft,
    renameSide,
    stopSide,
    requestCloseSide,
    archiveSideImmediate,
    reopenClosedSide,
    requestDeleteSide,
    confirmDeleteSide,
    simulateNotSideConflict,
    promoteSide,
    sendActiveSideMessage,
    updateSideRuntime,
    ...bridges,
  };
}

export type SideChatWorkspace = ReturnType<typeof useSideChatWorkspace>;
