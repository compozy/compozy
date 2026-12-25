import { toolResultIsEmpty } from "@compozy/client-core";
import { ToolCallRow } from "@compozy/ui";

import type { UIMessage } from "../../types";
import { formatToolInputText, formatToolResultText } from "../../lib/tool-matched-field";
import { DetailPayload } from "./detail-payload";

/**
 * Fallback detail for uncatalogued tools: the input and the output each under
 * their own label, as bare mono inside the row's body card. Error output
 * renders as danger text. Images show under the row, so they are no output here.
 */
export function GenericContent({ message }: { message: UIMessage }) {
  const result = message.toolResult;
  const hasResult = !toolResultIsEmpty(result && { ...result, images: undefined });
  const hasInput = Boolean(message.toolInput && Object.keys(message.toolInput).length > 0);

  return (
    <div className="flex min-h-0 min-w-0 flex-col gap-2.5">
      {hasInput && message.toolInput ? (
        <ToolCallRow.Input>
          <DetailPayload
            className="text-subtle"
            downloadName={`${message.toolName ?? "tool"}-input.txt`}
            text={formatToolInputText(message.toolInput)}
          />
        </ToolCallRow.Input>
      ) : null}
      {hasResult && result ? (
        <ToolCallRow.Output>
          <DetailPayload
            className={result.error || result.stderr ? "text-destructive" : undefined}
            downloadName={`${message.toolName ?? "tool"}-output.txt`}
            text={formatToolResultText(result)}
          />
        </ToolCallRow.Output>
      ) : null}
    </div>
  );
}
