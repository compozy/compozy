import type { KeyboardEvent, ReactNode } from "react";

import { requestSessionComposerFocus } from "@/systems/session";

/**
 * The right-region slot of an extension panel (ADR-011 decisions 3 and 9). Escape closes the panel
 * only while focus is inside it; focus then returns to the session's composer. The panel host
 * (`content`) renders into this slot.
 */
export function SessionWindowExtensionSlot({
  sessionId,
  panel,
  onClose,
  children,
  testId = "session-extension-panel-slot",
}: {
  sessionId: string;
  panel: string;
  onClose: () => void;
  children?: ReactNode;
  testId?: string;
}) {
  const onKeyDown = (event: KeyboardEvent<HTMLDivElement>) => {
    if (event.key !== "Escape" || event.defaultPrevented) return;
    event.preventDefault();
    onClose();
    requestSessionComposerFocus(sessionId);
  };
  return (
    <div
      className="flex h-full min-h-0 min-w-0 flex-col overflow-hidden"
      data-panel={panel}
      data-testid={testId}
      onKeyDown={onKeyDown}
      role="presentation"
    >
      {children}
    </div>
  );
}
