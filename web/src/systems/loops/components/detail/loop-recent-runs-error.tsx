import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { Button, Empty } from "@compozy/ui";
import { AlertCircle } from "@compozy/ui/icons";

/** The read failed and nothing is cached, so the page cannot say whether the Loop has run. */
export function LoopRecentRunsError({ error, onRetry }: { error: Error; onRetry?: () => void }) {
  const locale = useLocale();

  return (
    <Empty
      action={
        onRetry ? (
          <Button onClick={onRetry} size="sm" type="button" variant="neutral">
            {m.loops_try_again({}, { locale })}
          </Button>
        ) : undefined
      }
      className="px-4 py-7"
      data-testid="loop-recent-runs-error"
      description={error.message}
      fill={false}
      icon={AlertCircle}
      size="compact"
      title={m.loops_couldnt_load_recent_runs({}, { locale })}
    />
  );
}
