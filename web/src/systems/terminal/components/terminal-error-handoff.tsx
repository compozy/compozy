import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Label,
  NativeSelect,
  NativeSelectOption,
  Textarea,
} from "@compozy/ui";
import { MessageSquare } from "@compozy/ui/icons";
import { useContext, useEffect, useId, useRef, useState } from "react";

import {
  TerminalWindowHostContext,
  type TerminalWindowHost,
} from "../hooks/use-terminal-window-host";
import { readTerminalErrorPreview, type TerminalFailure } from "../lib/terminal-error-preview";
import { terminalInstanceKey } from "../lib/terminal-scope-key";
import type { TerminalErrorPreview } from "../lib/terminal-quote";

type Target = "current" | "existing" | "new";
type Preview =
  | { state: "loading" | "denied" }
  | { state: "ready"; text: string; hasOutput: boolean };

export function TerminalErrorHandoff(failure: TerminalFailure) {
  const host = useContext(TerminalWindowHostContext);
  const source = failure.terminalId ?? failure.commandId;
  if (!host || host.readOnly || !source || !failure.code || host.profile !== failure.profile)
    return null;
  const key = terminalInstanceKey(
    host.workspaceId,
    host.profile,
    failure.commandId ?? source,
    host.computerId
  );
  return <ErrorAction key={key} host={host} failure={failure} source={source} />;
}

function ErrorAction({
  host,
  failure,
  source,
}: {
  host: TerminalWindowHost;
  failure: TerminalFailure;
  source: string;
}) {
  const locale = useLocale();
  const request = useRef<AbortController | null>(null);
  const [preview, setPreview] = useState<Preview | null>(null);
  const title = m.terminal_ask_about_error({}, { locale });

  useEffect(() => () => request.current?.abort(), []);

  function close() {
    request.current?.abort();
    request.current = null;
    setPreview(null);
  }

  async function open() {
    const controller = new AbortController();
    request.current?.abort();
    request.current = controller;
    setPreview({ state: "loading" });
    const result = await readTerminalErrorPreview(
      host,
      failure,
      AbortSignal.any([controller.signal, AbortSignal.timeout(8000)])
    );
    if (request.current !== controller) return;
    request.current = null;
    if (controller.signal.aborted) {
      setPreview(null);
      return;
    }
    if (result.state === "denied") {
      setPreview(result);
      return;
    }
    const status = m.terminal_error_status({ code: String(failure.code) }, { locale });
    const command = result.command.slice(0, 4096);
    const text = [command, status, result.output].filter(Boolean).join("\n");
    setPreview({ state: "ready", text, hasOutput: !!result.output });
  }

  function stage(text: string, target: Target) {
    const excerpt: TerminalErrorPreview = {
      source: "error_preview",
      origin: failure.terminalId == null ? "command" : "terminal",
      text,
    };
    const { actions } = host;
    close();
    switch (target) {
      case "current":
        actions.onSendSelection(source, excerpt);
        break;
      case "existing":
        actions.onChooseSession(source, excerpt);
        break;
      case "new":
        actions.onStartSession(source, excerpt);
        break;
    }
  }

  return (
    <>
      <Button type="button" variant="secondary" size="sm" onClick={() => void open()}>
        <MessageSquare aria-hidden="true" />
        {title}
      </Button>
      {preview ? (
        <ErrorDialog
          title={title}
          preview={preview}
          hasCurrent={host.actions.hasActiveSession}
          onClose={close}
          onStage={stage}
        />
      ) : null}
    </>
  );
}

function ErrorDialog({
  title,
  preview,
  hasCurrent,
  onClose,
  onStage,
}: {
  title: string;
  preview: Preview;
  hasCurrent: boolean;
  onClose: () => void;
  onStage: (text: string, target: Target) => void;
}) {
  const locale = useLocale();
  const field = useId();
  const destination = useId();
  const [target, setTarget] = useState<Target>(hasCurrent ? "current" : "existing");
  const [edited, setEdited] = useState<string | null>(null);
  const text = edited ?? (preview.state === "ready" ? preview.text : "");
  const ready = preview.state === "ready";
  const validTarget = target !== "current" || hasCurrent;
  return (
    <Dialog
      open
      onOpenChange={open => {
        if (!open) onClose();
      }}
    >
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{title}</DialogTitle>
          <DialogDescription>{m.terminal_review_error({}, { locale })}</DialogDescription>
        </DialogHeader>
        {ready ? (
          <div className="grid min-w-0 gap-3">
            <div className="grid gap-1.5">
              <Label htmlFor={field}>{m.terminal_error_preview({}, { locale })}</Label>
              <Textarea
                id={field}
                variant="mono"
                spellCheck={false}
                className="max-h-[36dvh] min-h-32 resize-y overflow-auto"
                value={text}
                maxLength={24576}
                onChange={event => setEdited(event.target.value)}
              />
              {!preview.hasOutput ? (
                <span className="text-small-body text-subtle">
                  {m.terminal_error_no_output({}, { locale })}
                </span>
              ) : null}
            </div>
            <div className="flex items-center justify-between gap-3">
              <Label htmlFor={destination}>{m.terminal_error_target({}, { locale })}</Label>
              <NativeSelect
                id={destination}
                value={target}
                onChange={event => {
                  const value = event.target.value;
                  if (value === "current" || value === "existing" || value === "new")
                    setTarget(value);
                }}
              >
                <NativeSelectOption value="current" disabled={!hasCurrent}>
                  {m.terminal_error_current({}, { locale })}
                </NativeSelectOption>
                <NativeSelectOption value="existing">
                  {m.terminal_error_existing({}, { locale })}
                </NativeSelectOption>
                <NativeSelectOption value="new">
                  {m.terminal_error_new({}, { locale })}
                </NativeSelectOption>
              </NativeSelect>
            </div>
          </div>
        ) : (
          <p role="status" className="text-small-body text-subtle">
            {preview.state === "denied"
              ? m.terminal_error_denied({}, { locale })
              : m.terminal_error_loading({}, { locale })}
          </p>
        )}
        <DialogFooter>
          <Button type="button" variant="secondary" onClick={onClose}>
            {m.terminal_cancel({}, { locale })}
          </Button>
          <Button
            type="button"
            variant="primary"
            disabled={!ready || !validTarget || !text.trim()}
            onClick={() => onStage(text, target)}
          >
            {m.terminal_error_add_draft({}, { locale })}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
