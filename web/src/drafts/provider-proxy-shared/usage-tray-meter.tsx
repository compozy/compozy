/**
 * The menu bar item (S5): how many accounts can work now, or what is left of the pinned one.
 * Without a proxy it shows the limit that ends first. A warning mark joins it when a provider has
 * no account available, that limit is almost at its end, or nothing answers.
 */
import { useState } from "react";

import { Gauge, TriangleAlert } from "@compozy/ui/icons";

import {
  HoverCard,
  HoverCardContent,
  HoverCardTrigger,
  Icon,
  KindIcon,
  Skeleton,
  cn,
} from "@compozy/ui";

import type { UsageAccountsModel } from "./hooks/use-usage-accounts";
import { limitTone, rowLimit, signInName, tightestLimit } from "./model";
import { UsageTrayCard } from "./usage-tray-card";

/** The account and limit the item shows as a percent, or none while it shows the count. */
function trayReading(model: UsageAccountsModel) {
  const account = model.pinned ?? model.tightest;
  const limit = model.pinned ? rowLimit(model.pinned, "week") : account && tightestLimit(account);
  return account && limit && limit.remaining !== null
    ? { account, limit, remaining: limit.remaining }
    : null;
}

function trayLabel(model: UsageAccountsModel): string {
  if (model.proxy === "loading") {
    return model.direct ? "Usage, reading" : "Usage, reading accounts";
  }
  if (model.proxy === "no-key") return "Usage, accounts are not visible";
  const reading = trayReading(model);
  if (!reading && model.direct) return "Usage, no numbers";
  const number = reading
    ? `${model.pinned ? model.labels[reading.account.id] : signInName(reading.account)}, ${reading.limit.label} ${reading.remaining}% left`
    : `${model.available} of ${model.total} accounts available`;
  if (model.proxy !== "offline") return `Usage, ${number}`;
  return `Usage, ${model.direct ? "CompozyOS unavailable" : "proxy offline"}, ${number}`;
}

/** A provider has no account available, the limit is almost at its end, or nothing answers. */
function trayWarns(model: UsageAccountsModel): boolean {
  if (model.proxy !== "connected") return model.proxy === "offline";
  if (model.proxied.some(pool => pool.available === 0)) return true;
  const reading = model.direct ? trayReading(model) : null;
  return reading !== null && limitTone(reading.remaining) === "destructive";
}

/** The mark, the number and the warning of the item. */
function TrayFace({ model }: { model: UsageAccountsModel }) {
  const { proxy, direct } = model;
  const reading = trayReading(model);
  const answered = proxy === "connected" || proxy === "offline";
  return (
    <>
      {reading && answered ? (
        <KindIcon aria-hidden="true" kind={reading.account.provider} tone="default" />
      ) : (
        <Icon as={Gauge} className="size-4" />
      )}
      {proxy === "loading" ? <Skeleton className="h-3 w-7" /> : null}
      {answered && (reading || !direct) ? (
        <span className={cn("text-fg-2", proxy === "offline" && "opacity-60")}>
          {reading ? `${reading.remaining}%` : `${model.available}/${model.total}`}
        </span>
      ) : null}
      {trayWarns(model) ? (
        <TriangleAlert aria-hidden="true" className="size-3.5 text-warning" />
      ) : null}
    </>
  );
}

export interface UsageTrayMeterProps extends Omit<React.ComponentProps<"button">, "children"> {
  model: UsageAccountsModel;
  /** The Usage popover is open, so the hover card stays away. */
  panelOpen: boolean;
  /** Shows the hover card without a pointer, for review. */
  explain?: boolean;
}

export function UsageTrayMeter({
  model,
  panelOpen,
  explain = false,
  className,
  ref,
  ...props
}: UsageTrayMeterProps) {
  const [hover, setHover] = useState(explain);
  return (
    <HoverCard onOpenChange={setHover} open={hover && !panelOpen}>
      <HoverCardTrigger
        onClick={() => setHover(false)}
        render={
          <button
            aria-haspopup="dialog"
            aria-label={trayLabel(model)}
            className={cn(
              className,
              "flex h-8.5 w-auto items-center gap-1.5 px-2.5 text-small-body font-medium tabular-nums"
            )}
            data-slot="usage-tray-meter"
            ref={ref}
            type="button"
            {...props}
          >
            <TrayFace model={model} />
          </button>
        }
      />
      <HoverCardContent align="end" className="w-auto max-w-80 p-0">
        <UsageTrayCard model={model} />
      </HoverCardContent>
    </HoverCard>
  );
}
