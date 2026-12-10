import { useState } from "react";

import { ChecksTrack, Disclosure, Empty, HelpTip, MonoId, RunTransit, toast } from "@compozy/ui";
import { GitPullRequest } from "@compozy/ui/icons";

import type { DeliveryDataset } from "../spec-cycle-shared/fixtures/delivery";
import type { SpecCycleSnapshot } from "../spec-cycle-shared/model";
import { SpecFilesDialog } from "../spec-cycle-shared/spec-files-dialog";
import { SpecCyclePanel } from "../spec-cycle-shared/spec-panel";
import { SpecWindow } from "../spec-cycle-shared/spec-window";
import {
  FailedCheckCard,
  MergeReadyCard,
  QaJourneysSection,
  ReviewBotsSection,
} from "./delivery-sections";

export interface DeliveryPreset {
  snapshot: SpecCycleSnapshot;
  delivery: DeliveryDataset | null;
  defaultExpandedCheckId?: string | null;
}

function deliveryStorySentence(delivery: DeliveryDataset | null): string {
  if (!delivery) {
    return "Shipping starts once review issues are resolved. Automated checks and key product journeys will run here.";
  }
  if (delivery.merged) {
    return "Everything is verified and merged into the main branch. No further action is needed.";
  }
  if (delivery.noForgeNote) {
    return "All local checks and key product journeys passed. Waiting for you to merge locally.";
  }
  const failed = delivery.checks.filter(c => c.status === "failed").length;
  if (failed > 0) {
    return `A check failed before shipping. The conductor sent it back to ${delivery.repairPart ?? "the owning part"} for a fix.`;
  }
  if (delivery.mergeReady) {
    return "Every automated check, review, and product journey passed. Waiting for you to merge.";
  }
  const activeQa = delivery.qaJourneys.some(j => j.status === "running");
  if (activeQa) {
    const doneQa = delivery.qaJourneys.filter(j => j.status === "passed").length;
    return `All automated checks passed. Key product journeys are being tested now (${doneQa} of ${delivery.qaJourneys.length} verified).`;
  }
  const pendingBots = delivery.bots.some(b => b.status !== "approved");
  if (pendingBots && delivery.checks.every(c => c.status === "passed")) {
    return "All automated checks passed. Automated pull request reviews are finishing their final pass.";
  }
  const passed = delivery.checks.filter(c => c.status === "passed").length;
  return `Automated checks are running now (${passed} of ${delivery.checks.length} passed). Nothing needs your input yet.`;
}

/**
 * Read-only Delivery tab (`spec-cycle-06-delivery`): story sentence, always-visible
 * `RunTransit`, read-only conductor repair card above `ChecksTrack` on failure, Case 3
 * "Needs your input" merge card when ready for operator merge, visual tracks for
 * `Product journeys` and `Automated reviews`, and collapsed `Technical details`.
 */
export function DeliveryScreen({ preset }: { preset: DeliveryPreset }) {
  const [panelOpen, setPanelOpen] = useState(true);
  const [filesOpen, setFilesOpen] = useState(false);

  const { delivery } = preset;
  const isMerged = Boolean(delivery?.merged);
  const passedChecks = delivery?.checks.filter(c => c.status === "passed").length ?? 0;
  const failedItem = delivery?.checks.find(c => c.status === "failed") ?? null;
  const runningChecks = delivery?.checks.filter(c => c.status === "running").length ?? 0;
  const qaActive = Boolean(delivery?.qaJourneys.some(j => j.status === "running"));
  const botsWaiting = Boolean(
    delivery &&
    !failedItem &&
    !qaActive &&
    delivery.checks.every(c => c.status === "passed") &&
    delivery.bots.some(b => b.status !== "approved")
  );
  const mergeWaitSince = preset.snapshot.attention.find(item => item.kind === "merge_ready")?.since;

  const checksSummary = failedItem
    ? `${passedChecks} of ${delivery?.checks.length ?? 0} passed · 1 failed`
    : runningChecks > 0
      ? `${passedChecks} of ${delivery?.checks.length ?? 0} passed · ${runningChecks} running`
      : `${passedChecks} of ${delivery?.checks.length ?? 0} passed`;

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
          activeTab="delivery"
          onClose={() => setPanelOpen(false)}
          onOpenFiles={() => setFilesOpen(true)}
          snapshot={preset.snapshot}
        >
          <div
            className="@container/spec-delivery flex flex-col gap-7 px-4 py-5 @min-[26rem]/spec-delivery:px-6"
            data-testid="spec-delivery-body"
          >
            <p className="m-0 text-body leading-relaxed text-fg" data-testid="spec-delivery-story">
              {deliveryStorySentence(delivery)}
            </p>

            {!delivery ? (
              <Empty
                description="Pull request, automated checks, and product journeys start once review finishes."
                icon={GitPullRequest}
                size="compact"
                title="Shipping has not started"
              />
            ) : (
              <>
                <RunTransit
                  actionLabel={delivery.prNumber ? `Open #${delivery.prNumber}` : undefined}
                  badge={isMerged ? "Merged" : delivery.transitBadge}
                  from={{ code: delivery.fromCode, label: delivery.fromLabel }}
                  headerAccessory={
                    <HelpTip label="About merge readiness">
                      Shows how close the combined changes are to merging into main once automated
                      checks, reviews, and product journeys pass.
                    </HelpTip>
                  }
                  onAction={
                    delivery.prNumber
                      ? () => toast(`Opened pull request #${delivery.prNumber}.`)
                      : undefined
                  }
                  progress={isMerged ? 1 : delivery.transitProgress}
                  status={isMerged ? "done" : delivery.transitStatus}
                  title="Merge readiness"
                  to={{
                    code: isMerged ? "Main branch" : delivery.toCode,
                    label:
                      isMerged && delivery.prNumber
                        ? `Merged via #${delivery.prNumber}`
                        : delivery.toLabel,
                  }}
                />

                {delivery.mergeReady && !isMerged ? (
                  <MergeReadyCard
                    noForgeNote={delivery.noForgeNote}
                    prNumber={delivery.prNumber}
                    since={mergeWaitSince}
                  />
                ) : null}

                {failedItem ? (
                  <FailedCheckCard
                    item={failedItem}
                    repairPart={delivery.repairPart}
                    repairSince={delivery.repairSince}
                  />
                ) : null}

                {qaActive ? <QaJourneysSection journeys={delivery.qaJourneys} /> : null}
                {botsWaiting ? <ReviewBotsSection bots={delivery.bots} /> : null}

                <ChecksTrack
                  defaultExpandedId={preset.defaultExpandedCheckId}
                  headerAccessory={
                    <HelpTip label="About automated checks">
                      Tests and build checks run automatically against the combined work. Bars show
                      timing on a shared clock; click any check with details to inspect it.
                    </HelpTip>
                  }
                  items={delivery.checks}
                  summary={checksSummary}
                  title="Automated checks"
                  totalDurationMs={delivery.totalDurationMs}
                />

                {!qaActive ? <QaJourneysSection journeys={delivery.qaJourneys} /> : null}
                {!botsWaiting ? <ReviewBotsSection bots={delivery.bots} /> : null}

                <Disclosure
                  label={
                    <span className="flex min-w-0 flex-1 items-center justify-between gap-3">
                      <span className="text-small-body font-medium text-fg-2">
                        Technical details
                      </span>
                      <span className="truncate text-xs font-normal text-subtle">
                        Branch & commit
                      </span>
                    </span>
                  }
                  size="md"
                  variant="framed"
                >
                  <dl className="m-0 grid grid-cols-[auto_1fr] gap-x-5 gap-y-2 p-4 text-meta">
                    <dt className="text-subtle">Branch</dt>
                    <dd className="m-0 min-w-0 truncate text-fg">
                      <MonoId value={preset.snapshot.integrationBranch} />
                    </dd>
                    {preset.snapshot.integrationHead ? (
                      <>
                        <dt className="text-subtle">Commit</dt>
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
