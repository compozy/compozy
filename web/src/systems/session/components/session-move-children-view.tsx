import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_moves";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { useState } from "react";

import type { MoveChild } from "@/systems/session/lib/session-move-view";

function childAction(child: MoveChild, locale: Locale) {
  switch (child.kind) {
    case "side":
      return m.session_moves_close_side_chat({}, { locale });
    case "subagent":
      return m.session_moves_stop_subagent({}, { locale });
    case "session":
      return child.unverified
        ? m.session_moves_remove_orphaned_session({}, { locale })
        : m.session_moves_stop_session({}, { locale });
  }
}

function ChildLabel({ child }: { child: MoveChild }) {
  const locale = useLocale();

  return (
    <div className="min-w-0 flex-1 text-small-body">
      <p className="truncate" title={child.title}>
        {child.title}
      </p>
      {child.kind === "session" && child.unverified ? (
        <p className="text-muted-foreground">
          {m.session_moves_couldnt_verify_that_this_session_stopped({}, { locale })}
        </p>
      ) : null}
    </div>
  );
}

function ChildListStatus({
  failed,
  fetching,
  empty,
}: {
  failed: boolean;
  fetching: boolean;
  empty: boolean;
}) {
  const locale = useLocale();

  if (failed) {
    return (
      <p role="alert" className="text-small-body text-muted-foreground">
        {m.session_moves_couldnt_load_all_child_sessions_try_again({}, { locale })}
      </p>
    );
  }
  if (fetching || !empty) return null;
  return (
    <p className="text-small-body text-muted-foreground">
      {m.session_moves_check_the_source_computer_for_child_sessions_that({}, { locale })}
    </p>
  );
}

export function SessionMoveChildrenView({
  items,
  fetching,
  failed,
  pending,
  error,
  onClose,
}: {
  items: readonly MoveChild[];
  fetching: boolean;
  failed: boolean;
  pending: boolean;
  error: string | null;
  onClose: (child: MoveChild) => void;
}) {
  const locale = useLocale();

  const [confirming, setConfirming] = useState<string | null>(null);
  return (
    <div className="flex flex-col gap-2">
      {items.map(child => {
        const side = child.kind === "side";
        const key = child.kind + child.id;
        const confirm = confirming === key;
        const confirmation = side
          ? m.session_moves_stop_and_close({}, { locale })
          : child.kind === "session" && child.unverified
            ? m.session_moves_confirm_remove_orphaned_session({}, { locale })
            : m.session_moves_confirm_stop({}, { locale });
        return (
          <div className="flex items-center gap-2" key={key} role="group" aria-label={child.title}>
            <ChildLabel child={child} />
            <Button
              disabled={fetching || pending}
              onClick={() => {
                if (!confirm) {
                  setConfirming(key);
                  return;
                }
                setConfirming(null);
                onClose(child);
              }}
              size="sm"
              type="button"
              variant="outline"
            >
              {confirm ? confirmation : childAction(child, locale)}
            </Button>
          </div>
        );
      })}
      <ChildListStatus failed={failed} fetching={fetching} empty={items.length === 0} />
      {error ? (
        <p role="alert" className="text-small-body text-destructive">
          {error}
        </p>
      ) : null}
    </div>
  );
}
