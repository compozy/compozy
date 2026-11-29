import { GateGraceBanner } from "@/systems/account";
import { RuntimeRestartNoticeHost } from "@/systems/settings";

import { OsUpgradeNotice } from "./os-upgrade-notice";

export function DesktopNotices() {
  return (
    <>
      <GateGraceBanner />
      <OsUpgradeNotice />
      <RuntimeRestartNoticeHost />
    </>
  );
}
