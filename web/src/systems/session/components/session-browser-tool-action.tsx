import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
import { Button } from "@compozy/ui";
import { Globe } from "@compozy/ui/icons";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useOpenSessionBrowser } from "../hooks/use-open-session-browser";
import { useSessionRuntimeRenderContext } from "../hooks/use-session-runtime-render-context";

export function SessionBrowserToolAction({ tabId }: { tabId: string }) {
  const locale = useLocale();

  const runtime = useSessionRuntimeRenderContext();
  const open = useOpenSessionBrowser({
    workspaceId: runtime?.workspaceId ?? "",
    computerId: useCurrentComputerId(),
  });
  return open ? (
    <Button type="button" size="sm" variant="ghost" onClick={() => open(tabId)}>
      <Globe />
      {m.session_work_open_in_browser({}, { locale })}
    </Button>
  ) : null;
}
