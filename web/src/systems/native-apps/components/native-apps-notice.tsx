import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertActions, AlertDescription, AlertTitle, buttonVariants } from "@compozy/ui";
import { Download, Monitor, TriangleAlert } from "@compozy/ui/icons";
import { Link } from "@tanstack/react-router";

import type { NativeAppNotice } from "../lib/readiness";

/** Why no agent can use an app now, and what the person does next. */
export function NativeAppsNotice({ notice }: { notice: NativeAppNotice | null }) {
  const locale = useLocale();
  switch (notice) {
    case "app_required":
      return (
        <Alert role="note" variant="neutral">
          <Monitor aria-hidden="true" className="size-4" />
          <AlertTitle>{m.desktop_apps_app_required({}, { locale })}</AlertTitle>
          <AlertDescription>{m.desktop_apps_app_required_hint({}, { locale })}</AlertDescription>
        </Alert>
      );
    case "update_required":
      return (
        <Alert role="note" variant="neutral">
          <Download aria-hidden="true" className="size-4" />
          <AlertTitle>{m.desktop_apps_update_required({}, { locale })}</AlertTitle>
          <AlertDescription>{m.desktop_apps_update_required_hint({}, { locale })}</AlertDescription>
          <AlertActions>
            <Link
              className={buttonVariants({ size: "xs", variant: "secondary" })}
              to="/settings/general"
            >
              {m.desktop_apps_update_open({}, { locale })}
            </Link>
          </AlertActions>
        </Alert>
      );
    case "remote_session":
      return (
        <Alert role="note" variant="neutral">
          <Monitor aria-hidden="true" className="size-4" />
          <AlertTitle>{m.desktop_apps_remote_session({}, { locale })}</AlertTitle>
          <AlertDescription>{m.desktop_apps_remote_session_hint({}, { locale })}</AlertDescription>
        </Alert>
      );
    case "unsupported":
    case "unsupported_linux":
      return (
        <Alert role="note" variant="neutral">
          <Monitor aria-hidden="true" className="size-4" />
          <AlertTitle>{m.desktop_apps_unsupported({}, { locale })}</AlertTitle>
          <AlertDescription>
            {notice === "unsupported_linux"
              ? m.desktop_apps_unsupported_linux_hint({}, { locale })
              : m.desktop_apps_unsupported_hint({}, { locale })}
          </AlertDescription>
        </Alert>
      );
    case "driver_stopped":
      return (
        <Alert variant="warning">
          <TriangleAlert aria-hidden="true" className="size-4" />
          <AlertTitle>{m.desktop_apps_driver_stopped({}, { locale })}</AlertTitle>
          <AlertDescription>{m.desktop_apps_driver_stopped_hint({}, { locale })}</AlertDescription>
        </Alert>
      );
    case null:
      return null;
  }
}
