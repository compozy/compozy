import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
import { Button, Icon } from "@compozy/ui";
import { TriangleAlert } from "@compozy/ui/icons";

export function GroupNote({ children }: { children: React.ReactNode }) {
  return (
    <div className="flex min-h-6 items-center gap-2 px-3 py-1 text-micro text-subtle">
      {children}
    </div>
  );
}

export function GroupLoadFailure({
  retryTestId,
  onRetry,
}: {
  retryTestId: string;
  onRetry: () => void;
}) {
  const locale = useLocale();

  return (
    <GroupNote>
      <div className="flex w-full min-w-0 flex-wrap items-center justify-between gap-2">
        <span className="flex items-center gap-2">
          <Icon as={TriangleAlert} size="sm" className="text-warning" />
          {m.session_sidebar_couldnt_load_sessions({}, { locale })}
        </span>
        <Button variant="ghost" size="sm" data-testid={retryTestId} onClick={onRetry}>
          {m.session_sidebar_retry({}, { locale })}
        </Button>
      </div>
    </GroupNote>
  );
}
