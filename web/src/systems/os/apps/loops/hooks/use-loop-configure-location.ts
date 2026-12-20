import * as m from "@compozy/i18n/messages/shell_apps";
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";

import { useTopbarSlot } from "@compozy/ui";
import { useLoop, useLoopConfig } from "@/systems/loops";
import { useCurrentWindowLiveDataEnabled } from "../../../hooks/use-window-live-data-enabled";
import { useLoopWindowScope } from "./use-loop-window-scope";

export function useLoopConfigureLocation(name: string) {
  const locale = useLocale();
  const navigate = useNavigate();
  const { scope, workspaceId, search } = useLoopWindowScope();
  const liveDataEnabled = useCurrentWindowLiveDataEnabled();
  const queryEnabled = workspaceId !== "" && liveDataEnabled;
  const loopQuery = useLoop(workspaceId, name, queryEnabled);
  const configQuery = useLoopConfig(workspaceId, name, queryEnabled);
  const openLoops = () => void navigate({ to: "/loops" });
  const close = () => void navigate({ to: "/loops/$name", params: { name }, search });

  useTopbarSlot({
    onBack: close,
    crumbs: [
      { id: "loops", label: m.shell_apps_loops({}, { locale }), onSelect: openLoops },
      { id: "loop", label: name, onSelect: close },
    ],
    crumb: m.shell_apps_configure({}, { locale }),
  });

  return {
    close,
    configQuery,
    loopQuery,
    openEditor: () => void navigate({ to: "/loops/$name/editor", params: { name }, search }),
    scope,
    workspaceId,
  };
}
