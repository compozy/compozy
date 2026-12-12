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
  const inspecting = variant === "inspector";
  const statusQuery = useProviderModelStatus({ providerId, enabled });
  const refreshMutation = useRefreshProviderModels();

  if (!enabled) {
    return (
      <p className="text-form-hint text-subtle" data-testid={`${testId}-disabled`}>
        The model list updates once the app is installed.
      </p>
    );
  }

  if (statusQuery.isLoading) {
    return <CatalogLoading inspecting={inspecting} testId={testId} />;
  }

  const sources = statusQuery.data?.sources ?? [];
  const refreshError = modelRefreshErrorMessage(refreshMutation.error, sources);
  const queryError = errorMessage(statusQuery.error);

  const refreshing = refreshMutation.isPending || statusQuery.isFetching;
  const refreshLabel = inspecting ? "Refresh model list" : "Refresh catalog";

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
        {refreshing ? "Refreshing…" : refreshLabel}
      </Button>
    </div>
  );
}

interface CatalogViewProps {
  inspecting: boolean;
  testId: string;
}

function CatalogLoading({ inspecting, testId }: CatalogViewProps) {
  return (
    <SkeletonRegion
      className="flex flex-col gap-3"
      data-testid={`${testId}-loading`}
      label={inspecting ? "Loading model list" : "Loading catalog status"}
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
  if (sources.length === 0) {
    if (hasError) return null;
    return inspecting ? (
      <Empty
        data-testid={`${testId}-empty`}
        fill={false}
        size="compact"
        title="No model list yet"
      />
    ) : (
      <p className="text-form-hint text-subtle" data-testid={`${testId}-empty`}>
        No catalog sources reporting yet.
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
  const failure = modelSourceFailureMessage(source);
  const lastSuccess = source.last_success?.trim();
  const timestamp = lastSuccess || source.last_refresh?.trim();
  const noun = inspecting ? "model" : "row";

  return (
    <Item className={SOURCE_ITEM_CLASS} size="xs" data-testid={testId}>
      <ItemContent className={SOURCE_CONTENT_CLASS}>
        <ItemTitle className="line-clamp-none max-w-full font-mono text-mono-id wrap-anywhere text-fg">
          {source.source_id}
        </ItemTitle>
        {timestamp ? (
          <span className="flex flex-wrap items-center gap-1 text-form-hint text-muted-foreground">
            {lastSuccess ? "Updated" : "Last attempt"}
            <Time iso={timestamp} mode="relative" />
          </span>
        ) : null}
      </ItemContent>
      <ItemActions className={SOURCE_ACTIONS_CLASS}>
        <span
          className="text-form-hint whitespace-nowrap text-muted-foreground tabular-nums"
          data-testid={`${testId}-rows`}
        >
          {source.row_count} {noun}
          {source.row_count === 1 ? "" : "s"}
        </span>
        <CatalogSourceCues source={source} inspecting={inspecting} />
      </ItemActions>
      {failure ? (
        <p className="basis-full text-form-hint leading-normal wrap-anywhere text-fg">{failure}</p>
      ) : null}
    </Item>
  );
}

function CatalogSourceCues({
  source,
  inspecting,
}: {
  source: ProviderModelSourceStatus;
  inspecting: boolean;
}) {
  const needsAuth = source.failure_reason === "auth_required";
  const state = source.refresh_state;
  const staleLabel = inspecting ? "Out of date" : "stale";
  return (
    <>
      <Pill tone={needsAuth || state === "stale" ? "warning" : modelRefreshStateTone(state)}>
        {needsAuth ? "Sign in" : state === "stale" ? staleLabel : state}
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
