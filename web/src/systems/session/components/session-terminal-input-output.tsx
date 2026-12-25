import { Skeleton } from "@compozy/ui";
import { lazy, Suspense } from "react";

import { useTerminalHostShortcut } from "@/systems/os";
import type { TerminalInputRequest } from "@/systems/terminal/parts";

import type { SessionTerminalInputScope } from "../hooks/use-session-terminal-inputs";

/** The emulator arrives only when the person asks for the screen. */
const SessionTerminalBlock = lazy(async () => {
  const { SessionTerminalBlock: Block } =
    await import("@/systems/terminal/components/session-terminal-block");
  return { default: Block };
});

/** The live screen of the terminal that asks. It is read-only: the field above answers. */
export function SessionTerminalInputOutput({
  request,
  title,
  scope,
}: {
  request: TerminalInputRequest;
  title: string;
  scope: SessionTerminalInputScope;
}) {
  const isHostShortcut = useTerminalHostShortcut();
  return (
    <Suspense fallback={<Skeleton className="h-32 w-full rounded-lg" />}>
      <SessionTerminalBlock
        className="max-w-none"
        blockId={`terminal-input:${request.id}`}
        isHostShortcut={isHostShortcut}
        preview=""
        scope={scope}
        terminalId={request.terminal_id}
        title={title}
      />
    </Suspense>
  );
}
