import * as m from "@compozy/i18n/messages/shell";
import { useLocale } from "@compozy/i18n/react";
import { Kbd } from "@compozy/ui";

function Hint({ children }: { children: React.ReactNode }) {
  return <span className="inline-flex items-center gap-1">{children}</span>;
}

export interface OsWorkspacesHintsProps {
  layer: "strip" | "menu";
  /** Empty state renders only the hints that still apply. */
  empty: boolean;
  pickerShortcutLabel: string | null;
  globalScopeShortcutLabel: string | null;
}

/**
 * Bottom-pinned shortcut hints: switch, close, and the live open/global chords.
 * Scrolling, typeahead, and worktree-row keys live in Help › Keyboard
 * shortcuts. Hidden on compact (<960px) chrome.
 */
export function OsWorkspacesHints({
  layer,
  empty,
  pickerShortcutLabel,
  globalScopeShortcutLabel,
}: OsWorkspacesHintsProps) {
  const locale = useLocale();
  return (
    <p
      data-slot="os-workspaces-hints"
      data-testid="os-workspaces-hints"
      className="pointer-events-none absolute inset-x-4 bottom-6 hidden flex-wrap items-center justify-center gap-2 text-eyebrow text-muted-foreground shell-wide:flex"
    >
      {layer === "menu" ? (
        <>
          <Hint>
            <Kbd>↑</Kbd>
            <Kbd>↓</Kbd> {m.shell_move({}, { locale })}
          </Hint>
          <Hint>
            <Kbd>↵</Kbd> {m.shell_scope({}, { locale })}
          </Hint>
          <Hint>
            <Kbd>esc</Kbd> {m.shell_back({}, { locale })}
          </Hint>
        </>
      ) : (
        <>
          {empty ? null : (
            <Hint>
              <Kbd>↵</Kbd> {m.shell_switch({}, { locale })}
            </Hint>
          )}
          <Hint>
            <Kbd>esc</Kbd> {m.shell_close_3({}, { locale })}
          </Hint>
          {pickerShortcutLabel ? (
            <Hint>
              <Kbd>{pickerShortcutLabel}</Kbd> {m.shell_open({}, { locale })}
            </Hint>
          ) : null}
          {globalScopeShortcutLabel ? (
            <Hint>
              <Kbd>{globalScopeShortcutLabel}</Kbd> {m.shell_global({}, { locale })}
            </Hint>
          ) : null}
        </>
      )}
    </p>
  );
}
