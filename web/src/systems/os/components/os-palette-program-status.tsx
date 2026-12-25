import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { RefreshCw, TriangleAlert, Unplug } from "@compozy/ui/icons";

import { Spinner } from "@compozy/ui";

import type { CmdPaletteViewProgramPhase } from "../stores/cmd-palette-view-program-store";
import { OsPaletteRetryButton } from "./os-palette-retry-button";

export function OsPaletteProgramBand({
  phase,
  onRetry,
}: {
  phase: "busy" | "degraded";
  onRetry: () => void;
}) {
  const locale = useLocale();
  if (phase === "busy") {
    return (
      <div
        className="flex items-center gap-2 bg-surface-2 px-4 py-2 text-small-body text-muted-foreground"
        data-program-band="busy"
        role="status"
      >
        <Spinner aria-hidden="true" className="size-3.5" />
        <span>{m.shell_updating({}, { locale })}</span>
      </div>
    );
  }
  return (
    <div
      className="flex items-center gap-2 bg-warning-tint px-4 py-2 text-small-body text-warning"
      data-program-band="degraded"
      role="status"
    >
      <TriangleAlert aria-hidden="true" className="size-3.5" />
      <span>{m.shell_some_results_may_be_out_of_date({}, { locale })}</span>
      <OsPaletteRetryButton className="ms-auto" onRetry={onRetry} />
    </div>
  );
}

export function OsPaletteProgramFailure({
  error,
  phase,
  source,
  onRetry,
}: {
  error: string | null;
  phase: Extract<CmdPaletteViewProgramPhase, "circuit-open" | "unavailable">;
  source: string;
  /** Opens the view again. A view that the host stopped has none: the palette must close first. */
  onRetry: () => void;
}) {
  const locale = useLocale();
  const broken = phase === "circuit-open";
  const Icon = broken ? Unplug : TriangleAlert;
  return (
    <div
      className="flex min-h-44 flex-col wrap-anywhere items-center justify-center gap-1 px-6 text-center text-small-body"
      data-program-frame={phase}
      role="status"
    >
      <Icon
        aria-hidden="true"
        className={broken ? "mb-2 size-5 text-muted-foreground" : "mb-2 size-5 text-warning"}
      />
      <strong className="font-medium text-fg">
        {broken
          ? m.shell_this_view_stopped_working({}, { locale })
          : m.shell_this_view_isnt_available({}, { locale })}
      </strong>
      <span className="text-muted-foreground">{source}</span>
      {broken ? (
        <span className="text-faint">
          {m.shell_close_and_reopen_the_palette_to_try_again({}, { locale })}
        </span>
      ) : null}
      {!broken && error ? <span className="mt-1 text-muted-foreground">{error}</span> : null}
      {broken ? null : <OsPaletteRetryButton className="mt-3" onRetry={onRetry} />}
    </div>
  );
}

export function OsPaletteProgramReloaded() {
  const locale = useLocale();
  return (
    <div
      className="flex items-center gap-2 bg-success-tint px-4 py-2 text-small-body text-success"
      data-program-band="reloaded"
      role="status"
    >
      <RefreshCw aria-hidden="true" className="size-3.5" />
      <span>{m.shell_view_updated({}, { locale })}</span>
    </div>
  );
}
