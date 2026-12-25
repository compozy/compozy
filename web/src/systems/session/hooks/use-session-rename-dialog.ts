import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";

import { sessionRowKeyFor } from "../lib/session-row-ref";
import type { SessionPayload } from "../types";
import { reportActionError } from "./session-lifecycle-helpers";
import type { SessionRenameConfirmation } from "./session-lifecycle-types";
import { useRenameSession } from "./use-session-actions";

/** The rename dialog of a lifecycle host. It stays open until the daemon keeps the new name. */
export function useSessionRenameDialog(
  withComputer: (session: SessionPayload) => SessionPayload & { computerId?: ComputerId }
) {
  const locale = useLocale();
  const rename = useRenameSession();
  const [target, setTarget] = useState<SessionPayload | null>(null);

  /** Dismiss only the rename target whose mutation succeeded. */
  const confirmRename = (name: string) => {
    if (!target || rename.isPending) return;
    const renameKey = sessionRowKeyFor(target);
    rename.mutate(
      { ...withComputer(target), name },
      {
        onError: error => reportActionError("rename", error, locale),
        onSuccess: () => {
          setTarget(current =>
            current && sessionRowKeyFor(current) === renameKey ? null : current
          );
        },
      }
    );
  };

  return {
    pending: rename.isPending,
    pendingKey:
      rename.isPending && rename.variables ? sessionRowKeyFor(rename.variables) : undefined,
    open: setTarget,
    dialog: {
      open: target !== null,
      session: target,
      isRenaming: rename.isPending,
      onOpenChange: open => {
        if (!open && !rename.isPending) setTarget(null);
      },
      onConfirm: confirmRename,
    } satisfies SessionRenameConfirmation,
  };
}
