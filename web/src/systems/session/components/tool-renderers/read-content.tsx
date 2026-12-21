import * as tools from "@compozy/i18n/messages/transcript_tools";
import { CopyIconButton, ToolCallRow } from "@compozy/ui";
import { DetailPayload } from "./detail-payload";
import * as m from "@compozy/i18n/messages/transcript_cards";
import { useLocale } from "@compozy/i18n/react";
import type { UIMessage } from "../../types";
import { GenericContent } from "./generic-content";

export function ReadContent({ message }: { message: UIMessage }) {
  const locale = useLocale();

  const result = message.toolResult;
  const filePath = String(message.toolInput?.file_path ?? message.toolInput?.filePath ?? "");

  if (!filePath) return <GenericContent message={message} />;

  const text = typeof result?.stdout === "string" ? result.stdout : result?.content;
  return (
    <>
      <div
        className="flex min-w-0 flex-wrap items-baseline gap-x-2 gap-y-0.5 font-mono text-small-body text-subtle"
        data-testid="read-content"
      >
        <span className="min-w-0 wrap-anywhere">{filePath}</span>
        <ToolCallRow.Badge>{tools.transcript_tools_file_only({}, { locale })}</ToolCallRow.Badge>
        <CopyIconButton
          value={text ?? filePath}
          copyLabel={tools.transcript_tools_copy_file({}, { locale })}
        />
        {typeof text === "string" ? (
          <span className="shrink-0 text-muted-foreground tabular-nums">
            {text.split("\n").length} {m.transcript_cards_lines({}, { locale })}
          </span>
        ) : null}
      </div>
      {text ? <DetailPayload text={text} downloadName="file.txt" /> : null}
    </>
  );
}
