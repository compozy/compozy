import { useRef, useState } from "react";

import {
  createInitialClosedSides,
  createInitialOpenSides,
  createInitialSeenRevisions,
} from "../fixtures";
import type {
  SideChatStagedAttachment,
  SideChatV2Item,
  SideDraftTab,
  SideTabSelection,
} from "../types";
import { useSideChatBridges } from "./use-side-chat-bridges";
import { useSideChatDrafts } from "./use-side-chat-drafts";
import { useSideChatLifecycle } from "./use-side-chat-lifecycle";

/** The main session's activity in the prototype frame (the production chip was removed). */
type SideMainStatusKind = "working" | "needs-approval" | "finished";

export interface SideChatDeleteConflict {
  updatedSubagentCount: number;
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
  initialSwitcherOpen?: boolean;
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

function resolveDefaultSelection(
  init: SideChatWorkspaceInit,
  sides: readonly SideChatV2Item[],
  drafts: readonly SideDraftTab[]
): SideTabSelection | null {
  if (init.selection !== undefined) return init.selection;
  if (sides[0]) return { kind: "side", id: sides[0].id };
  if (drafts[0]) return { kind: "draft", draftId: drafts[0].id };
  return null;
}

export function useSideChatWorkspace(init: SideChatWorkspaceInit = {}) {
  const [openSides, setOpenSides] = useState<SideChatV2Item[]>(
    () => init.openSides ?? createInitialOpenSides()
  );
  const [closedSides, setClosedSides] = useState<SideChatV2Item[]>(
    () => init.closedSides ?? createInitialClosedSides()
  );
  const [draftTabs, setDraftTabs] = useState<SideDraftTab[]>(() => init.draftTabs ?? []);
  const [selection, setSelection] = useState<SideTabSelection | null>(() =>
    resolveDefaultSelection(init, openSides, draftTabs)
  );
  const [seenRevisions, setSeenRevisions] = useState<Record<string, number>>(() =>
    createInitialSeenRevisions(openSides)
  );
  const [panelOpen, setPanelOpen] = useState(() => init.panelOpen ?? true);
  const [sideDraftText, setSideDraftText] = useState<Record<string, string>>(
    () => init.initialSideDraftText ?? {}
  );
  const [sideDraftAttachments, setSideDraftAttachments] = useState<
    Record<string, SideChatStagedAttachment[]>
  >(() => init.initialSideDraftAttachments ?? {});
  const [agentSwitchTarget, setAgentSwitchTarget] = useState<Record<string, string | null>>(
    () => init.initialAgentSwitchTarget ?? {}
  );
  const [agentSwitchRefusal, setAgentSwitchRefusal] = useState<Record<string, string | null>>(
    () => init.initialAgentSwitchRefusal ?? {}
  );
  const [renamingSideId, setRenamingSideId] = useState<string | null>(
    () => init.initialRenameSideId ?? null
  );
  const [deleteDialogSideId, setDeleteDialogSideId] = useState<string | null>(
    () => init.initialDeleteSideId ?? null
  );
  const [deleteConflict, setDeleteConflict] = useState<SideChatDeleteConflict | null>(
    () => init.initialDeleteConflict ?? null
  );
  const [closeConfirmSideId, setCloseConfirmSideId] = useState<string | null>(
    () => init.initialCloseConfirmSideId ?? null
  );
  const [switcherOpen, setSwitcherOpen] = useState(() => init.initialSwitcherOpen ?? false);
  const [closedPopoverOpen, setClosedPopoverOpen] = useState(
    () => init.initialClosedPopoverOpen ?? false
  );
  const [moreActionsOpen, setMoreActionsOpen] = useState(
    () => init.initialMoreActionsOpen ?? false
  );
  const [mcpPopoverOpen, setMcpPopoverOpen] = useState(() => init.initialMcpPopoverOpen ?? false);
  const [subagentDrillIn, setSubagentDrillIn] = useState<{
    sideId: string;
    subagentId: string;
  } | null>(() => init.initialSubagentDrillIn ?? null);
  const [promotedBanner, setPromotedBanner] = useState<{ title: string } | null>(
    () => init.initialPromotedBanner ?? null
  );
  const [mainStatusKind] = useState<SideMainStatusKind>(() => init.mainStatusKind ?? "working");
  const [mainReadOnly] = useState(() => init.mainReadOnly ?? false);
  const [mainComposerDraft, setMainComposerDraft] = useState(() => init.mainComposerDraft ?? "");
  const [mainComposerAttachments, setMainComposerAttachments] = useState<
    SideChatStagedAttachment[]
  >(() => init.mainComposerAttachments ?? []);

  const draftCounterRef = useRef((init.draftTabs?.length ?? 0) + 1);
  const sideCounterRef = useRef(1);
  const mainComposerRef = useRef<HTMLTextAreaElement | null>(null);

  const drafts = useSideChatDrafts({
    openSides,
    draftTabs,
    selection,
    sideDraftText,
    sideDraftAttachments,
    agentSwitchTarget,
    simulateCreateFailureOnDraftId: init.simulateCreateFailureOnDraftId,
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
  });

  const lifecycle = useSideChatLifecycle({
    openSides,
    closedSides,
    draftTabs,
    selection,
    subagentDrillIn,
    draftCounterRef,
    setOpenSides,
    setClosedSides,
    setDraftTabs,
    setSelection,
    setSeenRevisions,
    setRenamingSideId,
    setCloseConfirmSideId,
    setDeleteDialogSideId,
    setDeleteConflict,
    setClosedPopoverOpen,
    setSubagentDrillIn,
    setPromotedBanner,
  });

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
    openNewDraft: drafts.openNewDraft,
    updateDraft: drafts.updateDraft,
  });

  const sideId = selection?.kind === "side" ? selection.id : null;
  const draftId = selection?.kind === "draft" ? selection.draftId : null;

  return {
    activeSide: openSides.find(side => side.id === sideId),
    activeDraft: draftTabs.find(draft => draft.id === draftId),
    switcherOpen,
    setSwitcherOpen,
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
    ...drafts,
    ...lifecycle,
    ...bridges,
  };
}

export type SideChatWorkspace = ReturnType<typeof useSideChatWorkspace>;
