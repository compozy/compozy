import { Button, Eyebrow, toast } from "@compozy/ui";
import { Lock } from "@compozy/ui/icons";
import {
  useBrowserLoginRequests,
  useBrowserTabs,
  type BrowserLoginRequest,
} from "@/systems/browser";
import { useProfileReadScopeParams } from "@/systems/profiles";
import { useOpenSessionBrowser } from "../hooks/use-open-session-browser";
import type { SessionBrowserProps } from "./session-browser-actions";

export function SessionBrowserNeedsYouBanner({
  scope,
  sessionId,
  readOnly,
  agentName,
}: SessionBrowserProps & { agentName: string }) {
  const openBrowser = useOpenSessionBrowser(scope);
  const enabled = !useProfileReadScopeParams().all_profiles && Boolean(openBrowser) && !readOnly;
  const { tabs } = useBrowserTabs(scope, enabled);
  const { requests, resolve } = useBrowserLoginRequests(scope, enabled ? tabs : []);
  if (!openBrowser || !enabled) return null;
  const pending = requests.filter(
    request => request.status === "pending" && request.session_id === sessionId
  );
  const settle = (request: BrowserLoginRequest, outcome: "completed" | "canceled") => {
    resolve.mutate(
      { tabId: request.tab_id, requestId: request.request_id, outcome },
      {
        onError: error => toast.error(error.message),
      }
    );
  };
  return pending.map(request => (
    <section
      key={request.request_id}
      aria-label="Browser login request"
      className="space-y-2 rounded-lg bg-surface-2 p-3 text-small-body"
    >
      <Eyebrow className="flex items-center gap-2 text-attn">
        <Lock className="size-4" />
        Needs you
      </Eyebrow>
      <p className="font-medium">
        {agentName} needs you to{" "}
        {/captcha|human verification/i.test(request.reason)
          ? "complete human verification"
          : "sign in"}
      </p>
      <p className="wrap-anywhere text-muted-foreground">{request.url}</p>
      <p className="wrap-anywhere">{request.reason}</p>
      <time dateTime={request.deadline_at} className="text-meta text-muted-foreground">
        Expires at {new Date(request.deadline_at).toLocaleTimeString()}
      </time>
      <div className="flex flex-wrap gap-2">
        <Button type="button" size="sm" onClick={() => openBrowser(request.tab_id)}>
          Open tab
        </Button>
        <Button
          type="button"
          size="sm"
          variant="secondary"
          disabled={resolve.isPending}
          onClick={() => settle(request, "completed")}
        >
          Mark resolved
        </Button>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          disabled={resolve.isPending}
          onClick={() => settle(request, "canceled")}
        >
          Cancel
        </Button>
      </div>
    </section>
  ));
}
