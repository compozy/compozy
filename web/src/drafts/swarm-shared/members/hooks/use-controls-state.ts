/**
 * Interactive state controller for `swarm-06-controls`:
 * pause/resume toggle, stop/finish confirmation flows, limits form with range
 * validation, earlier read-only swarm switcher, and Overview attention state.
 */
import { useState } from "react";

import { toast } from "@compozy/ui";

import type { HeaderMemberBucket } from "../../fixtures/selectors";
import { SWARM_NOW_ISO } from "../../fixtures/time";
import { useAttentionQueue } from "../../hooks/use-attention-queue";
import type { EarlierSwarmRef, SwarmSnapshot } from "../../model";
import { buildEarlierSwarmSnapshot } from "../controls-presets";

export type ControlsDialogKind = "stop" | "finish" | "limits" | null;

export interface LimitsFormDraft {
  liveMembers: number | null;
  spendTokens: number | null;
  helpersEnabled: boolean;
}

export interface LimitsFormErrors {
  liveMembers?: string;
  spendTokens?: string;
}

export interface UseControlsStateOptions {
  swarm: SwarmSnapshot;
  initialDialog?: ControlsDialogKind;
  initialLimitsDraft?: LimitsFormDraft;
  initialLimitsErrors?: LimitsFormErrors;
  initialEarlierSwarm?: EarlierSwarmRef | null;
}

const MIN_LIVE_MEMBERS = 1;
const MAX_LIVE_MEMBERS = 32;
const MAX_SPEND_TOKENS = 50_000_000;

export function validateLimitsDraft(
  draft: LimitsFormDraft,
  currentLiveCount: number
): LimitsFormErrors {
  const errors: LimitsFormErrors = {};
  if (
    draft.liveMembers === null ||
    !Number.isInteger(draft.liveMembers) ||
    draft.liveMembers < MIN_LIVE_MEMBERS ||
    draft.liveMembers > MAX_LIVE_MEMBERS
  ) {
    errors.liveMembers = `Enter a whole number between ${MIN_LIVE_MEMBERS} and ${MAX_LIVE_MEMBERS} members. Currently ${currentLiveCount} live.`;
  }
  if (draft.spendTokens !== null) {
    if (!Number.isFinite(draft.spendTokens) || draft.spendTokens <= 0) {
      errors.spendTokens =
        "Spend limit must be a positive number of tokens, or leave empty for no limit.";
    } else if (draft.spendTokens > MAX_SPEND_TOKENS) {
      errors.spendTokens = "Spend limit cannot exceed 50,000,000 tokens.";
    }
  }
  return errors;
}

export function useControlsState({
  swarm: initialSwarm,
  initialDialog = null,
  initialLimitsDraft,
  initialLimitsErrors = {},
  initialEarlierSwarm = null,
}: UseControlsStateOptions) {
  const [swarm, setSwarm] = useState<SwarmSnapshot>(initialSwarm);
  const [earlierView, setEarlierView] = useState<SwarmSnapshot | null>(() =>
    initialEarlierSwarm ? buildEarlierSwarmSnapshot(initialEarlierSwarm) : null
  );
  const [panelOpen, setPanelOpen] = useState(true);
  const [selectedBucket, setSelectedBucket] = useState<HeaderMemberBucket | null>(null);
  const [highlightedAttentionId, setHighlightedAttentionId] = useState<string | null>(null);
  const [dialog, setDialog] = useState<ControlsDialogKind>(initialDialog);
  const [limitsDraft, setLimitsDraft] = useState<LimitsFormDraft>(
    () =>
      initialLimitsDraft ?? {
        liveMembers: initialSwarm.limits.liveMembers,
        spendTokens: initialSwarm.limits.spendTokens,
        helpersEnabled: initialSwarm.limits.helpersEnabled,
      }
  );
  const [limitsErrors, setLimitsErrors] = useState<LimitsFormErrors>(initialLimitsErrors);

  const queue = useAttentionQueue(swarm.attention, false);
  const activeSwarm: SwarmSnapshot = earlierView ?? { ...swarm, attention: queue.items };
  const isReadOnlyEarlier = earlierView !== null;

  const liveMemberCount = swarm.members.filter(member => !member.retired).length;

  const togglePause = () => {
    if (isReadOnlyEarlier || swarm.state === "finished") return;
    setSwarm(prev => {
      const nextPaused = prev.state !== "paused";
      toast.message(nextPaused ? "Swarm paused." : "Swarm resumed.");
      if (nextPaused) {
        return {
          ...prev,
          state: "paused",
          pauseCause: "operator",
          lead: { ...prev.lead, state: "standing_by" },
          members: prev.members.map(member =>
            member.state === "working" ? { ...member, state: "standing_by" } : member
          ),
          assignments: prev.assignments.map(asgn =>
            asgn.state === "open" ? { ...asgn, state: "waiting" } : asgn
          ),
        };
      }
      return {
        ...prev,
        state: "open",
        pauseCause: undefined,
        lead: initialSwarm.lead,
        members: initialSwarm.members,
        assignments: initialSwarm.assignments,
      };
    });
  };

  const openLimits = () => {
    setLimitsDraft({
      liveMembers: swarm.limits.liveMembers,
      spendTokens: swarm.limits.spendTokens,
      helpersEnabled: swarm.limits.helpersEnabled,
    });
    setLimitsErrors({});
    setDialog("limits");
  };

  const updateLimitsDraft = (patch: Partial<LimitsFormDraft>) => {
    setLimitsDraft(prev => ({ ...prev, ...patch }));
    setLimitsErrors(prev => ({
      liveMembers: "liveMembers" in patch ? undefined : prev.liveMembers,
      spendTokens: "spendTokens" in patch ? undefined : prev.spendTokens,
    }));
  };

  const submitLimits = () => {
    const errors = validateLimitsDraft(limitsDraft, liveMemberCount);
    if (errors.liveMembers || errors.spendTokens) {
      setLimitsErrors(errors);
      return;
    }
    const nextSpend = limitsDraft.spendTokens;
    const hitLimitNow = nextSpend !== null && swarm.usage.totalTokens >= nextSpend;
    setSwarm(prev => ({
      ...prev,
      limits: {
        liveMembers: limitsDraft.liveMembers ?? prev.limits.liveMembers,
        spendTokens: nextSpend,
        helpersEnabled: limitsDraft.helpersEnabled,
      },
      state: hitLimitNow && prev.state === "open" ? "paused" : prev.state,
      pauseCause: hitLimitNow && prev.state === "open" ? "limit_reached" : prev.pauseCause,
    }));
    setDialog(null);
    toast.message(
      hitLimitNow
        ? "Limits saved. Spend limit reached, so the swarm paused."
        : "Swarm limits updated."
    );
  };

  const confirmStopSwarm = () => {
    setSwarm(prev => ({
      ...prev,
      state: "paused",
      pauseCause: "operator",
      lead: { ...prev.lead, state: "standing_by" },
      members: prev.members.map(member =>
        member.state === "working" ? { ...member, state: "standing_by" } : member
      ),
      assignments: prev.assignments.map(asgn =>
        asgn.state === "open" ? { ...asgn, state: "waiting" } : asgn
      ),
    }));
    setDialog(null);
    toast.message("Every member stopped. The swarm is paused.");
  };

  const confirmFinishSwarm = () => {
    setSwarm(prev => ({
      ...prev,
      state: "finished",
      finishedAt: SWARM_NOW_ISO,
      finalSummary:
        "Finished by you. Every live member was retired; messages and captures stay readable.",
      lead: { ...prev.lead, state: "standing_by", statusLine: "Swarm finished" },
      members: prev.members.map(member =>
        member.retired
          ? member
          : {
              ...member,
              state: "retired",
              retired: true,
              retiredAt: SWARM_NOW_ISO,
              retiredReason: "Swarm finished",
              statusLine: "Retired when swarm finished",
            }
      ),
      attention: [],
    }));
    setDialog(null);
    toast.message("Swarm finished. Every member was retired.");
  };

  const selectEarlierSwarm = (earlier: EarlierSwarmRef) => {
    setEarlierView(buildEarlierSwarmSnapshot(earlier));
    setSelectedBucket(null);
    toast.message(`Viewing read-only swarm: ${earlier.title}`);
  };

  return {
    activeSwarm,
    isReadOnlyEarlier,
    liveMemberCount,
    queue,
    panelOpen,
    setPanelOpen,
    selectedBucket,
    setSelectedBucket,
    highlightedAttentionId,
    setHighlightedAttentionId,
    dialog,
    setDialog,
    openLimits,
    limitsDraft,
    limitsErrors,
    updateLimitsDraft,
    submitLimits,
    togglePause,
    confirmStopSwarm,
    confirmFinishSwarm,
    selectEarlierSwarm,
    returnToCurrentSwarm: () => setEarlierView(null),
  };
}
