import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { Check } from "@compozy/ui/icons";
import { useId, type ReactNode } from "react";

import {
  Button,
  Pill,
  Skeleton,
  SkeletonRegion,
  Spinner,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
} from "@compozy/ui";

import type { MarketplaceSetupState } from "../lib/marketplace-setup-state";
import type { MarketplaceCatalogListing } from "../types";
import { MarketplaceInstalledServerTrail } from "./marketplace-installed-server-trail";
import {
  MarketplaceInstalledTrailControls,
  type MarketplaceInstalledTrailProps,
} from "./marketplace-installed-trail-controls";
import { formatMarketplaceVersion } from "./marketplace-ui";

const defaultInstallBlockerForLocale = (locale = getLocale()) =>
  m.marketplace_your_install_policy_blocks_unverified_extensions_change_it({}, { locale });

/** Installed-row state a Browse row carries; the detail head reads only `installed`. */
interface MarketplaceCatalogTrailSetup {
  state: MarketplaceSetupState;
  /** Cause of the enable an Add could not finish. */
  enableCause?: string | null;
  enabling?: boolean;
  onTurnOn: () => void;
  onRetry: () => void;
  /** The daemon's recorded MCP server failure, shown on the `server-failed` word. */
  serverFailure?: string | null;
  /** The Set up control: it owns its sign-in flow, so the row passes it in. */
  setUpAction?: ReactNode;
}

interface MarketplaceCatalogTrailProps {
  entry: MarketplaceCatalogListing;
  pending?: boolean;
  onInstall: (entry: MarketplaceCatalogListing) => void;
  onUpdate: (entry: MarketplaceCatalogListing) => void;
  setup?: MarketplaceCatalogTrailSetup;
}

/**
 * Catalog trail, one state at a time (top wins): pending → conflict → blocked → update → setup
 * state (Set up · Ready · Unavailable · Turn on · Couldn't turn on · unknown) → installed → Add.
 * An installed row that still needs the user (Set up · Turn on · Couldn't turn on) keeps that
 * action beside a Blocked word or an Update, so catalog status never hides how to finish the
 * installed copy.
 * Blocked is a status word, never a disabled button pretending to be an action. The same trail
 * rides the catalog row and the detail window head, where actions stay `secondary` — a window
 * head never carries the inverted primary.
 */
function MarketplaceCatalogTrail({
  entry,
  pending = false,
  onInstall,
  onUpdate,
  setup,
}: MarketplaceCatalogTrailProps) {
  const locale = useLocale();

  if (pending) return <MarketplacePendingAction entry={entry} />;
  if (entry.name_conflict) {
    return <MarketplaceNameConflict entry={entry} origin={entry.name_conflict} />;
  }
  const pendingSetup =
    entry.installed && setup && SETUP_ACTION_STATES.has(setup.state) ? (
      <MarketplaceSetupWord entry={entry} setup={setup} />
    ) : null;
  if (isInstallBlocked(entry)) {
    return (
      <>
        {pendingSetup}
        <MarketplaceInstallBlocked entry={entry} />
      </>
    );
  }
  if (entry.update_available) {
    return (
      <>
        {pendingSetup}
        <MarketplaceUpdateAction entry={entry} onUpdate={onUpdate} />
      </>
    );
  }
  if (entry.installed && setup && hasSetupWord(setup)) {
    return <MarketplaceSetupWord entry={entry} setup={setup} />;
  }
  if (entry.installed) return <MarketplaceInstalledWord entry={entry} />;
  return (
    <Button
      aria-label={m.marketplace_add_name({ name: entry.name }, { locale })}
      data-testid={`marketplace-action-${entry.entry_id}`}
      onClick={() => onInstall(entry)}
      size="sm"
      type="button"
      variant="secondary"
    >
      {m.marketplace_add({}, { locale })}
    </Button>
  );
}

/** Setup states that ask the user to act on the installed copy. */
const SETUP_ACTION_STATES: ReadonlySet<MarketplaceSetupState> = new Set([
  "setup",
  "turn-on",
  "enable-failed",
]);

/**
 * Whether the setup state has its own word; otherwise (`installed`, a Set up with no control, an
 * Add state) the row falls back to the honest Installed word instead of rendering nothing.
 */
function hasSetupWord(setup: MarketplaceCatalogTrailSetup): boolean {
  switch (setup.state) {
    case "unknown":
    case "ready":
    case "turn-on":
    case "enable-failed":
    case "server-failed":
      return true;
    case "setup":
      return setup.setUpAction != null;
    default:
      return false;
  }
}

function isInstallBlocked(entry: MarketplaceCatalogListing): boolean {
  return entry.trust?.decision === "blocked" || entry.installable === false;
}

function MarketplacePendingAction({ entry }: { entry: MarketplaceCatalogListing }) {
  const locale = useLocale();

  const updating = Boolean(entry.update_available);
  return (
    <Button
      aria-label={`${updating ? m.marketplace_updating_2({}, { locale }) : m.marketplace_adding_2({}, { locale })} ${entry.name}`}
      data-testid={`marketplace-action-${entry.entry_id}`}
      disabled
      size="sm"
      type="button"
      variant="secondary"
    >
      <Spinner aria-hidden="true" className="size-3.5" />
      {updating ? m.marketplace_updating({}, { locale }) : m.marketplace_adding({}, { locale })}
    </Button>
  );
}

function MarketplaceNameConflict({
  entry,
  origin,
}: {
  entry: MarketplaceCatalogListing;
  origin: NonNullable<MarketplaceCatalogListing["name_conflict"]>;
}) {
  const locale = useLocale();

  return (
    <Pill
      className="cursor-help"
      data-testid={`marketplace-name-conflict-${entry.entry_id}`}
      form="plain"
      title={m.marketplace_this_name_is_already_installed_from_source_entry(
        { source: origin.source, entry_id: origin.entry_id, source_ref: String(origin.source_ref) },
        { locale }
      )}
      tone="warning"
    >
      <Pill.Dot />
      {m.marketplace_name_in_use({}, { locale })}
    </Pill>
  );
}

function MarketplaceInstallBlocked({ entry }: { entry: MarketplaceCatalogListing }) {
  const locale = useLocale();

  return (
    <Pill
      className="cursor-help"
      data-testid={`marketplace-blocked-${entry.entry_id}`}
      form="plain"
      title={entry.install_blocker?.trim() || defaultInstallBlockerForLocale(locale)}
      tone="destructive"
    >
      <Pill.Dot />
      {m.marketplace_blocked({}, { locale })}
    </Pill>
  );
}

function MarketplaceUpdateAction({
  entry,
  onUpdate,
}: {
  entry: MarketplaceCatalogListing;
  onUpdate: (entry: MarketplaceCatalogListing) => void;
}) {
  const locale = useLocale();

  const version = formatMarketplaceVersion(entry.version);
  return (
    <>
      {version ? (
        <span className="font-mono text-mono-id text-faint tabular-nums">{version}</span>
      ) : null}
      <Button
        aria-label={m.marketplace_update_name({ name: entry.name }, { locale })}
        data-testid={`marketplace-action-${entry.entry_id}`}
        onClick={() => onUpdate(entry)}
        size="sm"
        type="button"
        variant="secondary"
      >
        {m.marketplace_update({}, { locale })}
      </Button>
    </>
  );
}

function MarketplaceInstalledWord({ entry }: { entry: MarketplaceCatalogListing }) {
  const locale = useLocale();

  return (
    <span
      className="inline-flex items-center gap-1.5 text-eyebrow font-medium text-muted-foreground"
      data-testid={`marketplace-installed-${entry.entry_id}`}
    >
      <Check aria-hidden="true" className="size-3" />
      {m.marketplace_installed_2({}, { locale })}
    </span>
  );
}

/** The installed half of US-007: one word or one button, never Ready without inventory truth. */
function MarketplaceSetupWord({
  entry,
  setup,
}: {
  entry: MarketplaceCatalogListing;
  setup: MarketplaceCatalogTrailSetup;
}): ReactNode {
  const locale = useLocale();

  switch (setup.state) {
    case "unknown":
      return (
        <SkeletonRegion
          data-testid={`marketplace-setup-unknown-${entry.entry_id}`}
          label={m.marketplace_checking_name({ name: entry.name }, { locale })}
        >
          <Skeleton className="h-button-sm w-16" />
        </SkeletonRegion>
      );
    case "setup":
      return setup.setUpAction ?? null;
    case "ready":
      return (
        <span
          className="inline-flex items-center gap-1.5 text-eyebrow font-medium text-subtle"
          data-testid={`marketplace-ready-${entry.entry_id}`}
        >
          <Check aria-hidden="true" className="size-3" />
          {m.marketplace_ready({}, { locale })}
        </span>
      );
    case "turn-on":
      return (
        <Button
          aria-label={m.marketplace_turn_on_name({ name: entry.name }, { locale })}
          data-testid={`marketplace-turn-on-${entry.entry_id}`}
          disabled={setup.enabling}
          onClick={setup.onTurnOn}
          size="sm"
          type="button"
          variant="ghost"
        >
          {setup.enabling ? <Spinner aria-hidden="true" className="size-3.5" /> : null}
          {m.marketplace_turn_on({}, { locale })}
        </Button>
      );
    case "enable-failed":
      return <MarketplaceEnableFailed entry={entry} setup={setup} />;
    case "server-failed":
      return (
        <Pill
          className="cursor-help"
          data-testid={`marketplace-server-failed-${entry.entry_id}`}
          form="plain"
          title={setup.serverFailure ?? undefined}
          tone="destructive"
        >
          <Pill.Dot />
          {m.marketplace_unavailable({}, { locale })}
        </Pill>
      );
    default:
      return null;
  }
}

/**
 * Couldn't turn on + Retry. The cause is the Retry button's accessible description and its
 * tooltip, so keyboard, touch and screen-reader users reach it, not only a mouse hover.
 */
function MarketplaceEnableFailed({
  entry,
  setup,
}: {
  entry: MarketplaceCatalogListing;
  setup: MarketplaceCatalogTrailSetup;
}) {
  const locale = useLocale();

  const causeId = useId();
  const cause = setup.enableCause
    ? m.marketplace_added_but_couldnt_turn_on_enablecause(
        { enableCause: setup.enableCause },
        { locale }
      )
    : null;
  const retry = (
    <Button
      aria-describedby={cause ? causeId : undefined}
      aria-label={m.marketplace_retry_turning_on_name({ name: entry.name }, { locale })}
      data-testid={`marketplace-enable-retry-${entry.entry_id}`}
      disabled={setup.enabling}
      onClick={setup.onRetry}
      size="sm"
      type="button"
      variant="ghost"
    >
      {setup.enabling ? <Spinner aria-hidden="true" className="size-3.5" /> : null}
      {m.marketplace_retry({}, { locale })}
    </Button>
  );
  return (
    <>
      <Pill
        data-testid={`marketplace-enable-failed-${entry.entry_id}`}
        form="plain"
        tone="destructive"
      >
        <Pill.Dot />
        {m.marketplace_couldnt_turn_on({}, { locale })}
      </Pill>
      {cause ? (
        <>
          <span className="sr-only" id={causeId}>
            {cause}
          </span>
          <Tooltip>
            <TooltipTrigger render={retry} />
            <TooltipContent>{cause}</TooltipContent>
          </Tooltip>
        </>
      ) : (
        retry
      )}
    </>
  );
}

/**
 * Installed trail: the readiness word first, then update, the enable switch and the overflow. A
 * dev overlay shadows the published row without owning it, so enable/update stay on the published
 * extension. "Needs configuration" is daemon truth (`missing_inputs`), never inferred from the
 * listing. Rows whose extension provides an MCP server add the server's status word, Authorize
 * and Edit configuration on top of the same controls.
 */
function MarketplaceInstalledTrail(props: MarketplaceInstalledTrailProps) {
  if (props.item.extension.mcp_servers.length > 0) {
    return <MarketplaceInstalledServerTrail {...props} />;
  }
  return <MarketplaceInstalledTrailControls {...props} />;
}

export { MarketplaceCatalogTrail, MarketplaceInstalledTrail };
export type {
  MarketplaceCatalogTrailProps,
  MarketplaceCatalogTrailSetup,
  MarketplaceInstalledTrailProps,
};
