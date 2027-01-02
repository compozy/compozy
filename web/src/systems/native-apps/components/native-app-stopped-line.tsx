import * as m from "@compozy/i18n/messages/desktop_apps";
import { useLocale } from "@compozy/i18n/react";
import { buttonVariants, cn } from "@compozy/ui";
import { Link } from "@tanstack/react-router";

import { useHolderName } from "../hooks/use-holder-name";
import { holderOf } from "../lib/holders";
import type { StoppedNativeAppRun } from "../types";

/** After Stop, the agent uses no app until the person sends a new message to this session. */
export function NativeAppStoppedLine({
  profile,
  run,
  className,
}: {
  profile: string;
  run: StoppedNativeAppRun;
  className?: string;
}) {
  const locale = useLocale();
  const { agent } = useHolderName(profile, holderOf(run));
  return (
    <div
      className={cn("flex flex-wrap items-center gap-x-3 gap-y-2 px-4 py-2.5", className)}
      data-testid={`desktop-apps-stopped-${run.session_id}`}
    >
      <p className="min-w-0 flex-1 basis-56 text-small-body wrap-anywhere text-pretty text-fg">
        {m.desktop_apps_stopped({ agent: agent.label }, { locale })}
      </p>
      <Link
        aria-label={m.desktop_apps_open_session_of({ agent: agent.label }, { locale })}
        className={buttonVariants({ size: "xs", variant: "secondary" })}
        params={{ id: run.session_id }}
        to="/session/$id"
      >
        {m.desktop_apps_open_session({}, { locale })}
      </Link>
    </div>
  );
}
