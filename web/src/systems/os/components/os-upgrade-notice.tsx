import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { ActionResultBanner, Button, ConfirmDialog } from "@compozy/ui";
import { RefreshCw, X } from "@compozy/ui/icons";

import { useMigrationNotice } from "@/systems/computers";

import { useOsUpgradeNotice, type UpgradeNoticeState } from "../hooks/use-os-upgrade-notice";

const NOTICE_FRAME = "border-b border-line bg-canvas px-3 py-2";

/**
 * S10: the notice of a failed move to tabs, with Retry, and, once the layout changed after the
 * failure, a confirmed "Replace current layout". A successful move is announced in the bell.
 */
export function OsUpgradeNoticeView({
  state,
  confirmingReplace = false,
  onDismiss,
  onRetry,
  onRequestReplace,
  onCancelReplace,
  onConfirmReplace,
}: {
  state: UpgradeNoticeState;
  confirmingReplace?: boolean;
  onDismiss: () => void;
  onRetry: () => void;
  onRequestReplace: () => void;
  onCancelReplace: () => void;
  onConfirmReplace: () => void;
}) {
  const locale = useLocale();
  const dismiss = (
    <Button
      aria-label={m.shell_dismiss({}, { locale })}
      onClick={onDismiss}
      size="icon-sm"
      variant="quiet"
    >
      <X aria-hidden="true" className="size-3.75" />
    </Button>
  );
  if (state === "layout-changed") {
    return (
      <div className={NOTICE_FRAME} data-slot="os-upgrade-notice" data-state={state}>
        <ActionResultBanner
          actions={
            <>
              <Button onClick={onRequestReplace} size="sm" variant="neutral">
                {m.shell_replace_current_layout({}, { locale })}
              </Button>
              {dismiss}
            </>
          }
          description={m.shell_your_previous_layout_is_saved_and_nothing_was({}, { locale })}
          title={m.shell_we_could_not_move_your_layout_to_tabs({}, { locale })}
          tone="warning"
        />
        <ConfirmDialog
          cancelLabel={m.shell_cancel({}, { locale })}
          confirmLabel={m.shell_replace_layout({}, { locale })}
          description={m.shell_the_tabs_and_windows_you_opened_since_the({}, { locale })}
          onConfirm={onConfirmReplace}
          onOpenChange={open => {
            if (!open) onCancelReplace();
          }}
          open={confirmingReplace}
          title={m.shell_replace_current_layout_2({}, { locale })}
          tone="destructive"
        />
      </div>
    );
  }
  const retrying = state === "retrying";
  return (
    <div className={NOTICE_FRAME} data-slot="os-upgrade-notice" data-state={state}>
      <ActionResultBanner
        actions={
          <>
            <Button disabled={retrying} onClick={onRetry} size="sm" variant="neutral">
              <RefreshCw
                aria-hidden="true"
                className={retrying ? "app-motion-safe:animate-spin" : undefined}
              />
              {retrying ? m.shell_retrying({}, { locale }) : m.shell_retry({}, { locale })}
            </Button>
            {dismiss}
          </>
        }
        description={m.shell_your_previous_layout_is_saved_and_nothing_was_2({}, { locale })}
        title={m.shell_we_could_not_move_your_layout_to_tabs({}, { locale })}
        tone="warning"
      />
    </div>
  );
}

/** The key of the notice that the daemon records when an upgrade finds an agent at Full access. */
const AGENT_REACH_NOTICE = "agent_reach";

/** The wider reach of Full access, one time after the upgrade. Review also dismisses it. */
export function AgentReachNotice({ onReview }: { onReview: () => void }) {
  const locale = useLocale();
  const { notice, dismiss, dismissing } = useMigrationNotice(AGENT_REACH_NOTICE);
  if (notice === null || dismissing) return null;
  return (
    <div className={NOTICE_FRAME} data-slot="agent-reach-notice">
      <ActionResultBanner
        actions={
          <>
            <Button
              onClick={() => {
                dismiss();
                onReview();
              }}
              size="sm"
              variant="neutral"
            >
              {m.shell_agent_reach_review({}, { locale })}
            </Button>
            <Button
              aria-label={m.shell_dismiss({}, { locale })}
              onClick={dismiss}
              size="icon-sm"
              variant="quiet"
            >
              <X aria-hidden="true" className="size-3.75" />
            </Button>
          </>
        }
        description={m.shell_agent_reach_description({}, { locale })}
        title={m.shell_agent_reach_title({}, { locale })}
        tone="info"
      />
    </div>
  );
}

/** The notice between the tab bar and the content, while a failed migration asks for it. */
export function OsUpgradeNotice() {
  const notice = useOsUpgradeNotice();
  if (notice === null) return null;
  return (
    <OsUpgradeNoticeView
      state={notice.state}
      confirmingReplace={notice.confirmingReplace}
      onDismiss={notice.dismiss}
      onRetry={notice.retry}
      onRequestReplace={notice.requestReplace}
      onCancelReplace={notice.cancelReplace}
      onConfirmReplace={notice.confirmReplace}
    />
  );
}
