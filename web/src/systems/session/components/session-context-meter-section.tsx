import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_inspector";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentProps } from "react";
import { Gauge } from "@compozy/ui/icons";
import { Pill, StackedProgress, StatusBreakdown, cn } from "@compozy/ui";
import type { SessionContextView } from "../lib/session-context";
import { formatContextTokens } from "../lib/context-format";
import type { SessionPayload } from "../types";
import {
  describeSessionContextMeter,
  type SessionContextMeterView,
  type SessionContextTiersView,
} from "../lib/session-context-view";
import { SessionContextCompactAction } from "./session-context-compact-action";
import { SessionInspectorEmpty, SessionInspectorSection } from "./session-inspector-section";
import { SessionContextMeterSkeleton } from "./session-inspector-skeleton";

type StatusBreakdownItem = ComponentProps<typeof StatusBreakdown>["items"][number];

/** Tier swatches are magnitude keys: 8px squares, never signal dots. */
function TierSwatch({ className, ...props }: ComponentProps<"span">) {
  return (
    <span
      aria-hidden="true"
      className={cn("size-2 shrink-0 rounded-[2px]", className)}
      {...props}
    />
  );
}

function TierLabel({ children, approx }: { children: string; approx?: boolean }) {
  const locale = useLocale();

  return (
    <>
      <span className="truncate font-medium text-fg">{children}</span>
      {approx ? (
        <em
          aria-label={m.session_inspector_approximately({}, { locale })}
          className="text-micro not-italic text-faint"
        >
          ≈
        </em>
      ) : null}
    </>
  );
}

function compozyTierItem(tiers: SessionContextTiersView, locale: Locale): StatusBreakdownItem[] {
  const { compozy } = tiers;
  if (!compozy) return [];
  const caveat = compozy.exceeds
    ? m.session_inspector_estimate_exceeds_reported({}, { locale })
    : tiers.stale
      ? m.session_inspector_may_have_been_summarized({}, { locale })
      : undefined;
  return [
    {
      id: "compozy",
      label: <TierLabel approx>{m.session_inspector_compozy_os_context({}, { locale })}</TierLabel>,
      swatch: <TierSwatch className={tiers.stale ? "bg-brand-dim" : "bg-brand"} />,
      value: compozy.value,
      formattedValue: formatContextTokens(compozy.value, locale),
      detail: compozy.exceeds
        ? m.session_inspector_of_value(
            { value: formatContextTokens(compozy.raw, locale) },
            { locale }
          )
        : undefined,
      note: caveat ? <span className="text-warning">{caveat}</span> : undefined,
      tone: "brand",
      showBar: false,
    },
  ];
}

/** The three-tier bar and its legend: magnitude colours only. */
function SessionContextTiers({ tiers }: { tiers: SessionContextTiersView }) {
  const locale = useLocale();

  const items: StatusBreakdownItem[] = [
    ...compozyTierItem(tiers, locale),
    {
      id: "agent",
      label: <TierLabel>{m.session_inspector_agent_conversation({}, { locale })}</TierLabel>,
      swatch: <TierSwatch className="bg-muted-foreground" />,
      value: tiers.agent,
      formattedValue: formatContextTokens(tiers.agent, locale),
      tone: "neutral",
      showBar: false,
    },
    {
      id: "free",
      label: <TierLabel>{m.session_inspector_free({}, { locale })}</TierLabel>,
      swatch: <TierSwatch className="bg-surface-2 shadow-hairline-inset" />,
      value: tiers.free,
      formattedValue: formatContextTokens(tiers.free, locale),
      tone: "neutral",
      showBar: false,
    },
  ];
  return (
    <>
      <StackedProgress
        className={tiers.stale ? "[&_[data-tone=brand]]:bg-brand-dim" : undefined}
        ariaLabel={m.session_inspector_context_window_value_of_detail1_used(
          {
            value: formatContextTokens(tiers.used, locale),
            detail1: formatContextTokens(tiers.total, locale),
          },
          { locale }
        )}
        total={tiers.total}
        segments={[
          {
            value: tiers.compozy?.value ?? 0,
            tone: "brand",
            label: m.session_inspector_compozy_os_context({}, { locale }),
          },
          {
            value: tiers.agent,
            tone: "neutral",
            label: m.session_inspector_agent_conversation({}, { locale }),
          },
        ]}
      />
      <StatusBreakdown total={tiers.total} items={items} />
    </>
  );
}

function SessionContextMeterBody({ view }: { view: SessionContextMeterView }) {
  const locale = useLocale();

  if (view.kind === "loading") return <SessionContextMeterSkeleton />;
  if (view.kind === "empty") {
    return <SessionInspectorEmpty icon={Gauge} title={view.title} description={view.description} />;
  }
  if (view.kind === "unknown") {
    return (
      <>
        <p className="text-small-body font-medium text-fg">
          {m.session_inspector_context_usage_unknown({}, { locale })}
        </p>
        <p className="text-micro leading-4 text-subtle">{view.sentence}</p>
      </>
    );
  }
  return (
    <>
      <div className="flex flex-wrap items-baseline gap-2 tabular-nums">
        <span className="text-kpi-compact leading-none font-semibold tracking-tight text-fg">
          {view.value}
        </span>
        <span className="font-mono text-mono-id text-muted-foreground">{view.amount}</span>
        {view.chip ? (
          <span className="ml-auto self-center">
            <Pill size="xs" form={view.chip.form} tone={view.chip.tone}>
              {view.chip.label}
            </Pill>
          </span>
        ) : null}
      </div>
      {view.tiers ? <SessionContextTiers tiers={view.tiers} /> : null}
    </>
  );
}

export function SessionContextMeterSection({
  context,
  session,
}: {
  context: SessionContextView;
  /** The inspected session; its advertised commands decide whether Compact now is offered. */
  session?: SessionPayload;
}) {
  const locale = useLocale();

  const view = describeSessionContextMeter(context, locale);
  return (
    <SessionInspectorSection data-testid="session-context-meter">
      <SessionContextMeterBody view={view} />
      {session ? <SessionContextCompactAction session={session} /> : null}
    </SessionInspectorSection>
  );
}
