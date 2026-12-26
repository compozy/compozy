import * as m from "@compozy/i18n/messages/credentials";
import { useLocale } from "@compozy/i18n/react";
import { ConfirmDialog } from "@compozy/ui";
import { useMutation } from "@tanstack/react-query";

import type { SourceChange } from "../lib/source-change";
import { sourceProblemText } from "../lib/source-text";

/** Asks before the connection of this profile goes away with its active access. */
export function DisconnectDialog({
  open,
  onOpenChange,
  disconnect,
}: {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  disconnect: () => Promise<SourceChange>;
}) {
  const locale = useLocale();
  const run = useMutation({
    mutationFn: disconnect,
    onSuccess: change => {
      if (change.kind === "saved") onOpenChange(false);
    },
  });
  const problem = run.data && run.data.kind !== "saved" ? run.data : null;
  return (
    <ConfirmDialog
      cancelLabel={m.credentials_cancel({}, { locale })}
      confirmLabel={m.credentials_disconnect({}, { locale })}
      description={m.credentials_disconnect_description({}, { locale })}
      error={problem ? sourceProblemText(problem, locale) : undefined}
      isPending={run.isPending}
      onConfirm={() => run.mutate()}
      onOpenChange={next => {
        // The answer decides what shows next, so the dialog waits for it.
        if (run.isPending) return;
        run.reset();
        onOpenChange(next);
      }}
      open={open}
      title={m.credentials_disconnect_title({}, { locale })}
    />
  );
}
