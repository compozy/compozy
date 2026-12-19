import * as m from "@compozy/i18n/messages/session_side";
import { useLocale } from "@compozy/i18n/react";
import {
  Button,
  cn,
  Input,
  InputGroupButton,
  Popover,
  PopoverContent,
  PopoverTrigger,
} from "@compozy/ui";
import { AtSign, Ellipsis, SquareSlash } from "@compozy/ui/icons";
import { useRef, useState } from "react";

import type { SessionComposerCommand } from "@/components/assistant-ui/session-command-menu-model";
import { pathMentionToken } from "@/components/assistant-ui/session-mention-model";

import { useSessionFileSearch } from "../../hooks/use-session-file-search";

type ShortcutPanel = "tools" | "commands" | "mentions" | null;

const PANEL_LABEL = {
  get tools() {
    return m.session_side_more_tools();
  },
  get commands() {
    return m.session_side_slash_commands();
  },
  get mentions() {
    return m.session_side_mention_file();
  },
} as const;

function SideComposerCommandList({
  commands,
  onPick,
}: {
  commands: readonly SessionComposerCommand[];
  onPick: (token: string) => void;
}) {
  const locale = useLocale();

  if (commands.length === 0) {
    return (
      <p className="px-2 py-3 text-small-body text-muted-foreground">
        {m.session_side_no_commands_here({}, { locale })}
      </p>
    );
  }
  return (
    <>
      {commands.map(command => (
        <Button
          className="h-auto min-h-10 w-full justify-start gap-3 rounded-md px-2.5 text-left"
          disabled={command.available === false}
          key={command.id}
          onClick={() => onPick(command.token)}
          title={command.unavailableReason ?? command.description}
          type="button"
          variant="ghost"
        >
          <code className="min-w-20 font-mono">{command.token}</code>
          <span className="min-w-0 truncate">{command.label}</span>
        </Button>
      ))}
    </>
  );
}

function MentionList({
  workspaceId,
  sessionId,
  onPick,
}: {
  workspaceId: string;
  sessionId: string;
  onPick: (path: string) => void;
}) {
  const locale = useLocale();

  const [query, setQuery] = useState("");
  const search = useSessionFileSearch({ workspaceId, sessionId, query, enabled: true });
  return (
    <>
      <Input
        aria-label={PANEL_LABEL.mentions}
        autoFocus
        className="mb-1 h-button-sm"
        onChange={event => setQuery(event.target.value)}
        placeholder={m.session_side_search_files({}, { locale })}
        value={query}
      />
      {search.entries.slice(0, 12).map(entry => (
        <Button
          className="h-auto min-h-9 w-full justify-start rounded-md px-2.5 text-left font-mono text-mono-id whitespace-normal wrap-anywhere"
          key={entry.path}
          onClick={() => onPick(entry.path)}
          type="button"
          variant="ghost"
        >
          {entry.path}
        </Button>
      ))}
    </>
  );
}

/**
 * The draft composer's `/` and `@` tools (`_uiux.md` S2): the source session's skills and its
 * files. They sit in the toolbar from 540px and fold into More tools below it.
 */
export function SessionSideComposerShortcuts({
  workspaceId,
  sessionId,
  commands,
  disabled,
  onInsert,
}: {
  workspaceId: string;
  sessionId: string;
  commands: readonly SessionComposerCommand[];
  disabled: boolean;
  onInsert: (token: string) => void;
}) {
  const locale = useLocale();

  const [panel, setPanel] = useState<ShortcutPanel>(null);
  const anchor = useRef<HTMLDivElement>(null);
  const showTools = panel === "tools";
  const pick = (token: string) => {
    onInsert(token);
    setPanel(null);
  };
  const buttons = (["commands", "mentions"] as const).map(kind => (
    <InputGroupButton
      aria-label={PANEL_LABEL[kind]}
      className={showTools ? "w-full justify-start" : undefined}
      data-testid={`side-composer-${kind}-button`}
      disabled={disabled}
      key={kind}
      onClick={() => setPanel(kind)}
      size={showTools ? "tool" : "tool-icon"}
      title={PANEL_LABEL[kind]}
      type="button"
    >
      {kind === "commands" ? (
        <SquareSlash aria-hidden="true" className="size-4" />
      ) : (
        <AtSign aria-hidden="true" className="size-4" />
      )}
      {showTools ? PANEL_LABEL[kind] : null}
    </InputGroupButton>
  ));
  return (
    <Popover onOpenChange={open => setPanel(open ? "tools" : null)} open={panel !== null}>
      <div className="flex items-center" ref={anchor}>
        <PopoverTrigger
          render={
            <InputGroupButton
              aria-label={PANEL_LABEL.tools}
              className="data-[popup-open]:bg-selected @[540px]/composer:hidden"
              disabled={disabled}
              size="tool-icon"
              title={PANEL_LABEL.tools}
              type="button"
            />
          }
        >
          <Ellipsis aria-hidden="true" className="size-4" />
        </PopoverTrigger>
        {showTools ? null : (
          <div className="hidden items-center gap-1 @[540px]/composer:inline-flex">{buttons}</div>
        )}
      </div>
      <PopoverContent
        align="end"
        anchor={anchor}
        aria-label={PANEL_LABEL[panel ?? m.session_side_tools({}, { locale })]}
        className={cn(
          "max-h-(--available-height) gap-0.5 overflow-y-auto p-1.5",
          showTools ? "w-48" : "w-80"
        )}
        side="top"
      >
        {showTools ? buttons : null}
        {panel === "commands" ? (
          <SideComposerCommandList commands={commands} onPick={pick} />
        ) : null}
        {panel === "mentions" ? (
          <MentionList
            onPick={path => pick(pathMentionToken(path))}
            sessionId={sessionId}
            workspaceId={workspaceId}
          />
        ) : null}
      </PopoverContent>
    </Popover>
  );
}
