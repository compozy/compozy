import * as m from "@compozy/i18n/messages/shell_core";
import { useLocale } from "@compozy/i18n/react";
import { ActionResultBanner, Button } from "@compozy/ui";
import { X } from "@compozy/ui/icons";
import { useNavigate } from "@tanstack/react-router";
import { isSingular } from "@/lib/plural";
import { GateGraceBanner } from "@/systems/account";
import {
  RestartDialogHost,
  RuntimeRestartNoticeHost,
  ScheduledRestartNoticeHost,
} from "@/systems/settings";
import { useProjectApprovalNotice } from "../hooks/use-project-approval-notice";
import { AgentReachNotice, OsUpgradeNotice } from "./os-upgrade-notice";

export function DesktopNotices() {
  const locale = useLocale();
  const navigate = useNavigate();
  const notice = useProjectApprovalNotice();
  const values = notice && {
    project: notice.project,
    count: notice.count.toLocaleString(locale),
  };
  return (
    <>
      <GateGraceBanner />
      <OsUpgradeNotice />
      <AgentReachNotice onReview={() => void navigate({ to: "/agents" })} />
      {notice && values ? (
        <ActionResultBanner
          className="items-center"
          data-testid="project-approval-notice"
          title={
            isSingular(notice.count, locale)
              ? m.shell_core_project_waiting_one(values, { locale })
              : m.shell_core_project_waiting_other(values, { locale })
          }
          actions={
            <>
              <Button
                variant="neutral"
                size="sm"
                onClick={() => void navigate({ to: "/settings/general" })}
              >
                {m.shell_core_review_changes({}, { locale })}
              </Button>
              <Button
                variant="quiet"
                size="icon-sm"
                aria-label={m.shell_core_dismiss_approvals({}, { locale })}
                onClick={notice.dismiss}
              >
                <X aria-hidden="true" />
              </Button>
            </>
          }
        />
      ) : null}
      <RuntimeRestartNoticeHost />
      <ScheduledRestartNoticeHost />
      <RestartDialogHost />
    </>
  );
}
