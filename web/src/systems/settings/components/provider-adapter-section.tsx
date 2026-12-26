import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";

import {
  Button,
  Eyebrow,
  MetadataList,
  MetadataListRow,
  MonoId,
  Spinner,
  Time,
  type PillTone,
} from "@compozy/ui";

import {
  useProvider,
  useProviderAdapterAction,
  type ProviderAdapter,
  type ProviderAdapterAction,
} from "@/systems/providers";

import { ProviderStatusLabel } from "./provider-status-label";

const STATE_VIEW: Record<
  ProviderAdapter["state"],
  { label: typeof m.settings_providers_adapter_state_current; tone: PillTone }
> = {
  not_installed: { label: m.settings_providers_adapter_state_not_installed, tone: "neutral" },
  current: { label: m.settings_providers_adapter_state_current, tone: "success" },
  update_available: { label: m.settings_providers_adapter_state_update_available, tone: "info" },
  installing: { label: m.settings_providers_adapter_state_installing, tone: "info" },
  failed: { label: m.settings_providers_adapter_state_failed, tone: "destructive" },
  blocked: { label: m.settings_providers_adapter_state_blocked, tone: "warning" },
};

/**
 * The managed adapter of a provider: versions, state, last check, and the check, update and roll
 * back actions. A provider with its own command has no managed adapter and shows nothing.
 */
export function ProviderAdapterSection({ providerId }: { providerId: string }) {
  const { data: provider } = useProvider({ providerId });
  if (!provider?.adapter) return null;
  return <ManagedAdapter adapter={provider.adapter} providerId={providerId} />;
}

function ManagedAdapter({ adapter, providerId }: { adapter: ProviderAdapter; providerId: string }) {
  const locale = useLocale();
  const action = useProviderAdapterAction(providerId);
  const state = STATE_VIEW[adapter.state];
  const hint = adapterHint(adapter, locale);
  // The daemon keeps the last failure until the running install ends.
  const lastError = adapter.state === "installing" ? undefined : adapter.last_error;
  const failure = action.error?.message ?? lastError?.message;
  return (
    <section
      className="flex flex-col gap-2.5"
      data-section="adapter"
      data-testid="provider-detail-adapter"
    >
      <Eyebrow className="text-subtle">{m.settings_providers_adapter({}, { locale })}</Eyebrow>
      <div className="flex flex-col gap-1">
        <ProviderStatusLabel
          data-state={adapter.state}
          data-testid="provider-detail-adapter-state"
          label={state.label({}, { locale })}
          tone={state.tone}
        />
        {hint ? <p className="text-small-body text-muted-foreground">{hint}</p> : null}
        {failure ? (
          <p className="text-small-body wrap-anywhere text-destructive" role="alert">
            {failure}
          </p>
        ) : null}
      </div>
      <AdapterFacts adapter={adapter} />
      <AdapterActions
        adapter={adapter}
        onAction={action.mutate}
        pending={action.isPending ? action.variables : null}
      />
    </section>
  );
}

function adapterHint(adapter: ProviderAdapter, locale: Locale): string | null {
  if (adapter.held) return m.settings_providers_adapter_held({}, { locale });
  if (adapter.state === "not_installed") {
    return m.settings_providers_adapter_installs_on_start({}, { locale });
  }
  return null;
}

function AdapterFacts({ adapter }: { adapter: ProviderAdapter }) {
  const locale = useLocale();
  const { installed_version: installed, available_version: available } = adapter;
  return (
    <MetadataList className="[&_[data-slot=mono-id]]:max-w-full [&_[data-slot=mono-id-value]]:whitespace-normal [&_[data-slot=mono-id-value]]:wrap-anywhere">
      <MetadataListRow label={m.settings_providers_adapter_package({}, { locale })}>
        <MonoId preserveCase value={adapter.package} />
      </MetadataListRow>
      {installed ? (
        <MetadataListRow label={m.settings_providers_adapter_installed_version({}, { locale })}>
          <MonoId preserveCase value={installed} />
        </MetadataListRow>
      ) : null}
      {available && available !== installed ? (
        <MetadataListRow label={m.settings_providers_adapter_available_version({}, { locale })}>
          <MonoId preserveCase value={available} />
        </MetadataListRow>
      ) : null}
      <MetadataListRow label={m.settings_providers_adapter_last_check({}, { locale })}>
        {adapter.last_check_at ? (
          <Time iso={adapter.last_check_at} mode="relative" />
        ) : (
          m.settings_providers_adapter_never_checked({}, { locale })
        )}
      </MetadataListRow>
    </MetadataList>
  );
}

function AdapterActions({
  adapter,
  pending,
  onAction,
}: {
  adapter: ProviderAdapter;
  pending: ProviderAdapterAction | null;
  onAction: (action: ProviderAdapterAction) => void;
}) {
  const locale = useLocale();
  const busy = pending !== null || adapter.state === "installing";
  const target = adapter.available_version ?? adapter.baseline_version;
  return (
    <div className="flex flex-wrap items-center gap-2">
      {adapter.can_update ? (
        <AdapterButton
          busy={busy}
          label={(adapter.installed_version
            ? m.settings_providers_adapter_update_to
            : m.settings_providers_adapter_install)({ version: target }, { locale })}
          onClick={() => onAction("update")}
          running={pending === "update"}
          testId="provider-detail-adapter-update"
          variant="secondary"
        />
      ) : null}
      <AdapterButton
        busy={busy}
        label={m.settings_providers_adapter_check({}, { locale })}
        onClick={() => onAction("check")}
        running={pending === "check"}
        testId="provider-detail-adapter-check"
        variant="ghost"
      />
      {adapter.can_roll_back && adapter.previous_version ? (
        <AdapterButton
          busy={busy}
          label={m.settings_providers_adapter_roll_back_to(
            { version: adapter.previous_version },
            { locale }
          )}
          onClick={() => onAction("rollback")}
          running={pending === "rollback"}
          testId="provider-detail-adapter-rollback"
          variant="ghost"
        />
      ) : null}
    </div>
  );
}

function AdapterButton({
  label,
  busy,
  running,
  onClick,
  testId,
  variant,
}: {
  label: string;
  busy: boolean;
  running: boolean;
  onClick: () => void;
  testId: string;
  variant: "secondary" | "ghost";
}) {
  return (
    <Button
      aria-busy={running || undefined}
      className="w-fit"
      data-testid={testId}
      disabled={busy}
      onClick={onClick}
      size="sm"
      type="button"
      variant={variant}
    >
      {running ? <Spinner aria-hidden="true" className="size-3.5" /> : null}
      {label}
    </Button>
  );
}
