import { useState } from "react";

import {
  Disclosure,
  Empty,
  FindingsPanel,
  HelpTip,
  MonoId,
  StageTrack,
  StateGlyph,
  type FindingRecord,
  type FindingsActor,
  type StageTrackLoop,
  type StageTrackStage,
} from "@compozy/ui";
import { ShieldCheck } from "@compozy/ui/icons";

import { AgentAvatar } from "../always-on-agents-shared/agent-avatar";
import { isoAgo } from "../spec-cycle-shared/fixtures/time";
import type { SpecCycleSnapshot } from "../spec-cycle-shared/model";
import { SpecFilesDialog } from "../spec-cycle-shared/spec-files-dialog";
import { SpecCyclePanel } from "../spec-cycle-shared/spec-panel";
import { PinnedRelative } from "../spec-cycle-shared/spec-time";
import { SpecWindow } from "../spec-cycle-shared/spec-window";

export interface ReviewPreset {
  snapshot: SpecCycleSnapshot;
  loopStages: readonly StageTrackStage[];
  loopArcs: readonly StageTrackLoop[];
  actors: readonly Omit<FindingsActor, "avatar">[];
  findings: readonly FindingRecord[];
  defaultLoopSelected?: string | null;
  defaultActorId?: string | null;
  defaultExpandedId?: string | null;
  defaultAgreedOnly?: boolean;
  notStarted?: boolean;
}

const ROUND_ORDINAL: Record<number, string> = {
  1: "first",
  2: "second",
  3: "third",
  4: "fourth",
};

const COUNT_WORDS: Record<number, string> = {
  1: "One",
  2: "Two",
  3: "Three",
  4: "Four",
  5: "Five",
};

function reviewStorySentence(preset: ReviewPreset, findings: readonly FindingRecord[]): string {
  if (preset.notStarted) {
    return "Review starts automatically once all parts have landed. Two independent reviewers will check the combined work.";
  }
  const openMustFix = findings.filter(
    f => f.severity === "blocker" && f.disposition === "open"
  ).length;
  if (openMustFix === 0) {
    return "Both reviewers finished checking the combined work and every issue is verified. Ready to ship.";
  }
  if (preset.defaultAgreedOnly) {
    return "Both reviewers flagged the same expired download issue independently. A repair is underway.";
  }
  if (preset.defaultLoopSelected) {
    return "The round-1 fix landed and returned for a second pass. Two remaining must-fix issues are being repaired.";
  }
  const round = preset.snapshot.delivery.reviewRound || 2;
  const roundLabel = ROUND_ORDINAL[round] ? `${ROUND_ORDINAL[round]} round` : `round ${round}`;
  const countWord = COUNT_WORDS[openMustFix] ?? String(openMustFix);
  const issueWord = openMustFix === 1 ? "issue" : "issues";
  return `Two reviewers are checking the combined work (${roundLabel}). ${countWord} must-fix ${issueWord} are being repaired before shipping.`;
}

function ReviewRepairStatusCard({ openMustFix }: { openMustFix: number }) {
  if (openMustFix === 0) return null;

  return (
    <section aria-label="Fix in progress" className="flex flex-col gap-3">
      <div className="flex items-center gap-1">
        <h3 className="m-0 text-meta font-medium text-muted-foreground">Handled by conductor</h3>
        <HelpTip label="About automatic review fixes">
          The conductor sends must-fix review findings back to the owning part and asks reviewers to
          re-verify once the fix lands.
        </HelpTip>
      </div>

      <div
        className="flex flex-col gap-2 rounded-lg border border-line bg-canvas-soft p-4"
        data-slot="review-repair-status"
      >
        <div className="flex items-center gap-2 text-xs text-muted-foreground">
          <StateGlyph aria-hidden="true" size="sm" state="running" />
          <span className="font-medium text-muted-foreground">Review fix</span>
          <PinnedRelative className="ml-auto shrink-0 text-xs text-subtle" iso={isoAgo(5)} />
        </div>
        <h4 className="m-0 text-item-title leading-snug font-medium text-fg-strong">
          Expired download handling in Download endpoints
        </h4>
        <p className="m-0 text-small-body leading-relaxed text-muted-foreground">
          The conductor sent both findings to Download endpoints and will re-run review once the
          repair lands.
        </p>
      </div>
    </section>
  );
}

/**
 * Review tab (`spec-cycle-05-review`): read-only plain-language story sentence, Review-Fix-Verify
 * loop (`StageTrack`), autonomous conductor repair status when blockers exist, AffectUI consensus
 * & findings feed (`FindingsPanel`), and collapsed `Technical details`.
 */
export function ReviewScreen({ preset }: { preset: ReviewPreset }) {
  const [panelOpen, setPanelOpen] = useState(true);
  const [filesOpen, setFilesOpen] = useState(false);

  const actorsWithAvatars: FindingsActor[] = preset.actors.map(actor => ({
    ...actor,
    avatar: (
      <AgentAvatar
        appearance={{ avatar: "generated", seed: actor.id }}
        label={actor.name}
        quietIdle
        size={22}
        still
      />
    ),
  }));

  const openMustFix = preset.findings.filter(
    f => f.severity === "blocker" && f.disposition === "open"
  ).length;

  return (
    <SpecWindow
      onPanelOpenChange={setPanelOpen}
      overlay={
        <SpecFilesDialog
          files={preset.snapshot.files}
          onOpenChange={setFilesOpen}
          open={filesOpen}
          slug={preset.snapshot.slug}
          title={preset.snapshot.title}
        />
      }
      panel={
        <SpecCyclePanel
          activeTab="review"
          onClose={() => setPanelOpen(false)}
          onOpenFiles={() => setFilesOpen(true)}
          snapshot={preset.snapshot}
        >
          <div
            className="@container/spec-review flex flex-col gap-7 px-4 py-5 @min-[26rem]/spec-review:px-6"
            data-testid="spec-review-body"
          >
            <p className="m-0 text-body leading-relaxed text-fg" data-testid="spec-review-story">
              {reviewStorySentence(preset, preset.findings)}
            </p>

            {preset.notStarted ? (
              <Empty
                description="Reviewers start automatically once every part has landed onto the shared branch."
                icon={ShieldCheck}
                size="compact"
                title="Review has not started"
              />
            ) : (
              <>
                <StageTrack
                  ariaLabel="Review cycle"
                  defaultSelectedLoopId={preset.defaultLoopSelected}
                  headerAccessory={
                    <HelpTip label="About the review cycle">
                      Two independent reviewers check the combined changes, the conductor sends
                      issues back for fixes, and reviewers verify every fix before shipping.
                    </HelpTip>
                  }
                  loops={preset.loopArcs}
                  stages={preset.loopStages}
                  title="Review cycle"
                />

                <ReviewRepairStatusCard openMustFix={openMustFix} />

                <FindingsPanel
                  actors={actorsWithAvatars}
                  defaultActorId={preset.defaultActorId}
                  defaultAgreedOnly={preset.defaultAgreedOnly}
                  defaultExpandedId={preset.defaultExpandedId}
                  findings={preset.findings}
                  headerAccessory={
                    <HelpTip label="About reviewer findings and agreement">
                      Click a reviewer to filter their notes. When both reviewers flag the same spot
                      independently, it is marked as Both agree.
                    </HelpTip>
                  }
                  title="Reviewers & findings"
                />

                <Disclosure
                  label={
                    <span className="flex min-w-0 flex-1 items-center justify-between gap-3">
                      <span className="text-small-body font-medium text-fg-2">
                        Technical details
                      </span>
                      <span className="truncate text-xs font-normal text-subtle tabular-nums">
                        {preset.actors.length} reviewers · round{" "}
                        {preset.snapshot.delivery.reviewRound || 1}
                      </span>
                    </span>
                  }
                  size="md"
                  variant="framed"
                >
                  <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-5 gap-y-2 p-4 text-meta">
                    {preset.actors.map(actor => (
                      <div className="contents" key={actor.id}>
                        <dt className="text-subtle">{actor.name}</dt>
                        <dd className="m-0 text-fg">{actor.role ?? "Reviewer"}</dd>
                      </div>
                    ))}
                    {preset.snapshot.integrationHead ? (
                      <>
                        <dt className="text-subtle">Reviewed commit</dt>
                        <dd className="m-0 text-fg">
                          <MonoId value={preset.snapshot.integrationHead} />
                        </dd>
                      </>
                    ) : null}
                  </dl>
                </Disclosure>
              </>
            )}
          </div>
        </SpecCyclePanel>
      }
      panelOpen={panelOpen}
      snapshot={preset.snapshot}
    />
  );
}
