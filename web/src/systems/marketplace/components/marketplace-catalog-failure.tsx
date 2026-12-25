import * as m from "@compozy/i18n/messages/marketplace";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle } from "@compozy/ui/icons";

import { Button, Empty } from "@compozy/ui";

interface MarketplaceCatalogFailureProps {
  error: Error;
  onRetry: () => void;
  testId: string;
  retryTestId?: string;
  /** The daemon answered and reported its sources unreachable, rather than the read failing. */
  unreachable: boolean;
}

/**
 * A catalog read with nothing to show. Only the daemon's own source report means the marketplace
 * is unreachable; a failed request (a 5xx, a bad response, no daemon) is a load failure, so the
 * title never blames sources that may be fine.
 */
function MarketplaceCatalogFailure({
  error,
  onRetry,
  retryTestId,
  testId,
  unreachable,
}: MarketplaceCatalogFailureProps) {
  const locale = useLocale();

  return (
    <Empty
      action={
        <Button
          data-testid={retryTestId}
          onClick={onRetry}
          size="sm"
          type="button"
          variant="secondary"
        >
          {m.marketplace_retry({}, { locale })}
        </Button>
      }
      cause={error.message}
      data-testid={testId}
      description={
        unreachable
          ? m.marketplace_no_sources_responded_retry_or_come_back_in({}, { locale })
          : m.marketplace_something_went_wrong_while_loading_the_catalog_retry({}, { locale })
      }
      framed
      icon={AlertCircle}
      title={
        unreachable
          ? m.marketplace_the_marketplace_is_unreachable({}, { locale })
          : m.marketplace_couldnt_load_the_marketplace({}, { locale })
      }
      titleAs="h2"
    />
  );
}

export { MarketplaceCatalogFailure };
