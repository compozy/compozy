/**
 * Interactive state controller for `swarm-08-members`:
 * view mode (list/grid), bucket filter, helper branch folds, previous-members fold,
 * member detail view, per-state actions, dialogs, and toast feedback.
 */
import { useEffect, useRef, useState } from "react";

import { toast } from "@compozy/ui";
import type { RuntimeSelectorValue } from "@/systems/runtime/components/runtime-selector/types";

import type { GridFilterBucket } from "../roster-model";
import { SWARM_NOW_ISO } from "../../fixtures/time";
import type { SwarmMember, SwarmSnapshot } from "../../model";
import { runtimeModelDisplayName } from "../member-presets";

export type MembersViewMode = "list" | "grid";

export type MemberDialogState =
  | { kind: "change-model"; memberName: string; initialSelection?: RuntimeSelectorValue }
  | { kind: "stop-turn"; memberName: string }
  | { kind: "retire"; memberName: string }
  | null;

export interface MembersFailureToast {
  memberName: string;
  cause: string;
}

export interface UseMembersStateOptions {
  swarm: SwarmSnapshot;
  initialViewMode?: MembersViewMode;
  initialBucketFilter?: GridFilterBucket | null;
  initialFoldedParents?: readonly string[];
  initialPreviousOpen?: boolean;
  scrollToPreviousOnMount?: boolean;
  initialDetailMemberName?: string | null;
  initialDialog?: MemberDialogState;
  initialRetireFailure?: MembersFailureToast | null;
}

const RETIRE_FAILED_TOAST_ID = "swarm-member-retire-failed";

function findMemberInSwarm(swarm: SwarmSnapshot, name: string | null): SwarmMember | null {
  if (!name) return null;
  if (swarm.lead.name === name) return swarm.lead;
  return swarm.members.find(member => member.name === name) ?? null;
}

export function useMembersState({
  swarm: initialSwarm,
  initialViewMode = "list",
  initialBucketFilter = null,
  initialFoldedParents = [],
  initialPreviousOpen = false,
  scrollToPreviousOnMount = false,
  initialDetailMemberName = null,
  initialDialog = null,
  initialRetireFailure = null,
}: UseMembersStateOptions) {
  const [swarm, setSwarm] = useState<SwarmSnapshot>(initialSwarm);
  const [panelOpen, setPanelOpen] = useState(true);
  const [viewMode, setViewModeState] = useState<MembersViewMode>(initialViewMode);
  const [bucketFilter, setBucketFilter] = useState<GridFilterBucket | null>(initialBucketFilter);

  const setViewMode = (next: MembersViewMode) => {
    setViewModeState(next);
    if (next === "list" && bucketFilter === "retired") {
      setBucketFilter(null);
    }
  };
  const [foldedParents, setFoldedParents] = useState<ReadonlySet<string>>(
    () => new Set(initialFoldedParents)
  );
  const [previousOpen, setPreviousOpen] = useState(initialPreviousOpen);
  const previousSectionRef = useRef<HTMLElement | null>(null);
  const [detailMemberName, setDetailMemberName] = useState<string | null>(initialDetailMemberName);
  const [dialog, setDialog] = useState<MemberDialogState>(initialDialog);

  useEffect(() => {
    if (!scrollToPreviousOnMount) return;
    const frame = requestAnimationFrame(() => {
      previousSectionRef.current?.scrollIntoView({ block: "start" });
    });
    return () => cancelAnimationFrame(frame);
  }, [scrollToPreviousOnMount]);

  useEffect(() => {
    if (!initialRetireFailure) return;
    const message = `Couldn't retire ${initialRetireFailure.memberName}: ${initialRetireFailure.cause}`;
    toast.error(message, { id: RETIRE_FAILED_TOAST_ID, duration: Number.POSITIVE_INFINITY });
    return () => {
      toast.dismiss(RETIRE_FAILED_TOAST_ID);
    };
  }, [initialRetireFailure]);

  const detailMember = findMemberInSwarm(swarm, detailMemberName);
  const dialogMember = dialog ? findMemberInSwarm(swarm, dialog.memberName) : null;

  const toggleParentFold = (parentName: string) => {
    setFoldedParents(prev => {
      const next = new Set(prev);
      if (next.has(parentName)) next.delete(parentName);
      else next.add(parentName);
      return next;
    });
  };

  const togglePause = () => {
    setSwarm(prev => {
      if (prev.state === "finished") return prev;
      const nextPaused = prev.state !== "paused";
      return {
        ...prev,
        state: nextPaused ? "paused" : "open",
        pauseCause: nextPaused ? "operator" : undefined,
      };
    });
  };

  const confirmStopTurn = (memberName: string) => {
    setSwarm(prev => ({
      ...prev,
      lead:
        prev.lead.name === memberName
          ? { ...prev.lead, state: "standing_by", statusLine: "Turn stopped by you" }
          : prev.lead,
      members: prev.members.map(member =>
        member.name === memberName
          ? { ...member, state: "standing_by", statusLine: "Turn stopped by you" }
          : member
      ),
    }));
    setDialog(null);
    toast.message(`Stopped ${memberName}'s turn.`);
  };

  const confirmChangeModel = (memberName: string, nextValue: RuntimeSelectorValue) => {
    const modelLabel = runtimeModelDisplayName(nextValue.model);
    const effort =
      nextValue.reasoning_effort === "low" ||
      nextValue.reasoning_effort === "medium" ||
      nextValue.reasoning_effort === "high"
        ? nextValue.reasoning_effort
        : "medium";
    setSwarm(prev => ({
      ...prev,
      lead:
        prev.lead.name === memberName
          ? { ...prev.lead, provider: nextValue.provider, model: modelLabel, effort }
          : prev.lead,
      members: prev.members.map(member =>
        member.name === memberName
          ? {
              ...member,
              provider: nextValue.provider,
              model: modelLabel,
              effort,
              rateLimited: false,
            }
          : member
      ),
    }));
    setDialog(null);
    toast.message(`Model for ${memberName} set to ${modelLabel} from its next turn.`);
  };

  const confirmRetire = (memberName: string) => {
    if (initialRetireFailure && initialRetireFailure.memberName === memberName) {
      setDialog(null);
      toast.error(`Couldn't retire ${memberName}: ${initialRetireFailure.cause}`, {
        id: RETIRE_FAILED_TOAST_ID,
      });
      return;
    }
    setSwarm(prev => ({
      ...prev,
      members: prev.members.map(member => {
        if (member.name === memberName || member.helperOf === memberName) {
          return {
            ...member,
            state: "retired",
            retired: true,
            retiredAt: SWARM_NOW_ISO,
            retiredReason: "Retired by you",
            statusLine: "Retired by you",
          };
        }
        return member;
      }),
    }));
    setDialog(null);
    toast.message(`Retired ${memberName}.`);
  };

  return {
    swarm,
    panelOpen,
    setPanelOpen,
    viewMode,
    setViewMode,
    bucketFilter,
    setBucketFilter,
    foldedParents,
    toggleParentFold,
    previousOpen,
    setPreviousOpen,
    previousSectionRef,
    detailMember,
    openDetail: (member: SwarmMember) => setDetailMemberName(member.name),
    closeDetail: () => setDetailMemberName(null),
    dialog,
    dialogMember,
    openDialog: (next: MemberDialogState) => setDialog(next),
    closeDialog: () => setDialog(null),
    togglePause,
    confirmStopTurn,
    confirmChangeModel,
    confirmRetire,
  };
}
