import {
  Button,
  Disclosure,
  Dock,
  HelpTip,
  MonoId,
  StateGlyph,
  cn,
  toast,
  type CheckTrackItem,
} from "@compozy/ui";
import { ArrowUpRight, Check, MessageSquare } from "@compozy/ui/icons";

import type { QaJourneyEntry, ReviewBotEntry } from "../spec-cycle-shared/fixtures/delivery";
import { PinnedRelative } from "../spec-cycle-shared/spec-time";

export function FailedCheckCard({
  item,
  repairPart,
  repairSince,
}: {
  item: CheckTrackItem;
  repairPart?: string;
  repairSince?: string;
}) {
  const partName = repairPart ?? "the owning part";
  return (
    <section aria-label="Fix in progress" className="flex flex-col gap-3">
      <div className="flex items-center gap-1">
        <h3 className="m-0 text-meta font-medium text-muted-foreground">Handled by conductor</h3>
        <HelpTip label="About automatic check fixes">
          When an automated check fails, the conductor sends it back to the owning part for repair
          and re-runs checks once the fix lands.
        </HelpTip>
      </div>

      <div
        className="flex flex-col gap-3 rounded-lg border border-line bg-canvas-soft p-4"
        data-slot="delivery-failed-check"
      >
        <div className="flex flex-col gap-1.5">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <StateGlyph aria-hidden="true" size="sm" state="failed" still />
            <span className="font-medium text-muted-foreground">Automated check</span>
            {repairSince ? (
              <PinnedRelative className="ml-auto shrink-0 text-xs text-subtle" iso={repairSince} />
            ) : null}
          </div>
          <h4 className="m-0 text-item-title leading-snug font-medium text-fg-strong">
            Type check failed in {partName}
          </h4>
        </div>

        {item.detail ? (
          <p className="m-0 text-small-body leading-relaxed text-muted-foreground">{item.detail}</p>
        ) : null}

        <div className="flex items-center gap-2 text-xs text-fg-2">
          <StateGlyph aria-hidden="true" size="sm" state="running" />
          <span>Builder repairing {partName} · checks re-run once it lands</span>
        </div>

        {item.excerpt ? (
          <Disclosure label="Technical details" size="sm" variant="inline">
            <div className="flex flex-col gap-2">
              <div className="flex items-center gap-2 text-xs text-subtle">
                <span>Check</span>
                <MonoId className="text-fg" value={item.id} />
              </div>
              <pre className="m-0 overflow-x-auto rounded-md border border-line bg-canvas px-3 py-2 font-mono text-xs leading-relaxed whitespace-pre-wrap text-fg">
                {item.excerpt}
              </pre>
            </div>
          </Disclosure>
        ) : null}
      </div>
    </section>
  );
}

export function MergeReadyCard({
  prNumber,
  noForgeNote,
  since,
}: {
  prNumber?: number;
  noForgeNote?: string;
  since?: string;
}) {
  return (
    <section aria-label="Needs your input" className="flex flex-col gap-3">
      <div className="flex items-center gap-1">
        <h3 className="m-0 text-meta font-medium text-muted-foreground">Needs your input</h3>
        <HelpTip label="About merge authorization">
          The conductor never merges on its own. Review the verified branch or pull request and
          merge when you are ready.
        </HelpTip>
      </div>

      <Dock className="gap-3.5 p-4" data-slot="delivery-merge-ready">
        <div className="flex flex-col gap-1.5">
          <div className="flex items-center gap-2 text-xs text-muted-foreground">
            <StateGlyph aria-hidden="true" size="sm" state="attention" still />
            <span className="font-medium text-muted-foreground">Merge authorization</span>
            {since ? (
              <PinnedRelative className="ml-auto shrink-0 text-xs text-subtle" iso={since} />
            ) : null}
          </div>
          <h4 className="m-0 text-item-title leading-snug font-medium text-fg-strong">
            {prNumber
              ? `Pull request #${prNumber} is ready for you to merge`
              : "Local branch is ready for you to merge"}
          </h4>
        </div>

        <Dock.Body className="text-small-body leading-relaxed text-muted-foreground">
          {noForgeNote
            ? "No remote Git repository is configured here. Merge the branch locally when ready, or ask for changes in the chat."
            : "The conductor never merges on its own. Review the pull request and merge when ready, or ask for changes in the chat."}
        </Dock.Body>

        <div className="flex flex-wrap items-center justify-between gap-2.5 pt-0.5">
          <p className="m-0 inline-flex items-center gap-1.5 text-meta font-medium text-fg-2">
            <MessageSquare aria-hidden="true" className="size-3.5 shrink-0 text-subtle" />
            <span>Reply in the chat to continue.</span>
          </p>
          {prNumber ? (
            <Button
              onClick={() => toast.message(`Opened pull request #${prNumber}.`)}
              size="sm"
              type="button"
              variant="secondary"
            >
              <span>Open pull request</span>
              <ArrowUpRight aria-hidden="true" className="size-3.5" />
            </Button>
          ) : null}
        </div>
      </Dock>
    </section>
  );
}

export function QaJourneysSection({ journeys }: { journeys: readonly QaJourneyEntry[] }) {
  const passed = journeys.filter(j => j.status === "passed").length;
  return (
    <section aria-label="Product journeys" className="flex flex-col gap-3" data-slot="delivery-qa">
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          <h3 className="m-0 text-meta font-medium text-muted-foreground">Product journeys</h3>
          <HelpTip label="About product journeys">
            End-to-end checks that walk through real user flows to make sure the feature works
            before shipping.
          </HelpTip>
        </div>
        <span className="text-xs text-subtle tabular-nums">
          {passed} of {journeys.length} verified
        </span>
      </div>

      <div
        aria-label={`${passed} of ${journeys.length} product journeys verified`}
        className="flex items-center gap-1.5"
        data-slot="delivery-qa-track"
        role="img"
      >
        {journeys.map(journey => (
          <span
            className={cn(
              "h-2 flex-1 rounded-pill transition-colors duration-fast",
              journey.status === "passed"
                ? "bg-fg-2"
                : journey.status === "running"
                  ? "bg-viz-bar animate-pulse motion-reduce:animate-none"
                  : "border border-dashed border-line-strong bg-canvas"
            )}
            key={journey.id}
            title={`${journey.title} (${journey.status})`}
          />
        ))}
      </div>

      <ul className="m-0 flex list-none flex-col gap-2 p-0">
        {journeys.map(journey => (
          <li
            className="flex min-h-11 items-start gap-3 rounded-lg border border-line-soft bg-canvas px-3.5 py-2.5"
            key={journey.id}
          >
            <span className="mt-1 shrink-0">
              {journey.status === "passed" ? (
                <Check aria-hidden="true" className="size-3.5 text-fg-2" />
              ) : journey.status === "running" ? (
                <StateGlyph size="sm" state="running" />
              ) : (
                <span
                  aria-hidden="true"
                  className="mt-1 block size-1.5 rounded-pill bg-line-strong"
                />
              )}
            </span>
            <span className="flex min-w-0 flex-1 flex-col gap-0.5">
              <span className="text-small-body font-medium text-fg-strong">{journey.title}</span>
              <span className="text-xs leading-relaxed text-muted-foreground">{journey.note}</span>
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}

export function ReviewBotsSection({ bots }: { bots: readonly ReviewBotEntry[] }) {
  if (bots.length === 0) return null;
  const approved = bots.filter(bot => bot.status === "approved").length;
  return (
    <section
      aria-label="Automated reviews"
      className="flex flex-col gap-3"
      data-slot="delivery-bots"
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          <h3 className="m-0 text-meta font-medium text-muted-foreground">Automated reviews</h3>
          <HelpTip label="About automated reviews">
            Automated review tools that inspect the pull request and leave comments before merging.
          </HelpTip>
        </div>
        <span className="text-xs text-subtle tabular-nums">
          {approved} of {bots.length} approved
        </span>
      </div>

      <div
        aria-label={`${approved} of ${bots.length} automated reviews approved`}
        className="flex items-center gap-1.5"
        data-slot="delivery-bots-track"
        role="img"
      >
        {bots.map(bot => (
          <span
            className={cn(
              "h-2 flex-1 rounded-pill transition-colors duration-fast",
              bot.status === "approved"
                ? "bg-fg-2"
                : bot.status === "changes"
                  ? "bg-attn"
                  : "bg-viz-bar animate-pulse motion-reduce:animate-none"
            )}
            key={bot.id}
            title={`${bot.name} (${bot.status})`}
          />
        ))}
      </div>

      <ul className="m-0 flex list-none flex-col gap-2 p-0">
        {bots.map(bot => (
          <li
            className="flex min-h-11 items-center gap-3 rounded-lg border border-line-soft bg-canvas px-3.5 py-2.5 text-small-body"
            key={bot.id}
          >
            {bot.status === "approved" ? (
              <Check aria-hidden="true" className="size-3.5 shrink-0 text-fg-2" />
            ) : bot.status === "changes" ? (
              <StateGlyph size="sm" state="attention" still />
            ) : (
              <StateGlyph size="sm" state="running" />
            )}
            <span className="shrink-0 font-medium text-fg-strong">{bot.name}</span>
            <span className="min-w-0 flex-1 truncate text-xs text-muted-foreground">
              {bot.summary}
            </span>
          </li>
        ))}
      </ul>
    </section>
  );
}
