import {
  Button,
  cn,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuTrigger,
  Textarea,
} from "@compozy/ui";
import { ArrowUp, AtSign } from "@compozy/ui/icons";
import { useState, type KeyboardEvent } from "react";

import type { PanelActionResponse, PanelBlock } from "../../types";
import { PanelActionNote } from "./panel-action-button";
import { usePanelActionStatus } from "../../hooks/use-panel-action-status";
import { usePanelBlockHost } from "../../hooks/use-panel-block-host";

function submissionNotes({ structured }: PanelActionResponse["result"]): string[] {
  if (!structured || typeof structured !== "object") return [];
  const notes =
    "warnings" in structured && Array.isArray(structured.warnings)
      ? structured.warnings.filter((warning): warning is string => typeof warning === "string")
      : [];
  if ("not_woken" in structured && Array.isArray(structured.not_woken)) {
    for (const entry of structured.not_woken) {
      if (typeof entry?.name !== "string" || typeof entry.reason !== "string") continue;
      if (entry.reason === "paused") continue;
      const reason =
        entry.reason === "operator_stopped" ? "stopped by you" : entry.reason.replaceAll("_", " ");
      notes.push(`${entry.name} was not woken: ${reason}`);
    }
  }
  return notes;
}

/**
 * `composer`: one text field that runs its bound action with the text as `submit.field`.
 * Enter sends; Shift+Enter adds a line. The text stays until the action succeeds.
 */
export function ComposerBlock({ block }: { block: PanelBlock }) {
  const { runAction } = usePanelBlockHost();
  const submit = block.submit;
  const status = usePanelActionStatus(submit?.action.id ?? "");
  const sending = status?.status === "running";
  const initial = block.text ?? "";
  const [draft, setDraft] = useState(initial);
  const [notes, setNotes] = useState<string[]>([]);
  const mentions = block.mentions ?? [];
  const mention = /(?:^|\s)@([a-z0-9-]*)$/i.exec(draft);
  const suggestions = mention
    ? mentions.filter(name => name.startsWith(mention[1] ?? "")).slice(0, 8)
    : [];
  const text = draft.trim();
  const canSend = text !== "" && text !== initial.trim();
  const disabled = !submit?.field || status?.status === "denied";

  const send = async () => {
    if (!submit?.field || !canSend || sending || disabled) return;
    setNotes([]);
    const ran = await runAction(submit.action, {
      fields: { [submit.field]: text },
      onResult: result => setNotes(submissionNotes(result)),
    });
    if (ran) setDraft(initial);
  };

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key !== "Enter" || event.shiftKey || event.nativeEvent.isComposing) return;
    event.preventDefault();
    if (event.key === "Enter" && suggestions[0] && suggestions[0] !== mention?.[1]) {
      insertMention(suggestions[0]);
      return;
    }
    void send();
  };

  const insertMention = (name: string) =>
    setDraft(previous => {
      const base = previous.replace(/(^|\s)@[a-z0-9-]*$/i, "$1");
      return `${base}${base === "" || base.endsWith(" ") ? "" : " "}@${name} `;
    });

  const placeholder = block.placeholder ?? "Write a message";
  return (
    <div className="flex min-w-0 flex-col gap-1" data-slot="panel-composer-block">
      <div
        className={cn(
          "flex items-end gap-2 rounded-lg border border-line bg-canvas-soft px-2.5 py-1.5 focus-within:border-line-focus",
          disabled && "opacity-60"
        )}
      >
        {mentions.length > 0 ? (
          <DropdownMenu>
            <DropdownMenuTrigger
              render={
                <Button
                  aria-label="Insert mention"
                  disabled={disabled}
                  size="icon-xs"
                  type="button"
                  variant="quiet"
                />
              }
            >
              <AtSign aria-hidden="true" className="size-3.5" />
            </DropdownMenuTrigger>
            <DropdownMenuContent align="start">
              {mentions.map(name => (
                <DropdownMenuItem key={name} onClick={() => insertMention(name)}>
                  {name}
                </DropdownMenuItem>
              ))}
            </DropdownMenuContent>
          </DropdownMenu>
        ) : null}
        <Textarea
          aria-label={placeholder}
          className="max-h-24 min-h-6 flex-1 resize-none border-0 bg-transparent p-0 py-0.5 shadow-none focus-visible:shadow-none"
          disabled={disabled}
          onChange={event => setDraft(event.target.value)}
          onKeyDown={onKeyDown}
          placeholder={placeholder}
          rows={1}
          value={draft}
        />
        <Button
          aria-busy={sending || undefined}
          aria-label="Send"
          disabled={disabled || sending || !canSend}
          onClick={() => void send()}
          size="icon-xs"
          type="button"
          variant="primary"
        >
          <ArrowUp aria-hidden="true" className="size-3.5" />
        </Button>
      </div>
      {suggestions.length > 0 ? (
        <div aria-label="Mention suggestions" className="flex flex-wrap gap-1" role="group">
          {suggestions.map(name => (
            <Button
              key={name}
              onClick={() => insertMention(name)}
              size="xs"
              type="button"
              variant="quiet"
            >
              @{name}
            </Button>
          ))}
        </div>
      ) : null}
      {block.hint ? <p className="m-0 text-micro text-muted-foreground">{block.hint}</p> : null}
      {notes.length ? (
        <p className="m-0 text-micro text-muted-foreground" role="status">
          {notes.join(" · ")}
        </p>
      ) : null}
      {submit ? <PanelActionNote actionId={submit.action.id} /> : null}
    </div>
  );
}
