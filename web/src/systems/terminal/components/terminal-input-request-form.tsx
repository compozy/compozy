"use client";

import * as m from "@compozy/i18n/messages/terminal";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useRef, type ReactNode, type Ref } from "react";

import { Button, cn, Input } from "@compozy/ui";

import type { TerminalInputRequest } from "../types";

const INPUT_FIELD_NAME = "terminal-input";

export interface TerminalInputRequestFormProps {
  request: TerminalInputRequest;
  /** The element that says who waits, and for what. */
  labelledBy: string;
  /** An answer or a refusal of this request is on its way. */
  disabled?: boolean;
  size?: "sm" | "default";
  formRef?: Ref<HTMLFormElement>;
  /** Actions of the surface, before the two answers. */
  children?: ReactNode;
  onAnswer: (input: string) => void;
  onReject: () => void;
}

/**
 * The one field that answers a terminal, for the terminal window and for the conversation.
 *
 * The field stays uncontrolled: a controlled one would put the secret in React
 * state and in the element's serialized `value` attribute, where a snapshot or
 * an error report could carry it off. Here it exists only in the live DOM node,
 * and the node forgets it on send and when the request leaves the screen.
 */
export function TerminalInputRequestForm({
  request,
  labelledBy,
  disabled = false,
  size = "default",
  formRef,
  children,
  onAnswer,
  onReject,
}: TerminalInputRequestFormProps) {
  const locale = useLocale();
  const fieldRef = useRef<HTMLInputElement>(null);
  useEffect(() => {
    const field = fieldRef.current;
    return () => {
      if (field) field.value = "";
    };
  }, []);
  const detected = request.source === "detected";

  return (
    <form
      ref={formRef}
      className="flex flex-wrap items-center justify-end gap-2"
      onSubmit={event => {
        event.preventDefault();
        if (disabled) return;
        const form = event.currentTarget;
        const answer = new FormData(form).get(INPUT_FIELD_NAME);
        form.reset();
        onAnswer(typeof answer === "string" ? answer : "");
      }}
    >
      <div className="min-w-0 flex-[1_1_12rem]">
        <Input
          ref={fieldRef}
          aria-describedby={labelledBy}
          aria-label={
            request.redacted
              ? m.terminal_hidden_input_never_shown_stored_or_sent_to({}, { locale })
              : m.terminal_your_answer({}, { locale })
          }
          autoComplete="off"
          data-terminal-answer=""
          className={cn(request.redacted && "font-mono tracking-redacted")}
          data-testid={`terminal-input-request-field-${request.id}`}
          name={INPUT_FIELD_NAME}
          readOnly={disabled}
          type={request.redacted ? "password" : "text"}
        />
      </div>
      <div className="flex shrink-0 flex-wrap items-center gap-2">
        {children}
        <Button
          data-testid={`terminal-input-request-decline-${request.id}`}
          disabled={disabled}
          onClick={onReject}
          size={size}
          type="button"
          variant="secondary"
        >
          {/* A prompt that the daemon found has no agent to refuse: the refusal is Ctrl-C. */}
          {detected ? m.terminal_stop_command({}, { locale }) : m.terminal_decline({}, { locale })}
        </Button>
        {/* Enter in the field submits the form, so the ↵ hint is the real key. */}
        <Button
          data-testid={`terminal-input-request-send-${request.id}`}
          disabled={disabled}
          kbd="↵"
          size={size}
          type="submit"
          variant="primary"
        >
          {m.terminal_send({}, { locale })}
        </Button>
      </div>
    </form>
  );
}
