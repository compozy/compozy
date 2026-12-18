import { toast } from "@compozy/ui";
import { useCallback, type Dispatch, type RefObject, type SetStateAction } from "react";

import { createEmptyDraftTab } from "./fixtures";
import type { SideChatV2Item, SideDraftTab, SideTabSelection } from "./types";
import type { SideChatDeleteConflict } from "./use-side-chat-workspace";
import { buildStoppedSideItem } from "./workspace-helpers";

export interface UseSideChatLifecycleParams {
  openSides: readonly SideChatV2Item[];
  closedSides: readonly SideChatV2Item[];
  draftTabs: readonly SideDraftTab[];
  selection: SideTabSelection | null;
  subagentDrillIn: { sideId: string; subagentId: string } | null;
  draftCounterRef: RefObject<number>;
  setOpenSides: Dispatch<SetStateAction<SideChatV2Item[]>>;
  setClosedSides: Dispatch<SetStateAction<SideChatV2Item[]>>;
  setDraftTabs: Dispatch<SetStateAction<SideDraftTab[]>>;
  setSelection: Dispatch<SetStateAction<SideTabSelection | null>>;
  setSeenRevisions: Dispatch<SetStateAction<Record<string, number>>>;
  setRenamingSideId: Dispatch<SetStateAction<string | null>>;
  setCloseConfirmSideId: Dispatch<SetStateAction<string | null>>;
  setDeleteDialogSideId: Dispatch<SetStateAction<string | null>>;
  setDeleteConflict: Dispatch<SetStateAction<SideChatDeleteConflict | null>>;
  setClosedPopoverOpen: Dispatch<SetStateAction<boolean>>;
  setSubagentDrillIn: Dispatch<SetStateAction<{ sideId: string; subagentId: string } | null>>;
  setPromotedBanner: Dispatch<SetStateAction<{ title: string } | null>>;
}

export function useSideChatLifecycle({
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
}: UseSideChatLifecycleParams) {
  const advanceAfterRemoval = useCallback(
    (removedId: string, remaining: readonly SideChatV2Item[], ensureDraft = false) => {
      if (selection?.kind === "side" && selection.id === removedId) {
        if (remaining[0]) setSelection({ kind: "side", id: remaining[0].id });
        else if (draftTabs[0]) setSelection({ kind: "draft", draftId: draftTabs[0].id });
        else if (ensureDraft) {
          const nextDraft = createEmptyDraftTab(`draft-${draftCounterRef.current++}`);
          setDraftTabs([nextDraft]);
          setSelection({ kind: "draft", draftId: nextDraft.id });
        } else {
          setSelection(null);
        }
      }
      if (subagentDrillIn?.sideId === removedId) setSubagentDrillIn(null);
    },
    [
      draftCounterRef,
      draftTabs,
      selection,
      setDraftTabs,
      setSelection,
      setSubagentDrillIn,
      subagentDrillIn,
    ]
  );

  const renameSide = useCallback(
    (sideId: string, nextTitle: string): string | null => {
      const trimmed = nextTitle.trim();
      if (trimmed.length === 0) return "Name cannot be blank.";
      if (trimmed.length > 64) return "Name must be 64 characters or fewer.";
      setOpenSides(prev =>
        prev.map(item => (item.id === sideId ? { ...item, name: trimmed } : item))
      );
      setRenamingSideId(null);
      return null;
    },
    [setOpenSides, setRenamingSideId]
  );

  const stopSide = useCallback(
    (sideId: string) => {
      setOpenSides(prev =>
        prev.map(item => (item.id === sideId ? buildStoppedSideItem(item) : item))
      );
      toast.message("Side chat stopped");
    },
    [setOpenSides]
  );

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
    [advanceAfterRemoval, openSides, setCloseConfirmSideId, setClosedSides, setOpenSides]
  );

  const requestCloseSide = useCallback(
    (sideId: string) => {
      const target = openSides.find(item => item.id === sideId);
      if (!target) return;
      if (target.prompting || (target.subagent_summary?.live ?? 0) > 0) {
        setCloseConfirmSideId(sideId);
      } else {
        archiveSideImmediate(sideId);
      }
    },
    [archiveSideImmediate, openSides, setCloseConfirmSideId]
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
    [
      closedSides,
      setClosedPopoverOpen,
      setClosedSides,
      setOpenSides,
      setSeenRevisions,
      setSelection,
    ]
  );

  const requestDeleteSide = useCallback(
    (sideId: string) => {
      setDeleteConflict(null);
      setDeleteDialogSideId(sideId);
    },
    [setDeleteConflict, setDeleteDialogSideId]
  );

  const confirmDeleteSide = useCallback(
    (sideId: string) => {
      setDeleteConflict(null);
      const remaining = openSides.filter(item => item.id !== sideId);
      setOpenSides(remaining);
      setClosedSides(prev => prev.filter(item => item.id !== sideId));
      setDeleteDialogSideId(null);
      advanceAfterRemoval(sideId, remaining);
      toast.message("Side chat permanently deleted");
    },
    [
      advanceAfterRemoval,
      openSides,
      setClosedSides,
      setDeleteConflict,
      setDeleteDialogSideId,
      setOpenSides,
    ]
  );

  const simulateNotSideConflict = useCallback(() => {
    setDeleteDialogSideId(null);
    setDeleteConflict(null);
    toast.error("This side chat was already promoted or is not a side chat.");
  }, [setDeleteConflict, setDeleteDialogSideId]);

  const promoteSide = useCallback(
    (sideId: string) => {
      const target = openSides.find(item => item.id === sideId);
      if (!target) return;
      const remaining = openSides.filter(item => item.id !== sideId);
      setOpenSides(remaining);
      advanceAfterRemoval(sideId, remaining);
      setPromotedBanner({ title: target.name });
      toast.message("Promoted to session", {
        description: target.name,
        action: {
          label: "Open session",
          onClick: () => toast.message(`Opening top-level session "${target.name}"`),
        },
      });
    },
    [advanceAfterRemoval, openSides, setOpenSides, setPromotedBanner]
  );

  return {
    renameSide,
    stopSide,
    requestCloseSide,
    archiveSideImmediate,
    reopenClosedSide,
    requestDeleteSide,
    confirmDeleteSide,
    simulateNotSideConflict,
    promoteSide,
  };
}
