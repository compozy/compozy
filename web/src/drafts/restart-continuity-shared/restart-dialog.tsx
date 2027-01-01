/** What a restart does to the work that runs now, and the choice between waiting and going now. */
import { Info, RefreshCw, TriangleAlert } from "@compozy/ui/icons";
import { useState, type ReactNode } from "react";

import {
  Alert,
  AlertActions,
  AlertDescription,
  AlertTitle,
  Button,
  Dialog,
  DialogClose,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  HelpTip,
  Pill,
  Skeleton,
  SkeletonRegion,
} from "@compozy/ui";

import type { RestartEffect, RestartImpactItem } from "./model";
import { RestartItemIcon, RestartItemRow } from "./restart-item-parts";
import { itemPlace } from "./restart-text";

const GROUPS: readonly { effect: RestartEffect; title: string; help: string }[] = [
  {
    effect: "ends",
    title: "Ends",
    help: "CompozyOS keeps the output on screen. You can run the command again with one click.",
  },
  {
    effect: "continues",
    title: "Continues",
    help: "The restart cuts the turn. The agent picks it up again when CompozyOS is back.",
  },
  {
    effect: "comes_back",
    title: "Comes back",
    help: "The agent marked this command as safe to start again, so CompozyOS starts it.",
  },
  {
    effect: "reopens",
    title: "Waits as before",
    help: "Questions stay open for your answer, and monitors keep watching.",
  },
];

const VISIBLE_ROWS = 4;

export type RestartDialogList =
  | { status: "ready"; items: readonly RestartImpactItem[]; hidden?: number; changed?: boolean }
  | { status: "loading" }
  | { status: "failed" }
  /** A linked computer whose version cannot list its work. */
  | { status: "unsupported"; computer: string };

export interface RestartDialogProps {
  title: string;
  /** `Update` and `Restart` share the dialog. */
  verb: "Update" | "Restart";
  /** Agents that **When idle** waits for. */
  working: number;
  list: RestartDialogList;
  onWhenIdle: () => void;
  onNow: () => void;
  onCancel: () => void;
  onRetry?: () => void;
}

export function RestartDialog({
  title,
  verb,
  working,
  list,
  onWhenIdle,
  onNow,
  onCancel,
  onRetry,
}: RestartDialogProps) {
  const quiet = list.status === "ready" && list.items.length === 0;
  const canWait = !quiet && list.status !== "unsupported";
  return (
    <Dialog onOpenChange={open => (open ? undefined : onCancel())} open>
      <DialogContent
        className="flex max-h-[min(40rem,calc(100dvh-2rem))] flex-col sm:max-w-[34rem]"
        unframed
      >
        <DialogHeader className="pe-12" variant="ruled">
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{dialogSummary(list, verb, working)}</DialogDescription>
        </DialogHeader>
        {quiet ? null : (
          <div className="flex min-h-0 flex-1 flex-col gap-5 overflow-y-auto px-5 py-4">
            <RestartDialogBody list={list} onRetry={onRetry} verb={verb} />
          </div>
        )}
        <DialogFooter variant="ruled">
          <DialogClose className="sm:me-auto" render={<Button type="button" variant="ghost" />}>
            Cancel
          </DialogClose>
          <Button onClick={onNow} type="button" variant={canWait ? "neutral" : "primary"}>
            {verb} now
          </Button>
          {canWait ? (
            <Button autoFocus onClick={onWhenIdle} type="button" variant="primary">
              {verb} when idle
            </Button>
          ) : null}
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function dialogSummary(list: RestartDialogList, verb: "Update" | "Restart", working: number) {
  if (list.status === "unsupported") {
    return `Work that runs on ${list.computer} stops for a moment.`;
  }
  if (list.status === "ready" && list.items.length === 0) {
    return "Nothing runs now. CompozyOS comes back in a few seconds.";
  }
  if (list.status === "loading") return "CompozyOS checks what runs now.";
  if (list.status === "failed") return "CompozyOS comes back in a few seconds.";
  if (working === 0)
    return `No agent works now, so ${verb.toLowerCase()} when idle starts at once.`;
  const agents = working === 1 ? "1 agent works" : `${working} agents work`;
  return `${agents} now. When idle waits for ${working === 1 ? "it" : "them"} to finish first.`;
}

function RestartDialogBody({
  list,
  verb,
  onRetry,
}: {
  list: RestartDialogList;
  verb: "Update" | "Restart";
  onRetry?: () => void;
}) {
  switch (list.status) {
    case "loading":
      return <ImpactSkeleton />;
    case "failed":
      return (
        <Alert role="alert" variant="warning">
          <TriangleAlert aria-hidden="true" />
          <AlertTitle>Couldn’t check what runs now</AlertTitle>
          <AlertDescription>
            {verb} when idle still waits for the agents that work.
          </AlertDescription>
          <AlertActions>
            <Button onClick={onRetry} size="sm" type="button" variant="neutral">
              <RefreshCw aria-hidden="true" />
              Try again
            </Button>
          </AlertActions>
        </Alert>
      );
    case "unsupported":
      return (
        <Alert role="status" variant="info">
          <Info aria-hidden="true" />
          <AlertTitle>{list.computer} can’t show its work yet</AlertTitle>
          <AlertDescription>
            Its CompozyOS version is older than this one. After this update you can see the work
            here and update when idle.
          </AlertDescription>
        </Alert>
      );
    case "ready":
      return (
        <>
          {list.changed ? (
            <p className="flex items-center gap-2 text-small-body text-fg-2" role="status">
              <Info aria-hidden="true" className="size-3.5 shrink-0 text-info" />
              The list changed while this was open. Check what ends.
            </p>
          ) : null}
          {GROUPS.map(group => (
            <ImpactGroup
              help={group.help}
              items={list.items.filter(item => item.effect === group.effect)}
              key={group.effect}
              title={group.title}
            />
          ))}
          {list.hidden ? (
            <p className="text-meta text-muted-foreground">
              {list.hidden} more {list.hidden === 1 ? "item belongs" : "items belong"} to other
              profiles.
            </p>
          ) : null}
        </>
      );
  }
}

function ImpactGroup({
  title,
  help,
  items,
}: {
  title: string;
  help: ReactNode;
  items: readonly RestartImpactItem[];
}) {
  const [expanded, setExpanded] = useState(false);
  if (items.length === 0) return null;
  const rest = items.length - VISIBLE_ROWS;
  // One row behind a button costs the same height as the button.
  const folds = rest > 1;
  const shown = folds && !expanded ? items.slice(0, VISIBLE_ROWS) : items;
  return (
    <section className="flex flex-col gap-1">
      <div className="flex items-center gap-1.5">
        <h3 className="text-small-body font-medium text-fg-strong">{title}</h3>
        <span className="text-meta text-muted-foreground tabular-nums">{items.length}</span>
        <HelpTip label={`About ${title.toLowerCase()}`} side="top">
          {help}
        </HelpTip>
      </div>
      <ul className="flex flex-col divide-y divide-line-soft">
        {shown.map(item => (
          <RestartItemRow
            end={
              <>
                {item.added ? (
                  <Pill form="plain" size="sm" tone="info">
                    New
                  </Pill>
                ) : null}
                {item.fact}
              </>
            }
            icon={<RestartItemIcon kind={item.kind} />}
            key={item.id}
            label={item.label}
            mono={item.kind === "terminal"}
            place={itemPlace(item)}
          />
        ))}
      </ul>
      {folds ? (
        <Button
          aria-expanded={expanded}
          className="self-start"
          onClick={() => setExpanded(value => !value)}
          size="sm"
          type="button"
          variant="ghost"
        >
          {expanded ? "Show fewer" : `Show ${rest} more`}
        </Button>
      ) : null}
    </section>
  );
}

function ImpactSkeleton() {
  return (
    <SkeletonRegion className="flex flex-col gap-5" label="Checking what runs now">
      {[1, 2].map(group => (
        <div className="flex flex-col gap-2" key={group}>
          <Skeleton className="h-3.5 w-20" />
          {Array.from({ length: group }, (_, row) => (
            <div className="flex h-11 items-center gap-3" key={row}>
              <Skeleton className="size-4" />
              <div className="flex flex-1 flex-col gap-1.5">
                <Skeleton className="h-3 w-44" />
                <Skeleton className="h-2.5 w-28" />
              </div>
            </div>
          ))}
        </div>
      ))}
    </SkeletonRegion>
  );
}
