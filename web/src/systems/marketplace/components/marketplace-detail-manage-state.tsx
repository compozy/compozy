import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle, SlidersHorizontal } from "@compozy/ui/icons";

import { Button, PropertyRowSkeleton, SkeletonRegion } from "@compozy/ui";

import { MarketplaceDetailRailCard } from "./marketplace-detail-shell";

interface MarketplaceDetailManageFallbackBodyProps {
  error?: Error | null;
  errorMessage: string;
  isLoading?: boolean;
  loadingMessage: string;
  onRetry: () => void;
  testId: string;
}

/**
 * Shared Manage loading/error body while the installed record is unavailable. Loading holds the
 * card's three property rows (Enabled, trust, placement); a failure names itself and offers retry.
 */
function MarketplaceDetailManageFallbackBody({
  error,
  errorMessage,
  isLoading = false,
  loadingMessage,
  onRetry,
  testId,
}: MarketplaceDetailManageFallbackBodyProps) {
  const locale = useLocale();

  if (isLoading) {
    return (
      <SkeletonRegion className="px-3.5" data-testid={testId} label={loadingMessage}>
        <PropertyRowSkeleton count={3} />
      </SkeletonRegion>
    );
  }
  return (
    <div className="flex flex-col gap-2 px-3.5 py-1.5" data-testid={testId} role="alert">
      <div className="flex items-center gap-2 text-small-body font-medium text-fg">
        <AlertCircle aria-hidden="true" className="size-3.5 text-destructive" />
        {errorMessage}
      </div>
      {error?.message ? (
        <p className="text-form-hint text-muted-foreground">{error.message}</p>
      ) : null}
      <div className="pb-1">
        <Button onClick={onRetry} size="sm" type="button" variant="secondary">
          {m.marketplace_retry_management({}, { locale })}
        </Button>
      </div>
    </div>
  );
}

interface MarketplaceDetailManageFallbackCardProps {
  error?: Error | null;
  isLoading?: boolean;
  label: string;
  onRetry: () => void;
  testId: string;
}

/** Rail Manage card body while the installed record is loading or failed to load. */
function MarketplaceDetailManageFallbackCard({
  error,
  isLoading = false,
  label,
  onRetry,
  testId,
}: MarketplaceDetailManageFallbackCardProps) {
  const locale = useLocale();

  return (
    <MarketplaceDetailRailCard
      icon={SlidersHorizontal}
      title={m.marketplace_manage({}, { locale })}
    >
      <MarketplaceDetailManageFallbackBody
        error={error}
        errorMessage={m.marketplace_label_management_could_not_be_loaded({ label }, { locale })}
        isLoading={isLoading}
        loadingMessage={m.marketplace_loading_label_management({ label }, { locale })}
        onRetry={onRetry}
        testId={testId}
      />
    </MarketplaceDetailRailCard>
  );
}

export { MarketplaceDetailManageFallbackBody, MarketplaceDetailManageFallbackCard };
export type { MarketplaceDetailManageFallbackBodyProps, MarketplaceDetailManageFallbackCardProps };
