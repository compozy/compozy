import * as sideMessages from "@compozy/i18n/messages/composer_states";
import { useLocale } from "@compozy/i18n/react";
import { Input, Tooltip, TooltipContent } from "@compozy/ui";
import { useRef, useState } from "react";

import { SIDE_CHAT_TITLE_MAX } from "../../lib/session-side";

/**
 * Inline rename on the header row (`F2`, double-click, or Rename): Enter or blur commits,
 * Escape cancels without hiding the panel. A refused title keeps the input with its reason.
 */
export function SessionSideRenameInput({
  initialValue,
  onCommit,
  onCancel,
}: {
  initialValue: string;
  onCommit: (title: string) => string | null;
  onCancel: () => void;
}) {
  const locale = useLocale();

  const [value, setValue] = useState(initialValue);
  const [error, setError] = useState<string | null>(null);
  const inputRef = useRef<HTMLInputElement>(null);
  /** Settled by a taken title or Escape: the blur that follows as the input leaves does nothing. */
  const settled = useRef(false);
  const commit = () => {
    if (settled.current) return;
    const refusal = onCommit(value);
    if (refusal === null) settled.current = true;
    setError(refusal);
  };
  return (
    <div className="flex min-w-0 flex-1 items-center" data-testid="side-chat-inline-rename">
      <Input
        aria-invalid={error ? true : undefined}
        aria-label={sideMessages.composer_states_side_rename_label({}, { locale })}
        autoFocus
        className="h-button-sm w-full px-2 text-small-body"
        maxLength={SIDE_CHAT_TITLE_MAX}
        onBlur={commit}
        onChange={event => {
          setValue(event.target.value);
          setError(null);
        }}
        onFocus={event => event.currentTarget.select()}
        onKeyDown={event => {
          // An IME owns Enter and Escape while it composes: they confirm or drop the candidate.
          if (event.nativeEvent.isComposing) return;
          if (event.key === "Enter") {
            event.preventDefault();
            commit();
          } else if (event.key === "Escape") {
            event.preventDefault();
            event.stopPropagation();
            settled.current = true;
            onCancel();
          }
        }}
        ref={inputRef}
        value={value}
      />
      <Tooltip open={error !== null}>
        <TooltipContent anchor={inputRef} className="text-destructive" role="alert" side="bottom">
          {error}
        </TooltipContent>
      </Tooltip>
    </div>
  );
}
