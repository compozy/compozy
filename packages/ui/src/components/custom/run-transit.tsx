"use client";

import * as m from "@compozy/i18n/messages/ui_controls";
import { useLocale } from "@compozy/i18n/react";
import type { ReactNode } from "react";

import { ArrowRight, Check } from "../../icons";
import { cn } from "../../lib/utils";
import { buttonVariants } from "../button-variants";
import { StateGlyph } from "./state-glyph";

export type RunTransitStatus = "running" | "waiting" | "done" | "failed";

export interface RunTransitEnd {
  /** Primary readable label (for example `"Combined work"` or `"Pull request #418"`). */
  code: string;
  /** Optional quiet sub-label underneath. */
  label?: string;
}

/** Read-only navigation target shown on the header row (for example a pull request page). */
export interface RunTransitLink {
  label: string;
  href: string;
  /** Opens the target in a new tab with `rel="noreferrer"`. */
  external?: boolean;
}

/** What a host link slot receives to draw the header link with its own router. */
export interface RunTransitLinkSlotProps {
  link: RunTransitLink;
  className: string;
  children: ReactNode;
}

export interface RunTransitProps {
  /** Optional sentence-case heading above the bar. */
  title?: string;
  /** Optional accessory beside the title (for example a `HelpTip`). */
  headerAccessory?: ReactNode;
  from: RunTransitEnd;
  to: RunTransitEnd;
  /** Progress from 0 to 1. */
  progress: number;
  status: RunTransitStatus;
  /** Concise status pill between endpoints. Defaults to a plain word for `status`. */
  badge?: string;
  /** Optional quiet caption under the bar (for example `"Updated 2m ago"`). */
  meta?: string;
  /** Optional navigation link on the header row. The component renders no mutating actions. */
  link?: RunTransitLink;
  /**
   * Draws the header link. A host passes a router-aware link here. The default is a plain anchor
   * that opens an external target in a new tab.
   */
  renderLink?: (props: RunTransitLinkSlotProps) => ReactNode;
  className?: string;
}

/**
 * Origin-to-destination progress bar ported from AffectUI `run-transit-clean.tsx` and
 * `decision-pipeline-clean.tsx`. Flat calm card surface (`bg-canvas-soft`), generous padding,
 * and semantic status strictly in one small glyph. Read-only: `link` is the only control.
 */
const STATUS_WORD = {
  running: m.ui_controls_in_progress,
  waiting: m.ui_controls_waiting,
  done: m.ui_controls_done,
  failed: m.ui_controls_failed,
} satisfies Record<RunTransitStatus, () => string>;

function DefaultRunTransitLink({ link, className, children }: RunTransitLinkSlotProps) {
  return (
    <a
      className={className}
      data-slot="run-transit-link"
      href={link.href}
      rel={link.external ? "noreferrer" : undefined}
      target={link.external ? "_blank" : undefined}
    >
      {children}
    </a>
  );
}

function RunTransitStatusMark({ status }: { status: RunTransitStatus }) {
  if (status === "done") return <Check aria-hidden="true" className="size-3 text-fg-2" />;
  if (status === "failed") return <StateGlyph size="sm" state="failed" still />;
  if (status === "waiting") return <StateGlyph size="sm" state="attention" still />;
  return <StateGlyph size="sm" state="running" />;
}

export function RunTransit({
  title: providedTitle,
  headerAccessory,
  from,
  to,
  progress,
  status,
  badge,
  meta,
  link,
  renderLink = DefaultRunTransitLink,
  className,
}: RunTransitProps) {
  const locale = useLocale();
  const title =
    providedTitle === undefined ? m.ui_controls_merge_readiness({}, { locale }) : providedTitle;
  const badgeText = badge ?? STATUS_WORD[status]({}, { locale });
  const clamped =
    status === "done" ? 1 : Math.max(0, Math.min(1, Number.isFinite(progress) ? progress : 0));
  const pct = Math.round(clamped * 100);

  return (
    <section
      aria-label={title}
      className={cn("flex min-w-0 flex-col gap-3", className)}
      data-slot="run-transit"
      data-status={status}
    >
      <div className="flex items-center justify-between gap-2">
        <div className="flex items-center gap-1">
          {title ? (
            <h3 className="m-0 text-meta font-medium text-muted-foreground">{title}</h3>
          ) : null}
          {headerAccessory}
        </div>
        {link
          ? renderLink({
              link,
              className: buttonVariants({ size: "xs", variant: "quiet" }),
              children: (
                <>
                  <span>{link.label}</span>
                  <ArrowRight aria-hidden="true" className="size-3" />
                </>
              ),
            })
          : null}
      </div>

      <div className="flex flex-col gap-3.5 rounded-lg border border-line bg-canvas-soft p-4">
        <div className="grid grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)] items-center gap-2.5">
          <div className="flex min-w-0 flex-col gap-0.5">
            <span className="truncate text-small-body font-medium text-fg-strong">{from.code}</span>
            {from.label ? <span className="truncate text-xs text-subtle">{from.label}</span> : null}
          </div>

          <span className="inline-flex shrink-0 items-center gap-1.5 rounded-pill border border-line bg-canvas px-2.5 py-1 text-xs font-medium text-fg tabular-nums">
            <RunTransitStatusMark status={status} />
            <span>{badgeText}</span>
          </span>

          <div className="flex min-w-0 flex-col gap-0.5 text-right">
            <span className="truncate text-small-body font-medium text-fg-strong">{to.code}</span>
            {to.label ? <span className="truncate text-xs text-subtle">{to.label}</span> : null}
          </div>
        </div>

        <div
          aria-label={m.ui_controls_transit_progress(
            { code: from.code, code2: to.code, badgeText, pct },
            { locale }
          )}
          aria-valuemax={100}
          aria-valuemin={0}
          aria-valuenow={pct}
          className="relative h-2 w-full overflow-hidden rounded-pill bg-surface-2"
          role="progressbar"
        >
          <span
            className={cn(
              "block h-full origin-left rounded-pill bg-fg-2 transition-transform duration-base ease-out motion-reduce:transition-none",
              status === "running" && "animate-pulse motion-reduce:animate-none"
            )}
            style={{ transform: `scaleX(${Math.max(clamped, clamped > 0 ? 0.04 : 0)})` }}
          />
        </div>

        {meta ? <span className="text-xs text-subtle tabular-nums">{meta}</span> : null}
      </div>
    </section>
  );
}
