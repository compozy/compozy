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

import type { PanelBlock } from "../../types";
import { PanelActionNote } from "./panel-action-button";
import { usePanelActionStatus, usePanelBlockHost } from "./panel-block-context";

/**
 * `composer`: one text field that runs its bound action with the text as `submit.field`.
 * Enter sends; Shift+Enter adds a line. The text stays until the action succeeds.
 */
export function ComposerBlock({ block }: { block: PanelBlock }) {
  const { runAction } = usePanelBlockHost();
  const submit = block.submit;
  const status = usePanelActionStatus(submit?.action.id ?? "");
  const sending = status?.status === "running";
  const [draft, setDraft] = useState("");
  const disabled = !submit?.field || status?.status === "denied";

  const send = async () => {
    const text = draft.trim();
    if (!submit?.field || text === "" || sending || disabled) return;
    const ran = await runAction(submit.action, { fields: { [submit.field]: text } });
    if (ran) setDraft("");
  };

  const onKeyDown = (event: KeyboardEvent<HTMLTextAreaElement>) => {
    if (event.key !== "Enter" || event.shiftKey || event.nativeEvent.isComposing) return;
    event.preventDefault();
    void send();
  };

  const insertMention = (name: string) =>
    setDraft(previous => {
      const base = previous.endsWith("@") ? previous.slice(0, -1) : previous;
      return `${base}${base === "" || base.endsWith(" ") ? "" : " "}@${name} `;
    });

  const mentions = block.mentions ?? [];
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
          disabled={disabled || sending || draft.trim() === ""}
          onClick={() => void send()}
          size="icon-xs"
          type="button"
          variant="primary"
        >
          <ArrowUp aria-hidden="true" className="size-3.5" />
        </Button>
      </div>
      {submit ? <PanelActionNote actionId={submit.action.id} /> : null}
    </div>
  );
}
