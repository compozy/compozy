import { useState, type ReactNode } from "react";
import { ArrowUp } from "@compozy/ui/icons";
import { Button, InputGroup, Markdown, StateGlyph, TypingDots, cn } from "@compozy/ui";

const THREAD_WIDTH = "mx-auto w-full max-w-3xl";

export function TranscriptColumn({
  children,
  className,
}: {
  children: ReactNode;
  className?: string;
}) {
  return (
    <div className="flex min-h-0 flex-1 flex-col overflow-y-auto">
      <div className={cn(THREAD_WIDTH, "flex flex-col gap-5 px-6 py-6", className)}>{children}</div>
    </div>
  );
}

export function UserTurn({ children }: { children: ReactNode }) {
  return (
    <div className="flex w-full justify-end">
      <div className="max-w-[640px] rounded-lg bg-surface-2 px-5 py-4 text-card-title leading-relaxed text-fg">
        {children}
      </div>
    </div>
  );
}

export function AgentTurn({ children }: { children: string }) {
  return (
    <Markdown className="text-transcript-message text-fg" compact="relaxed">
      {children}
    </Markdown>
  );
}

export function WorkingLine({ who }: { who: string }) {
  return (
    <p className="flex items-center gap-2 text-small-body text-muted-foreground" role="status">
      <StateGlyph size="sm" state="running" />
      {who} is working
      <TypingDots />
    </p>
  );
}

export function DraftComposer({
  placeholder,
  disabled = false,
  onSend,
}: {
  placeholder: string;
  disabled?: boolean;
  onSend?: (text: string) => void;
}) {
  const [text, setText] = useState("");
  const submit = () => {
    const trimmed = text.trim();
    if (!trimmed || disabled) return;
    onSend?.(trimmed);
    setText("");
  };
  return (
    <div className="bg-canvas" data-testid="composer-shell">
      <div className={cn(THREAD_WIDTH, "px-4 pt-2 pb-5")}>
        <InputGroup variant="composer">
          <div className="flex items-end gap-2 px-3 py-2">
            <textarea
              aria-label="Session prompt"
              className={cn(
                "min-h-6 flex-1 resize-none bg-transparent text-body leading-relaxed text-fg outline-none placeholder:text-subtle",
                disabled && "opacity-60"
              )}
              disabled={disabled}
              placeholder={placeholder}
              rows={1}
              value={text}
              onChange={event => setText(event.target.value)}
              onKeyDown={event => {
                if (event.key === "Enter" && !event.shiftKey) {
                  event.preventDefault();
                  submit();
                }
              }}
            />
            <Button
              aria-label="Send"
              disabled={disabled || !text.trim()}
              size="icon-xs"
              type="button"
              variant="primary"
              onClick={submit}
            >
              <ArrowUp className="size-3.5" />
            </Button>
          </div>
        </InputGroup>
      </div>
    </div>
  );
}
