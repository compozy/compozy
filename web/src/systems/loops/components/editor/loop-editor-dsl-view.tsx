import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { CodeBlock } from "@compozy/ui";

import type { DslLine } from "../../lib/loop-dsl";

interface LoopEditorDslViewProps {
  lines: DslLine[];
}

function dslHighlightLines(lines: DslLine[]): number[] {
  const highlightLines: number[] = [];
  for (const [index, line] of lines.entries()) {
    if (line.highlight || line.offending) {
      highlightLines.push(index + 1);
    }
  }
  return highlightLines;
}

export function LoopEditorDslView({ lines }: LoopEditorDslViewProps) {
  const locale = useLocale();

  const code = lines.map(line => line.text).join("\n");

  return (
    <div className="min-h-0 overflow-auto p-6" data-testid="loop-editor-dsl">
      <p className="mb-3 max-w-[74ch] text-form-label leading-relaxed text-subtle">
        {m.loops_a_read_only_view_of_the({}, { locale })}{" "}
        <span className="font-medium text-fg">compozy.loop/v1</span>{" "}
        {m.loops_definition_youre_editing_persisted_to_disk_the_source({}, { locale })}{" "}
        <span className="font-mono">{"{{ }}"}</span>
        {m.loops_conditions_are_cel_node_ids_are_snake_case({}, { locale })}
      </p>
      <CodeBlock code={code} copyable highlightLines={dslHighlightLines(lines)} language="yaml" />
    </div>
  );
}
