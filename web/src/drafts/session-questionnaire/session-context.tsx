import { useState, type ReactNode } from "react";
import { ArrowUp, Mic, Paperclip } from "@compozy/ui/icons";

import {
  InputGroup,
  InputGroupAddon,
  InputGroupButton,
  InputGroupTextarea,
  StateGlyph,
  TypingDots,
} from "@compozy/ui";

import {
  RuntimeSelector,
  type RuntimeSelectorValue,
} from "@/systems/runtime/components/runtime-selector";
import { RUNTIME_MODELS, RUNTIME_PROVIDERS } from "../always-on-agents-shared/sessions-fixtures";

export const runtime = { provider: "claude", model: "claude-opus-5-5" };

const models = RUNTIME_MODELS.map(model => ({ ...model, efforts: [...model.efforts] }));

export function Prompt({ children }: { children: string }) {
  return (
    <p className="max-w-xl self-end rounded-xl bg-chat-fill-user px-3.5 py-2 text-transcript-message wrap-anywhere whitespace-pre-wrap text-fg">
      {children}
    </p>
  );
}

export function ActiveWork() {
  return (
    <p className="flex items-center gap-2 text-small-body text-muted-foreground" role="status">
      <StateGlyph size="sm" state="running" /> Claude is working <TypingDots />
    </p>
  );
}

export function useSessionInput() {
  const [value, setValue] = useState("");
  const [selection, setSelection] = useState<RuntimeSelectorValue>({
    ...runtime,
    reasoning_effort: "",
  });
  const [messages, setMessages] = useState<{ id: string; text: string }[]>([]);
  const send = () => {
    if (!value.trim()) return;
    const message = { id: crypto.randomUUID(), text: value.trim() };
    setMessages(prev => [...prev, message]);
    setValue("");
  };
  return { value, setValue, selection, setSelection, send, messages };
}

// The live action row includes microphone access. Keep the review entirely local.
export function SessionInput({
  children,
  input,
}: {
  children: ReactNode;
  input: ReturnType<typeof useSessionInput>;
}) {
  const { value, setValue, selection, setSelection, send } = input;
  return (
    <div className="mx-auto flex min-h-0 max-h-[calc(100%-3rem)] w-full max-w-3xl shrink-0 flex-col gap-2.5 px-3 pt-2 pb-3 sm:px-6 sm:pb-5">
      {children}
      <InputGroup variant="composer" className="shrink-0">
        <InputGroupTextarea
          aria-label="Session prompt"
          className="max-h-24"
          rows={1}
          placeholder="Message Claude"
          value={value}
          onChange={event => setValue(event.target.value)}
          onKeyDown={event => {
            if (event.key === "Enter" && !event.shiftKey && !event.nativeEvent.isComposing) {
              event.preventDefault();
              send();
            }
          }}
        />
        <InputGroupAddon align="block-end">
          <RuntimeSelector
            models={models}
            providers={RUNTIME_PROVIDERS}
            variant="composer"
            value={selection}
            onChange={setSelection}
          />
          <InputGroupButton size="tool-icon" aria-label="Attach" disabled>
            <Paperclip />
          </InputGroupButton>
          <InputGroupButton size="tool-icon" aria-label="Dictate" disabled>
            <Mic />
          </InputGroupButton>
          <InputGroupButton
            aria-label="Send message"
            onClick={send}
            disabled={!value.trim()}
            size="send"
            variant="primary"
          >
            <ArrowUp />
          </InputGroupButton>
        </InputGroupAddon>
      </InputGroup>
    </div>
  );
}
