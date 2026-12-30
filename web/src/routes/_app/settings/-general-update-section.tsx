import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/web_routes";
import { useLocale } from "@compozy/i18n/react";
import { Download, ExternalLink, RefreshCw } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import {
  Button,
  CopyIconButton,
  formatAbsoluteTime,
  Pill,
  SkeletonRegion,
  SkeletonText,
  Spinner,
} from "@compozy/ui";
import {
  SettingRow,
  SettingValue,
  SettingsGroup,
  settingsProductUpdate,
  settingsUpdateHolderLabel,
  settingsUpdateView,
} from "@/systems/settings";
import type {
  SettingsProductUpdateView,
  SettingsUpdateApplyResult,
  SettingsUpdateCancelResult,
  SettingsUpdateHolder,
  SettingsUpdateStatus,
} from "@/systems/settings";

export interface GeneralUpdateActions {
  check: () => void;
  isChecking: boolean;
  checkError: string | null;
  /** Updates every part of CompozyOS this surface may update, in one operation. */
  apply: () => void;
  cancel: () => void;
  isApplying: boolean;
  isCanceling: boolean;
  /** The daemon's own answer to the last apply — `accepted` or `blocked`. */
  result: SettingsUpdateApplyResult | null;
  /** The daemon's own answer to the last cancel — `canceled` or declined. */
  cancelResult: SettingsUpdateCancelResult | null;
  error: string | null;
}

interface GeneralUpdateSectionProps {
  data?: SettingsUpdateStatus;
  error: unknown;
  isError: boolean;
  isLoading: boolean;
  actions: GeneralUpdateActions;
}

function RetryButton({ isFetching, onRetry }: { isFetching: boolean; onRetry: () => void }) {
  const locale = useLocale();

  return (
    <Button
      data-testid="settings-page-general-update-retry"
      disabled={isFetching}
      onClick={onRetry}
      size="sm"
      type="button"
      variant="ghost"
    >
      {isFetching ? (
        <Spinner aria-hidden="true" className="size-3.5" />
      ) : (
        <RefreshCw aria-hidden="true" />
      )}
      {m.web_routes_retry({}, { locale })}
    </Button>
  );
}

/** Who holds the update channel, in plain words; the process id stays in the tooltip. */
function UpdateHolderValue({ holder }: { holder: SettingsUpdateHolder }) {
  const locale = useLocale();

  return (
    <span
      title={m.web_routes_surface_pid_pid({ surface: holder.surface, pid: holder.pid }, { locale })}
    >
      <SettingValue>
        {m.web_routes_in_use_by_settings_update_holder_label(
          { settings_update_holder_label: String(settingsUpdateHolderLabel(holder, locale)) },
          { locale }
        )}
      </SettingValue>
    </span>
  );
}

function UpdatesGroup({
  description,
  action,
  children,
}: {
  description?: ReactNode;
  action?: ReactNode;
  children: ReactNode;
}) {
  const locale = useLocale();

  return (
    <SettingsGroup
      className="@container/updates"
      action={action}
      data-testid="settings-page-general-updates"
      description={description}
      title={m.web_routes_updates({}, { locale })}
    >
      {children}
    </SettingsGroup>
  );
}

/** The first read of the update status: the group's own title and row label, a placeholder for the verdict. */
function UpdateCheckingGroup() {
  const locale = useLocale();

  return (
    <SkeletonRegion
      data-testid="settings-page-general-update-checking"
      label={m.web_routes_checking_for_a_new_version({}, { locale })}
    >
      <UpdatesGroup>
        <SettingRow
          data-testid="settings-page-general-update-status"
          label="CompozyOS"
          control={<SkeletonText className="w-32 text-small-body" />}
        />
      </UpdatesGroup>
    </SkeletonRegion>
  );
}

function UpdateFailureGroup({
  failed,
  message,
  isFetching,
  onRetry,
}: {
  failed: boolean;
  message: string;
  isFetching: boolean;
  onRetry: () => void;
}) {
  const locale = useLocale();

  return (
    <UpdatesGroup>
      <SettingRow
        data-testid="settings-page-general-update-status"
        description={message}
        label="CompozyOS"
        control={
          <>
            <Pill form="plain" tone={failed ? "destructive" : "warning"}>
              <Pill.Dot />
              {failed
                ? m.web_routes_check_failed({}, { locale })
                : m.web_routes_unavailable({}, { locale })}
            </Pill>
            <RetryButton isFetching={isFetching} onRetry={onRetry} />
          </>
        }
      />
    </UpdatesGroup>
  );
}

/** `current → latest` while a newer build is pending, else the bare version. */
function ProductVersion({ product }: { product: SettingsProductUpdateView }) {
  const locale = useLocale();

  return (
    <SettingValue mono>
      {product.currentVersion}
      {product.latestVersion ? (
        <>
          <span aria-hidden="true" className="text-faint">
            {" → "}
          </span>
          <span className="sr-only">{m.web_routes_to({}, { locale })}</span>
          <span className="text-fg">{product.latestVersion}</span>
        </>
      ) : null}
    </SettingValue>
  );
}

/** Live work reads as one word; percent qualifies it only when something measures it. */
function ProductProgress({ product }: { product: SettingsProductUpdateView }) {
  const locale = useLocale();

  return (
    <span
      aria-atomic="true"
      aria-live="polite"
      className="flex items-center gap-1.5"
      data-phase={product.phase ?? undefined}
      data-testid="settings-page-general-update-progress"
      role="status"
    >
      <Spinner aria-hidden="true" className="size-3.5 text-info" role="presentation" />
      <SettingValue>
        <span className="text-fg">{m.web_routes_updating({}, { locale })}</span>
        {product.percent === null ? null : (
          <>
            <span aria-hidden="true" className="text-faint">
              {" · "}
            </span>
            <span className="tabular-nums">{product.percent}%</span>
          </>
        )}
      </SettingValue>
    </span>
  );
}

function productDescription(product: SettingsProductUpdateView, locale: Locale): ReactNode {
  if (!product.description && !product.recommendation) return undefined;
  return (
    <>
      {product.description}
      {product.recommendation ? (
        <span className="mt-1 flex max-w-full items-center gap-1">
          <code
            className="block w-fit max-w-full font-mono wrap-anywhere whitespace-pre-wrap text-fg"
            data-testid="settings-page-general-update-recommendation"
          >
            {product.recommendation}
          </code>
          <CopyIconButton className="text-subtle" value={product.recommendation} />
          {product.download ? (
            <Button
              nativeButton={false}
              render={
                <a
                  aria-label={m.web_routes_download_update_package(
                    { asset: product.download.asset },
                    { locale }
                  )}
                  data-testid="settings-page-general-update-download"
                  href={product.download.url}
                  rel="noreferrer"
                  target="_blank"
                />
              }
              size="icon-xs"
              variant="ghost"
            >
              <Download aria-hidden="true" className="text-subtle" />
            </Button>
          ) : null}
        </span>
      ) : null}
    </>
  );
}

function ProductUpdateRow({
  product,
  actions,
  canApply,
}: {
  product: SettingsProductUpdateView;
  actions: GeneralUpdateActions;
  canApply: boolean;
}) {
  const locale = useLocale();

  const updating = product.updating || actions.isApplying;
  return (
    <SettingRow
      className="@max-xl/updates:flex-col @max-xl/updates:items-start [&>div:last-child]:max-w-full"
      data-testid="settings-page-general-update-status"
      description={productDescription(product, locale)}
      label="CompozyOS"
      control={
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <ProductVersion product={product} />
          {updating ? (
            <ProductProgress product={product} />
          ) : (
            <Pill form="plain" tone={product.tone}>
              <Pill.Dot />
              {product.statusLabel}
            </Pill>
          )}
          {canApply && !updating ? (
            <Button
              data-testid="settings-page-general-update-apply"
              onClick={actions.apply}
              size="sm"
              type="button"
              variant="primary"
            >
              {product.status === "failed"
                ? m.web_routes_retry_update({}, { locale })
                : m.web_routes_update({}, { locale })}
            </Button>
          ) : null}
          {product.canCancel ? (
            <Button
              data-testid="settings-page-general-update-cancel"
              disabled={actions.isCanceling}
              onClick={actions.cancel}
              size="sm"
              type="button"
              variant="ghost"
            >
              {actions.isCanceling ? <Spinner className="size-3.5" /> : null}
              {m.web_routes_cancel_update({}, { locale })}
            </Button>
          ) : null}
          {product.releaseUrl && product.latestVersion ? (
            <Button
              nativeButton={false}
              render={
                <a
                  aria-label={m.web_routes_open_release_notes({}, { locale })}
                  data-testid="settings-page-general-update-release"
                  href={product.releaseUrl}
                  rel="noreferrer"
                  target="_blank"
                />
              }
              size="sm"
              variant="ghost"
            >
              <ExternalLink aria-hidden="true" className="text-subtle" />
            </Button>
          ) : null}
        </div>
      }
    />
  );
}

function UpdateBlockedRow({ result }: { result: SettingsUpdateApplyResult | null }) {
  const locale = useLocale();

  // A blocked apply is a 200 whose body refuses; it never reads as success.
  if (result?.status !== "blocked") return null;
  return (
    <SettingRow
      data-testid="settings-page-general-update-blocked"
      description={result.message}
      label={m.web_routes_update_channel_busy({}, { locale })}
      control={result.holder ? <UpdateHolderValue holder={result.holder} /> : undefined}
    />
  );
}

function UpdateCancelResultRow({ result }: { result: SettingsUpdateCancelResult | null }) {
  const locale = useLocale();

  if (!result) return null;
  const canceled = result.status === "canceled";
  return (
    <SettingRow
      data-testid="settings-page-general-update-cancel-result"
      description={result.message}
      label={
        canceled
          ? m.web_routes_update_canceled({}, { locale })
          : m.web_routes_cancel_declined({}, { locale })
      }
      control={
        result.holder ? (
          <UpdateHolderValue holder={result.holder} />
        ) : (
          <Pill form="plain" tone={canceled ? "neutral" : "warning"}>
            <Pill.Dot />
            {canceled
              ? m.web_routes_canceled({}, { locale })
              : m.web_routes_declined({}, { locale })}
          </Pill>
        )
      }
    />
  );
}

/**
 * Settings → General → Updates: CompozyOS is one product with one version and one
 * Update button. The daemon still applies the runtime and the desktop app as one
 * durable operation (ADR-006); that split never surfaces here. The section holds
 * no shell awareness — it reads the daemon like any browser client, so it renders
 * identically in the desktop app and in a plain browser.
 */
export function GeneralUpdateSection(props: GeneralUpdateSectionProps) {
  const locale = useLocale();

  const { actions } = props;
  const view = settingsUpdateView(props, locale);
  if (view.kind === "checking") return <UpdateCheckingGroup />;
  if (view.kind !== "snapshot") {
    return (
      <UpdateFailureGroup
        failed={view.kind === "error"}
        isFetching={actions.isChecking}
        message={view.message}
        onRetry={actions.check}
      />
    );
  }

  const refreshError = actions.checkError ?? view.refreshError;
  const checkedAt = view.snapshot.runtime.checked_at;
  const product = settingsProductUpdate(view.snapshot, locale);

  return (
    <UpdatesGroup
      // A failed refresh is one event for the whole section, so it lives once in
      // the header while the row keeps its last known truth.
      description={
        <>
          {checkedAt ? (
            <span>
              {m.web_routes_last_checked({}, { locale })}
              <time dateTime={checkedAt}>{formatAbsoluteTime(checkedAt, locale)}</time>.
            </span>
          ) : (
            <span>{m.web_routes_no_successful_update_check_yet({}, { locale })}</span>
          )}
          {refreshError ? (
            <span>
              {m.web_routes_showing_the_last_known_status_check_failed({}, { locale })}
              {refreshError}
            </span>
          ) : null}
        </>
      }
      action={
        <>
          {refreshError ? (
            <Pill form="plain" tone="destructive">
              <Pill.Dot />
              {m.web_routes_refresh_failed({}, { locale })}
            </Pill>
          ) : null}
          <Button
            disabled={actions.isChecking}
            onClick={actions.check}
            size="sm"
            type="button"
            variant="ghost"
          >
            {actions.isChecking ? (
              <Spinner aria-hidden="true" className="size-3.5" />
            ) : (
              <RefreshCw aria-hidden="true" />
            )}
            {actions.isChecking
              ? m.web_routes_checking_9({}, { locale })
              : m.web_routes_check_for_updates({}, { locale })}
          </Button>
        </>
      }
    >
      <ProductUpdateRow
        actions={actions}
        canApply={!refreshError && product.targets !== null}
        product={
          !checkedAt && product.status === "up-to-date"
            ? { ...product, statusLabel: m.web_routes_not_checked({}, { locale }), tone: "neutral" }
            : product
        }
      />
      <UpdateBlockedRow result={actions.result} />
      <UpdateCancelResultRow result={actions.cancelResult} />
      {actions.error ? (
        <SettingRow
          data-testid="settings-page-general-update-action-error"
          description={<span className="text-destructive">{actions.error}</span>}
          label={m.web_routes_the_update_couldnt_start({}, { locale })}
        />
      ) : null}
      {product.lastError ? (
        <SettingRow
          data-testid="settings-page-general-update-last-error"
          description={<span className="text-destructive">{product.lastError}</span>}
          label={m.web_routes_what_went_wrong({}, { locale })}
        />
      ) : null}
    </UpdatesGroup>
  );
}
