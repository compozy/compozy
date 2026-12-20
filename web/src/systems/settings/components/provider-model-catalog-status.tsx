import * as m from "@compozy/i18n/messages/settings_providers";
import { useLocale } from "@compozy/i18n/react";
import { RefreshCw } from "@compozy/ui/icons";

import {
  Button,
  Empty,
  Item,
  ItemActions,
  ItemContent,
  ItemGroup,
  ItemTitle,
  Pill,
  Skeleton,
  SkeletonRegion,
  SkeletonText,
  Spinner,
  Time,
} from "@compozy/ui";

import {
  modelRefreshStateTone,
  modelSourceFailureMessage,
  modelRefreshErrorMessage,
  type ProviderModelSourceStatus,
  useProviderModelStatus,
  useRefreshProviderModels,
} from "@/systems/model-catalog";

const SOURCE_ITEM_CLASS = "items-start gap-x-3 gap-y-1.5 rounded-none border-0 p-0";
const SOURCE_CONTENT_CLASS = "min-w-0 grow basis-40 gap-1";
const SOURCE_ACTIONS_CLASS = "max-w-full flex-wrap items-center gap-1.5";
const SKELETON_SOURCES = ["first", "second"] as const;

interface ProviderModelCatalogStatusProps {
  providerId: string;
  testId: string;
  /**
   * When false the hook is skipped; the component still renders a placeholder so
   * callers can show "the binary is missing, nothing to refresh" without rolling
   * their own surface.
   */
  enabled?: boolean;
  variant?: "catalog" | "inspector";
}

export function ProviderModelCatalogStatus({
  providerId,
  testId,
  enabled = true,
  variant = "catalog",
}: ProviderModelCatalogStatusProps) {
  const locale = useLocale();

  const inspecting = variant === "inspector";
  const statusQuery = useProviderModelStatus({ providerId, enabled });
  const refreshMutation = useRefreshProviderModels();

  if (!enabled) {
    return (
      <p className="text-form-hint text-subtle" data-testid={`${testId}-disabled`}>
        {m.settings_providers_the_model_list_updates_once_the_app_is({}, { locale })}
      </p>
    );
  }

  if (statusQuery.isLoading) {
    return <CatalogLoading inspecting={inspecting} testId={testId} />;
  }

  const sources = statusQuery.data?.sources ?? [];
  const refreshError = modelRefreshErrorMessage(refreshMutation.error, sources, locale);
  const queryError = errorMessage(statusQuery.error);

  const refreshing = refreshMutation.isPending || statusQuery.isFetching;
  const refreshLabel = inspecting
    ? m.settings_providers_refresh_model_list({}, { locale })
    : m.settings_providers_refresh_catalog({}, { locale });

  const handleRefresh = () => {
    refreshMutation.mutate({ providerId, force: true });
  };

  return (
    <div className="flex flex-col gap-3" data-testid={testId}>
      {queryError ? (
        <p
          role="alert"
          className="text-form-hint wrap-anywhere text-destructive"
          data-testid={`${testId}-error`}
        >
          {queryError}
        </p>
      ) : null}
      <CatalogSources
        sources={sources}
        inspecting={inspecting}
        testId={testId}
        hasError={Boolean(queryError)}
      />
      {refreshError ? (
        <p
          role="alert"
          className="text-form-hint wrap-anywhere text-destructive"
          data-testid={`${testId}-refresh-error`}
        >
          {refreshError}
        </p>
      ) : null}
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="w-fit"
        onClick={handleRefresh}
        aria-busy={refreshing}
        disabled={refreshing}
        data-testid={`${testId}-refresh`}
      >
        {refreshing ? (
          <Spinner aria-hidden="true" className="size-3.5" />
        ) : (
          <RefreshCw aria-hidden="true" />
        )}
        {refreshing ? m.settings_providers_refreshing({}, { locale }) : refreshLabel}
      </Button>
    </div>
  );
}

interface CatalogViewProps {
  inspecting: boolean;
  testId: string;
}

function CatalogLoading({ inspecting, testId }: CatalogViewProps) {
  const locale = useLocale();

  return (
    <SkeletonRegion
      className="flex flex-col gap-3"
      data-testid={`${testId}-loading`}
      label={
        inspecting
          ? m.settings_providers_loading_model_list({}, { locale })
          : m.settings_providers_loading_catalog_status({}, { locale })
      }
    >
      <div className="flex flex-col gap-1.5">
        {SKELETON_SOURCES.map(source => (
          <Item aria-hidden="true" className={SOURCE_ITEM_CLASS} key={source} size="xs">
            <ItemContent className={SOURCE_CONTENT_CLASS}>
              <ItemTitle className="text-small-body text-fg">
                <SkeletonText className="w-40 max-w-full" />
              </ItemTitle>
              <SkeletonText className="w-28 max-w-full text-form-hint" />
            </ItemContent>
            <ItemActions className={SOURCE_ACTIONS_CLASS}>
              <Skeleton className="h-pill-sm w-16 rounded-pill" />
              <SkeletonText className="w-16 text-form-hint" />
            </ItemActions>
          </Item>
        ))}
      </div>
      <Skeleton className="h-button-sm w-32 rounded-pill" />
    </SkeletonRegion>
  );
}

function CatalogSources({
  sources,
  inspecting,
  testId,
  hasError,
}: CatalogViewProps & { sources: readonly ProviderModelSourceStatus[]; hasError: boolean }) {
  const locale = useLocale();

  if (sources.length === 0) {
    if (hasError) return null;
    return inspecting ? (
      <Empty
        data-testid={`${testId}-empty`}
        fill={false}
        size="compact"
        title={m.settings_providers_no_model_list_yet({}, { locale })}
      />
    ) : (
      <p className="text-form-hint text-subtle" data-testid={`${testId}-empty`}>
        {m.settings_providers_no_catalog_sources_reporting_yet({}, { locale })}
      </p>
    );
  }

  return (
    <ItemGroup
      className="[&>li+li]:border-t [&>li+li]:border-line-soft [&>li+li]:pt-2"
      data-testid={`${testId}-list`}
    >
      {sources.map(source => (
        <CatalogSourceRow
          key={source.source_id}
          source={source}
          inspecting={inspecting}
          testId={`${testId}-source-${source.source_id}`}
        />
      ))}
    </ItemGroup>
  );
}

function CatalogSourceRow({
  source,
  inspecting,
  testId,
}: CatalogViewProps & { source: ProviderModelSourceStatus }) {
  const locale = useLocale();

  const failure = modelSourceFailureMessage(source, locale);
  const lastSuccess = source.last_success?.trim();
  const timestamp = lastSuccess || source.last_refresh?.trim();

  return (
    <Item className={SOURCE_ITEM_CLASS} size="xs" data-testid={testId}>
      <ItemContent className={SOURCE_CONTENT_CLASS}>
        <ItemTitle className="line-clamp-none max-w-full font-mono text-mono-id wrap-anywhere text-fg">
          {source.source_id}
        </ItemTitle>
        {timestamp ? (
          <span className="flex flex-wrap items-center gap-1 text-form-hint text-muted-foreground">
            {lastSuccess
              ? m.settings_providers_updated({}, { locale })
              : m.settings_providers_last_attempt({}, { locale })}
            <Time iso={timestamp} mode="relative" />
          </span>
        ) : null}
      </ItemContent>
      <ItemActions className={SOURCE_ACTIONS_CLASS}>
        <span
          className="text-form-hint whitespace-nowrap text-muted-foreground tabular-nums"
          data-testid={`${testId}-rows`}
        >
          {inspecting
            ? (source.row_count === 1
                ? m.settings_providers_models_one
                : m.settings_providers_models_many)(
                { count: source.row_count.toLocaleString(locale) },
                { locale }
              )
            : (source.row_count === 1
                ? m.settings_providers_rows_one
                : m.settings_providers_rows_many)(
                { count: source.row_count.toLocaleString(locale) },
                { locale }
              )}
        </span>
        <CatalogSourceCues source={source} inspecting={inspecting} />
      </ItemActions>
      {failure ? (
        <p className="basis-full text-form-hint leading-normal wrap-anywhere text-fg">{failure}</p>
      ) : null}
    </Item>
  );
}

const refreshLabel = new Map([
  ["idle", m.settings_providers_refresh_state_idle],
  ["refreshing", m.settings_providers_refresh_state_refreshing],
  ["succeeded", m.settings_providers_refresh_state_succeeded],
  ["failed", m.settings_providers_refresh_state_failed],
  ["ready", m.settings_providers_refresh_state_ready],
]);
function CatalogSourceCues({
  source,
  inspecting,
}: {
  source: ProviderModelSourceStatus;
  inspecting: boolean;
}) {
  const locale = useLocale();

  const needsAuth = source.failure_reason === "auth_required";
  const state = source.refresh_state;
  const staleLabel = inspecting
    ? m.settings_providers_out_of_date({}, { locale })
    : m.settings_providers_refresh_state_stale({}, { locale });
  return (
    <>
      <Pill tone={needsAuth || state === "stale" ? "warning" : modelRefreshStateTone(state)}>
        {needsAuth
          ? m.settings_providers_sign_in_9({}, { locale })
          : state === "stale"
            ? staleLabel
            : (refreshLabel.get(state)?.({}, { locale }) ?? state)}
      </Pill>
      {source.stale && (state !== "stale" || needsAuth) ? (
        <Pill tone="warning">{staleLabel}</Pill>
      ) : null}
    </>
  );
}

function errorMessage(error: unknown): string | null {
  if (error instanceof Error && error.message.trim().length > 0) {
    return error.message;
  }
  return null;
}
