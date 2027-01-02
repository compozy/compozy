/** Where a note came from: one link to the original message, or a list when notes were joined. */
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
import { Button, Disclosure } from "@compozy/ui";

import type { MemoryEditorModel } from "../../hooks/use-memory-editor";
import { memoryEntrySources } from "../../lib/agent-memory-changes";
import type { AgentMemoryEntry, AgentMemorySource } from "../../types";

interface MemorySourceProps {
  source: AgentMemorySource;
  /** The position in a list of sources; absent for the only source. */
  number?: string;
  name: string;
  controls: MemoryEditorModel["controls"];
}

function MemorySource({ source, number, name, controls }: MemorySourceProps) {
  const locale = useLocale();
  const { session_id: session, turn_id: turn, import_id: imported } = source;
  if (!session && imported) {
    return (
      <span className="text-eyebrow text-muted-foreground">
        {m.agent_editors_memory_source_imported({}, { locale })}
      </span>
    );
  }
  if (!session || !turn || controls.missingSessions.has(session)) {
    return (
      <span className="text-eyebrow text-muted-foreground">
        {number
          ? m.agent_editors_memory_source_number_missing({ number }, { locale })
          : m.agent_editors_memory_source_missing({}, { locale })}
      </span>
    );
  }
  const label = number
    ? m.agent_editors_memory_source_number({ number }, { locale })
    : m.agent_editors_memory_source({}, { locale });
  const href = `/agents/${encodeURIComponent(name)}/sessions/${encodeURIComponent(session)}?turn=${encodeURIComponent(turn)}`;
  return (
    <Button
      role="link"
      nativeButton={false}
      render={<a href={href} aria-label={label} />}
      variant="link"
      size="xs"
      className="self-start px-0 underline underline-offset-2"
      disabled={controls.sourcePending}
      onClick={event => {
        if (event.metaKey || event.ctrlKey || event.shiftKey || event.altKey) return;
        event.preventDefault();
        controls.openSource(session, turn);
      }}
    >
      {label}
    </Button>
  );
}

export function MemorySources({
  entry,
  name,
  controls,
}: {
  entry: AgentMemoryEntry;
  name: string;
  controls: MemoryEditorModel["controls"];
}) {
  const locale = useLocale();
  const sources = memoryEntrySources(entry);
  const [only] = sources;
  // The foot of the card already says that a note came from another app.
  if (!only || (sources.length === 1 && only.import_id && !only.session_id)) return null;
  if (sources.length === 1) return <MemorySource controls={controls} name={name} source={only} />;
  const numbered = sources.map((source, index) => ({
    source,
    number: (index + 1).toLocaleString(locale),
  }));
  return (
    <Disclosure
      label={m.agent_editors_memory_sources_count(
        { count: sources.length.toLocaleString(locale) },
        { locale }
      )}
    >
      <ul className="flex flex-col items-start gap-0.5">
        {numbered.map(({ source, number }) => (
          <li key={number}>
            <MemorySource controls={controls} name={name} number={number} source={source} />
          </li>
        ))}
      </ul>
    </Disclosure>
  );
}
