import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import { ChevronDown, TriangleAlert, Zap } from "@compozy/ui/icons";
import { useId, type ComponentProps } from "react";

import { type RuntimeSpeed } from "@/lib/api-contract";
import { cn, IntensityMeter, KindIcon, Pill, providerKindIconRegistry } from "@compozy/ui";

import { runtimeTriggerView, type RuntimeTriggerView } from "./trigger-model";
import {
  type RuntimeModelOption,
  type RuntimeProviderOption,
  type RuntimeSelectorValue,
  type RuntimeSelectorVariant,
} from "./types";

export interface RuntimeSelectorTriggerProps extends Omit<
  ComponentProps<"button">,
  "value" | "onClick"
> {
  value: RuntimeSelectorValue;
  provider: RuntimeProviderOption | undefined;
  model: RuntimeModelOption | undefined;
  variant?: RuntimeSelectorVariant;
  open?: boolean;
  needsAuth?: boolean;
  readOnly?: boolean;
  modelPlaceholder?: string;
  /** Session-level ACP speed request; "fast" adds the bolt mark (undefined = unwired). */
  speed?: RuntimeSpeed;
  /** id of the popup dialog the trigger controls (announced via aria-controls). */
  popupId?: string;
  /** id of the surface's visible field caption; names the trigger when set. */
  ariaLabelledby?: string;
  onPress?: () => void;
}

/**
 * Keeps the composer trigger chromeless inside the prompt frame, on the 28px
 * composer toolbar row with the `tool` pill's padding and inner gap (tool pills
 * and icon controls share that height).
 */
function triggerSurfaceClass(
  variant: RuntimeSelectorVariant,
  open: boolean,
  inert: boolean
): string {
  if (variant === "field") {
    return cn(
      "h-input w-full min-w-0 justify-start gap-2 rounded-md border-line bg-canvas px-3 hover:border-line-strong focus-visible:shadow-focus-ring",
      inert && "cursor-not-allowed opacity-60"
    );
  }
  if (variant === "composer") {
    return cn(
      "group h-(--size-button-icon-default) gap-1.5 border-0 bg-transparent ps-1.5 pe-2.5 shadow-none",
      "hover:bg-transparent focus-visible:shadow-focus-ring",
      inert && "cursor-not-allowed opacity-60"
    );
  }
  return cn(
    // Hover and open are the `selected` plate alone: `shadow-card` carries the
    // line ring, which would read as a ringed pressed state (P4).
    "border-transparent bg-surface-2 hover:bg-selected focus-visible:shadow-focus-ring",
    variant === "small" ? "h-button-lg gap-2 px-2.5" : "h-button-lg gap-2.5 px-3",
    open && "bg-selected",
    inert && "cursor-not-allowed opacity-60 hover:bg-transparent"
  );
}

function TriggerModelName({
  name,
  variant,
  inert,
}: {
  name: string;
  variant: RuntimeSelectorVariant;
  inert: boolean;
}) {
  const composer = variant === "composer";
  return (
    <span
      className={cn(
        "max-w-[150px] truncate text-small-body font-medium",
        composer ? "text-fg-2 transition-colors group-data-[open=true]:text-fg" : "text-fg",
        composer && !inert && "group-hover:text-fg"
      )}
    >
      {name}
    </span>
  );
}

function TriggerFastMark() {
  const locale = useLocale();

  return (
    <span
      title={m.web_core_fast_speed_requested_9({}, { locale })}
      data-slot="runtime-selector-fast"
      className="grid shrink-0 place-items-center text-fg-2"
    >
      <Zap aria-hidden="true" className="size-3 fill-current" />
    </span>
  );
}

function TriggerWarningMark({ label }: { label: string }) {
  return (
    <span
      role="img"
      aria-label={label}
      title={label}
      className="grid shrink-0 place-items-center text-warning"
    >
      <TriangleAlert aria-hidden="true" className="size-3.5" />
    </span>
  );
}

/** Marks a pinned value whose provider is turned off; the aria summary already names it. */
function TriggerDisabledMark({ show }: { show: boolean }) {
  const locale = useLocale();

  if (!show) return null;
  return (
    <Pill aria-hidden="true" data-slot="runtime-selector-disabled" tone="neutral">
      {m.web_core_disabled({}, { locale })}
    </Pill>
  );
}

function TriggerValue({
  view,
  variant,
  inert,
}: {
  view: RuntimeTriggerView;
  variant: RuntimeSelectorVariant;
  inert: boolean;
}) {
  return (
    <>
      <KindIcon
        kind={view.providerKind}
        registry={providerKindIconRegistry}
        size="sm"
        tone="default"
        className="shrink-0"
      />
      {view.compact ? null : (
        <TriggerModelName name={view.modelName} variant={variant} inert={inert} />
      )}
      {view.meter ? (
        <IntensityMeter
          position={view.meter.position}
          hollow={view.meter.hollow}
          className="shrink-0"
        />
      ) : null}
      <TriggerDisabledMark show={view.showDisabledMark} />
      {view.showFast ? <TriggerFastMark /> : null}
      {view.warningLabel ? <TriggerWarningMark label={view.warningLabel} /> : null}
    </>
  );
}

/**
 * One click surface: the whole closed selector is a single button that opens
 * (or closes) the popup — no per-segment deep links, no divider chrome. It
 * shows only the provider mark, the model name, and the reasoning meter; the
 * words (provider name, effort label) live in the popup and the aria summary.
 */
export function RuntimeSelectorTrigger({
  value,
  provider,
  model,
  variant = "default",
  open = false,
  needsAuth = false,
  disabled = false,
  readOnly = false,
  modelPlaceholder,
  speed,
  popupId,
  ariaLabelledby,
  onPress,
  className,
  ref,
  ...props
}: RuntimeSelectorTriggerProps) {
  const locale = useLocale();

  const inert = disabled || readOnly;
  const view = runtimeTriggerView(
    {
      value,
      provider,
      model,
      variant,
      needsAuth,
      modelPlaceholder,
      speed,
    },
    locale
  );

  // With an external caption the accessible name composes caption + value
  // (label-then-value, like a native select); standalone, the summary is the
  // whole name.
  const valueSummaryId = useId();
  const accessibleName = ariaLabelledby
    ? { "aria-labelledby": `${ariaLabelledby} ${valueSummaryId}` }
    : {
        "aria-label": m.web_core_runtime_value_summary(
          { value_summary: view.valueSummary },
          { locale }
        ),
      };

  return (
    <button
      ref={ref}
      type="button"
      disabled={disabled}
      aria-disabled={readOnly || undefined}
      aria-haspopup="dialog"
      aria-expanded={open}
      aria-controls={open ? popupId : undefined}
      {...accessibleName}
      data-open={open ? "true" : "false"}
      data-variant={variant}
      className={cn(
        "inline-flex select-none items-center rounded-pill border outline-none transition-colors",
        triggerSurfaceClass(variant, open, inert),
        className
      )}
      onClick={() => {
        if (!inert) onPress?.();
      }}
      {...props}
    >
      <span id={valueSummaryId} className="sr-only">
        {view.valueSummary}
      </span>
      <TriggerValue view={view} variant={variant} inert={inert} />
      <ChevronDown
        aria-hidden="true"
        data-slot="runtime-selector-chevron"
        className={cn(
          "size-3.5 shrink-0 transition-[transform,color]",
          variant === "field" && "ms-auto",
          variant === "composer" ? "text-fg-2" : "text-faint",
          variant === "composer" && !inert && "group-hover:text-fg",
          open && "rotate-180 text-fg"
        )}
      />
    </button>
  );
}
