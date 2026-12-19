import { Button } from "@compozy/ui";
import { Globe } from "@compozy/ui/icons";
import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { useOpenSessionBrowser } from "../hooks/use-open-session-browser";
import { useSessionRuntimeRenderContext } from "../hooks/use-session-runtime-render-context";

export function SessionBrowserToolAction({ tabId }: { tabId: string }) {
  const runtime = useSessionRuntimeRenderContext();
  const open = useOpenSessionBrowser({
    workspaceId: runtime?.workspaceId ?? "",
    computerId: useCurrentComputerId(),
  });
  return open ? (
    <Button type="button" size="sm" variant="ghost" onClick={() => open(tabId)}>
      <Globe />
      Open in Browser
    </Button>
  ) : null;
}
