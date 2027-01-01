/** Step 1: the agents of other apps that are on this computer. */
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import {
  Alert,
  AlertAction,
  AlertTitle,
  Button,
  Empty,
  Panel,
  Skeleton,
  SkeletonRegion,
  Spinner,
} from "@compozy/ui";
import { Bot, ChevronRight, CircleAlert } from "@compozy/ui/icons";

import type { AgentImportModel } from "../../hooks/use-agent-import";
import { importProductName } from "../../lib/agent-import";
import type { AgentImportSource } from "../../types";
import { ImportIssue } from "./import-issue";

const PLACEHOLDERS = ["a", "b", "c"] as const;

function SourcesLoading() {
  const locale = useLocale();
  return (
    <SkeletonRegion label={m.agent_import_looking({}, { locale })}>
      {PLACEHOLDERS.map(row => (
        <div className="flex flex-col gap-2 border-b border-line-soft px-4 py-3" key={row}>
          <Skeleton className="h-3.5 w-2/5" />
          <Skeleton className="h-3 w-1/5" />
        </div>
      ))}
    </SkeletonRegion>
  );
}

function LookAgain({ model }: { model: AgentImportModel }) {
  const locale = useLocale();
  return (
    <Button
      disabled={model.sources.reading}
      onClick={model.sources.retry}
      size="sm"
      type="button"
      variant="secondary"
    >
      {m.agent_import_look_again({}, { locale })}
    </Button>
  );
}

/** An open app locks its data, so its agents cannot be listed until the person closes it. */
function UnreadableProducts({ model }: { model: AgentImportModel }) {
  const locale = useLocale();
  return model.sources.data?.unreadable.map(product => (
    <Alert key={product} variant="warning">
      <CircleAlert aria-hidden="true" />
      <AlertTitle>
        {m.agent_import_close_product({ product: importProductName(product) }, { locale })}
      </AlertTitle>
      <AlertAction>
        <LookAgain model={model} />
      </AlertAction>
    </Alert>
  ));
}

function SourceRow({ model, source }: { model: AgentImportModel; source: AgentImportSource }) {
  const planning = model.planningId === source.id;
  return (
    <li>
      <button
        aria-busy={planning}
        className="flex w-full min-w-0 items-center gap-3 px-4 py-3 text-start transition-colors duration-base hover:bg-surface-2 focus-visible:shadow-focus-inset focus-visible:outline-none disabled:opacity-60"
        disabled={model.planningId !== null}
        onClick={() => model.preview(source.id)}
        type="button"
      >
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          <span className="text-body font-medium wrap-anywhere text-fg-strong">{source.name}</span>
          <span className="text-small-body text-muted-foreground">
            {importProductName(source.product)}
          </span>
        </span>
        {planning ? (
          <Spinner aria-hidden="true" className="size-4 shrink-0" />
        ) : (
          <ChevronRight aria-hidden="true" className="size-4 shrink-0 text-faint" />
        )}
      </button>
    </li>
  );
}

function SourcesFound({ model }: { model: AgentImportModel }) {
  const locale = useLocale();
  const { data } = model.sources;
  if (!data) return null;
  if (data.sources.length === 0) {
    return data.unreadable.length > 0 ? null : (
      <Empty
        action={<LookAgain model={model} />}
        description={m.agent_import_none_help({}, { locale })}
        icon={Bot}
        title={m.agent_import_none({ computer: data.computer }, { locale })}
      />
    );
  }
  return (
    <Panel bodyClassName="p-0" className="overflow-hidden">
      <ul
        aria-label={m.agent_import_found({ computer: data.computer }, { locale })}
        className="divide-y divide-line-soft"
      >
        {data.sources.map(source => (
          <SourceRow key={source.id} model={model} source={source} />
        ))}
      </ul>
    </Panel>
  );
}

export function ImportSources({ model }: { model: AgentImportModel }) {
  const locale = useLocale();
  const asked = model.sources.data?.sources.find(source => source.id === model.planSourceId);
  if (model.sources.loading) return <SourcesLoading />;
  return (
    <>
      {model.sources.failed ? (
        <Alert variant="destructive">
          <AlertTitle>{m.agent_import_sources_failed({}, { locale })}</AlertTitle>
          <AlertAction>
            <LookAgain model={model} />
          </AlertAction>
        </Alert>
      ) : null}
      <UnreadableProducts model={model} />
      <ImportIssue
        busy={model.planningId !== null}
        issue={model.planIssue}
        key={asked?.id}
        onName={name => asked && model.preview(asked.id, name)}
        onRetry={asked ? () => model.preview(asked.id) : undefined}
        step="plan"
        suggestion={asked ? `${asked.name} ${importProductName(asked.product)}` : ""}
      />
      <SourcesFound model={model} />
    </>
  );
}
