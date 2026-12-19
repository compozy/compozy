import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  cn,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Eyebrow,
  Time,
} from "@compozy/ui";
import { ArrowLeft, ChevronDown, ChevronRight, Repeat2, Route } from "@compozy/ui/icons";
import { useRef, useState, type KeyboardEvent, type ReactNode } from "react";

// The session barrel imports this panel host.
import { useSessionDetails } from "@/systems/session/hooks/use-sessions";

import { usePanelBlockHost } from "../../hooks/use-panel-block-host";
import { uniqueSessionIds } from "../../lib/panel-attention";
import { panelBoundSession } from "../../lib/panel-bound-session";
import { indirectWaiters, waitMap, type WaitReport } from "../../lib/panel-wait-chain";
import { PanelMemberAvatar } from "./panel-member-avatar";
import { PanelSpanRun } from "./text-block";

function WaitSource({ report }: { report: WaitReport }) {
  const locale = useLocale();

  return (
    <div className="flex min-w-0 flex-col gap-1 border-s-2 border-attn/50 ps-3">
      <div className="flex flex-wrap items-center gap-1.5 text-micro text-muted-foreground">
        <span className="break-all font-medium text-fg-2">{report.name}</span>{" "}
        {m.panels_reported_a_wait({}, { locale })}
        {report.time && Number.isFinite(Date.parse(report.time)) ? (
          <Time iso={report.time} />
        ) : null}
      </div>
      {report.source.length ? (
        <PanelSpanRun
          spans={report.source}
          className="text-meta text-fg-2 [&_button]:font-mono [&_button]:text-brand-strong"
        />
      ) : null}
    </div>
  );
}

function WaitPicker({
  reports,
  select,
}: {
  reports: readonly WaitReport[];
  select: (name: string) => void;
}) {
  const locale = useLocale();

  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button type="button" size="xs" variant="quiet" />}>
        {reports.length === 1
          ? m.panels_1_report({}, { locale })
          : m.panels_length_reports({ length: reports.length }, { locale })}
        <ChevronDown aria-hidden="true" />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        {reports.map(report => (
          <DropdownMenuItem key={report.name} onClick={() => select(report.name)}>
            <PanelMemberAvatar name={report.name} size={18} />
            <span className="truncate">{report.name}</span>
            {report.cycle.length ? (
              <Repeat2 className="ms-auto text-attn" aria-label={m.panels_cycle({}, { locale })} />
            ) : null}
          </DropdownMenuItem>
        ))}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function WaitNeighbors({
  names,
  incoming,
  follow,
}: {
  names: readonly string[];
  incoming: boolean;
  follow: (name: string) => void;
}) {
  const locale = useLocale();

  const label = incoming
    ? m.panels_waiting_for_this_member({}, { locale })
    : m.panels_waits_on({}, { locale });
  const gutter = incoming ? "@min-[32rem]/waits:pe-9" : "@min-[32rem]/waits:ps-9";
  return (
    <div role="group" aria-label={label} className="relative flex min-w-0 flex-col">
      <div
        className={cn(
          "mb-1 flex flex-wrap items-center gap-x-1 text-micro text-muted-foreground @min-[32rem]/waits:absolute @min-[32rem]/waits:bottom-full @min-[32rem]/waits:w-full",
          gutter,
          incoming && "@min-[32rem]/waits:justify-end"
        )}
      >
        {incoming ? m.panels_waiters({}, { locale }) : m.panels_waits_on({}, { locale })}{" "}
        <span className="font-medium tabular-nums text-fg-2">{names.length}</span>
      </div>
      {names.length > 0 ? (
        <span
          aria-hidden="true"
          className={cn(
            "absolute top-1/2 hidden w-[1.125rem] border-t border-attn/75 @min-[32rem]/waits:block",
            incoming ? "right-0" : "left-0"
          )}
        >
          {incoming ? (
            <ChevronRight className="absolute -top-[6.5px] -right-1 size-3 text-attn" />
          ) : null}
        </span>
      ) : null}
      {names.length === 0 ? (
        <span
          className={cn(
            "py-2 text-micro text-subtle",
            gutter,
            incoming && "@min-[32rem]/waits:text-end"
          )}
        >
          {m.panels_none_reported({}, { locale })}
        </span>
      ) : null}
      {names.map((name, index) => (
        <div
          className={cn(
            "flex min-w-0 items-stretch",
            incoming && "@min-[32rem]/waits:flex-row-reverse"
          )}
          key={name}
        >
          <span
            aria-hidden="true"
            className={cn(
              "relative flex w-5 shrink-0 items-center text-attn/75 @min-[32rem]/waits:w-9",
              incoming && "@min-[32rem]/waits:-scale-x-100"
            )}
          >
            <span
              className={cn(
                "absolute left-0 w-1/2 border-r border-current",
                index === 0 ? "top-1/2" : "top-0",
                index === names.length - 1 ? "bottom-1/2" : "bottom-0"
              )}
            />
            <span className="absolute right-0 w-1/2 border-t border-current" />
            <ChevronRight
              className={cn(
                "absolute -right-1 size-3",
                incoming && "rotate-180 @min-[32rem]/waits:hidden"
              )}
            />
          </span>
          <button
            data-wait-hop=""
            aria-label={m.panels_follow_name({ name }, { locale })}
            type="button"
            onClick={() => follow(name)}
            className="group my-0.5 flex min-h-8 min-w-0 flex-1 items-center gap-1.5 rounded-md border border-line-soft bg-canvas-soft px-2 py-1 text-start text-meta font-medium text-fg outline-none hover:border-line-strong hover:bg-selected focus-visible:shadow-focus-ring"
          >
            <PanelMemberAvatar name={name} size={18} />
            <span className="min-w-0 flex-1 truncate" title={name}>
              {name}
            </span>
            <ChevronRight
              aria-hidden="true"
              className="size-3 shrink-0 text-subtle group-hover:text-brand-strong"
            />
          </button>
        </div>
      ))}
    </div>
  );
}

function WaitMember({
  name,
  report,
  indirect,
}: {
  name: string;
  report?: WaitReport;
  indirect: number;
}) {
  const locale = useLocale();

  const { memberSessionId, inspectMember } = usePanelBlockHost();
  const session = memberSessionId?.(name);
  return (
    <div className="relative order-first col-span-2 flex min-w-0 flex-wrap items-center justify-center gap-2 rounded-lg border border-brand-dim bg-brand-glow px-2 py-2 @min-[32rem]/waits:order-none @min-[32rem]/waits:col-span-1 @min-[32rem]/waits:flex-col @min-[32rem]/waits:gap-1">
      <PanelMemberAvatar name={name} size={28} />
      <span
        className="min-w-0 break-all text-center text-small-body font-semibold text-fg-strong"
        aria-live="polite"
      >
        {name}
      </span>
      {indirect > 0 ? (
        <span className="text-micro text-muted-foreground">
          +{indirect} {m.panels_indirect({}, { locale })}
        </span>
      ) : null}
      {session && inspectMember && (!report || report.sessionId === session) ? (
        <Button
          type="button"
          aria-label={m.panels_inspect_name({ name }, { locale })}
          size="xs"
          variant="quiet"
          className="text-brand-strong"
          onClick={event => inspectMember(session, event.currentTarget)}
        >
          {m.panels_inspect({}, { locale })}
        </Button>
      ) : null}
    </div>
  );
}

function navigateWaits(event: KeyboardEvent<HTMLElement>, back?: () => void) {
  if (
    event.defaultPrevented ||
    !(event.target instanceof Node) ||
    !event.currentTarget.contains(event.target)
  )
    return;
  if (event.key === "Escape" && back) {
    event.preventDefault();
    event.stopPropagation();
    back();
    return;
  }
  const hops = Array.from(
    event.currentTarget.querySelectorAll<HTMLButtonElement>("[data-wait-hop]")
  );
  const at = hops.findIndex(el => el === event.target);
  const index = {
    ArrowDown: at + 1,
    ArrowRight: at + 1,
    ArrowUp: at - 1,
    ArrowLeft: at - 1,
    Home: 0,
    End: hops.length - 1,
  }[event.key];
  if (index === undefined) return;
  event.preventDefault();
  hops[Math.max(0, Math.min(index, hops.length - 1))]?.focus();
}

function WaitExplorer({ reports }: { reports: readonly WaitReport[] }) {
  const locale = useLocale();

  const { incoming, outgoing } = waitMap(reports);
  const [history, setHistory] = useState<string[]>([]);
  const section = useRef<HTMLElement>(null);
  const trail = history.filter(name => incoming.has(name) || outgoing.has(name));
  const active =
    trail.at(-1) ?? reports.find(entry => incoming.has(entry.name))?.name ?? reports[0]?.name;
  if (!active) return null;
  const report = outgoing.get(active);
  const move = (next: string[]) => {
    section.current?.focus({ preventScroll: true });
    setHistory(next);
  };
  const canGoBack = trail.length > 1;
  const back = () => move(trail.slice(0, -1));
  const follow = (name: string) => move([...(trail.length ? trail : [active]), name].slice(-50));
  return (
    <section
      aria-label={m.panels_reported_waits({}, { locale })}
      tabIndex={-1}
      ref={section}
      onKeyDown={event => navigateWaits(event, canGoBack ? back : undefined)}
      className="@container/waits flex min-w-0 flex-col gap-2 rounded-md outline-none focus-visible:shadow-focus-ring"
      data-slot="panel-list-block"
    >
      <div className="flex flex-wrap items-center gap-1.5">
        <Route className="size-3.5 text-attn" aria-hidden="true" />
        <Eyebrow className="text-muted-foreground">
          {m.panels_reported_waits({}, { locale })}
        </Eyebrow>
        <span className="h-px flex-1 bg-line-soft" />
        {canGoBack ? (
          <Button type="button" size="xs" variant="quiet" onClick={back}>
            <ArrowLeft aria-hidden="true" />
            {m.panels_back({}, { locale })}
          </Button>
        ) : null}
        <WaitPicker reports={reports} select={name => setHistory([name])} />
      </div>
      <div className="grid min-w-0 grid-cols-2 items-start gap-2 @min-[32rem]/waits:grid-cols-[minmax(0,1fr)_minmax(0,.82fr)_minmax(0,1fr)] @min-[32rem]/waits:items-center @min-[32rem]/waits:gap-0 @min-[32rem]/waits:pt-5">
        <WaitNeighbors names={incoming.get(active) ?? []} incoming follow={follow} />
        <WaitMember name={active} report={report} indirect={indirectWaiters(incoming, active)} />
        <WaitNeighbors names={report?.targets ?? []} incoming={false} follow={follow} />
      </div>
      {report?.cycle.length ? (
        <p className="m-0 flex flex-wrap items-center gap-x-1.5 text-meta text-attn">
          <Repeat2 className="size-3.5" aria-hidden="true" />
          {m.panels_cycle_detected({}, { locale })}{" "}
          <span className="wrap-anywhere text-fg-2">{report.cycle.join(", ")}</span>
        </p>
      ) : null}
      {report ? <WaitSource report={report} /> : null}
    </section>
  );
}

/** Do not expose a session-bound source through the diagram if the row itself is hidden. */
export function WaitChain({
  reports,
  children,
}: {
  reports: readonly WaitReport[];
  children: ReactNode;
}) {
  const { workspaceId } = usePanelBlockHost();
  const ids = uniqueSessionIds(reports.map(report => report.sessionId));
  const sessions = useSessionDetails(ids);
  if (
    sessions.length !== reports.length ||
    sessions.some((read, i) => panelBoundSession(read, workspaceId, ids[i]).kind !== "live")
  )
    return children;
  return <WaitExplorer reports={reports} />;
}
