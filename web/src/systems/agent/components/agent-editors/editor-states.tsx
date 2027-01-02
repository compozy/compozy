import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** What every editor shows around its form: loading, a failed read, and who owns the file. */
import { Info, MonitorUp, TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Empty,
  Skeleton,
  SkeletonRegion,
} from "@compozy/ui";

import type { AgentMovedPlace } from "../../hooks/use-agent-moved-place";
import { fileBlockCopy, type FileBlock } from "../../lib/agent-frontmatter";
import { formatAgentOwner, isAgentReadOnly } from "../../lib/agent-ownership";
import type { AgentPayload } from "../../types";

export function EditorLoading({ label }: { label: string }) {
  return (
    <SkeletonRegion className="flex flex-col gap-6 py-2" label={label}>
      <Skeleton className="h-14 w-72" />
      <Skeleton className="h-96 w-full" />
    </SkeletonRegion>
  );
}

export function EditorLoadError({ title, onRetry }: { title: string; onRetry: () => void }) {
  const locale = useLocale();

  return (
    <Empty
      action={
        <Button onClick={onRetry} type="button" variant="secondary">
          {m.agent_editors_try_again({}, { locale })}
        </Button>
      }
      fill={false}
      icon={TriangleAlert}
      title={title}
    />
  );
}

export function ReadOnlyNotice({ agent }: { agent: AgentPayload }) {
  const locale = useLocale();

  // A move also locks the page, and its own notice says so.
  if (!isAgentReadOnly(agent)) return null;
  return (
    <Alert data-testid="agent-read-only-notice" variant="info">
      <Info aria-hidden="true" className="size-4" />
      <AlertDescription>
        {m.agent_editors_format_agent_owner_owns_this_agent_so_you(
          { format_agent_owner: String(formatAgentOwner(agent, locale)) },
          { locale }
        )}
      </AlertDescription>
    </Alert>
  );
}

/** A move holds the agent of this project, or the agent works on another computer now. */
export function AgentMovedNotice({ place }: { place: AgentMovedPlace }) {
  return (
    <Alert data-testid="agent-moved-notice" variant="info">
      <MonitorUp aria-hidden="true" className="size-4" />
      <AlertTitle>{place.title}</AlertTitle>
      <AlertDescription>{place.body}</AlertDescription>
    </Alert>
  );
}

export function FileBlockNotice({ block }: { block: FileBlock }) {
  const locale = useLocale();

  return (
    <Alert variant="info">
      <Info aria-hidden="true" className="size-4" />
      <AlertDescription>{fileBlockCopy(block, locale)}</AlertDescription>
    </Alert>
  );
}
