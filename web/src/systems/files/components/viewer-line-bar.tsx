import * as m from "@compozy/i18n/messages/files";
import { useLocale } from "@compozy/i18n/react";
import { useEffect, useRef, useState } from "react";

import { InputGroup, InputGroupInput } from "@compozy/ui";
import { ArrowRight, X } from "@compozy/ui/icons";

import { parseLineTarget, type LineTarget } from "../lib/line-target";
import { FilesIconButton } from "./files-icon-button";

export interface ViewerLineBarProps {
  /** Bumps on every explicit open, so the bar takes focus again. */
  focusToken: number;
  onGo: (target: LineTarget) => void;
  onClose: () => void;
}

/** Go to line (`line` or `line:column`), in the same place as Find in file. */
export function ViewerLineBar({ focusToken, onGo, onClose }: ViewerLineBarProps) {
  const locale = useLocale();
  const [input, setInput] = useState("");
  const inputRef = useRef<HTMLInputElement | null>(null);
  useEffect(() => {
    inputRef.current?.focus();
    inputRef.current?.select();
  }, [focusToken]);

  const target = parseLineTarget(input);
  const go = () => {
    if (target) onGo(target);
  };
  return (
    <div className="@container/viewer relative z-10 shrink-0">
      <div
        role="group"
        aria-label={m.files_go_to_line({}, { locale })}
        data-testid="viewer-line-bar"
        className="flex min-h-9 w-full items-center gap-0.5 border-b border-line-soft bg-popover px-2 py-1 @md/viewer:absolute @md/viewer:end-2 @md/viewer:top-2 @md/viewer:min-h-0 @md/viewer:w-72 @md/viewer:rounded-md @md/viewer:border @md/viewer:border-line @md/viewer:p-1 @md/viewer:shadow-pop"
      >
        <InputGroup className="h-control-compact min-w-0 flex-1">
          <InputGroupInput
            ref={inputRef}
            dir="ltr"
            autoComplete="off"
            aria-label={m.files_go_to_line({}, { locale })}
            placeholder={m.files_line_or_line_column({}, { locale })}
            value={input}
            aria-invalid={(input.trim() !== "" && !target) || undefined}
            onChange={event => setInput(event.target.value)}
            onKeyDown={event => {
              if (event.key === "Enter") {
                event.preventDefault();
                go();
              } else if (event.key === "Escape") {
                event.preventDefault();
                event.stopPropagation();
                onClose();
              }
            }}
            data-testid="viewer-line-input"
          />
        </InputGroup>
        <FilesIconButton
          label={m.files_go_to_line({}, { locale })}
          shortcut="Enter"
          onClick={go}
          disabled={!target}
        >
          <ArrowRight aria-hidden />
        </FilesIconButton>
        <FilesIconButton
          label={m.files_close_go_to_line({}, { locale })}
          shortcut="Esc"
          onClick={onClose}
        >
          <X aria-hidden />
        </FilesIconButton>
      </div>
    </div>
  );
}
