import * as m from "@compozy/i18n/messages/workspace";
import { useLocale } from "@compozy/i18n/react";
import { Alert, AlertDescription, AlertTitle, CodeBlock } from "@compozy/ui";
import { useMemo } from "react";

const FILL_SUBMODULES_COMMAND = "git submodule update --init --recursive";

/**
 * Git leaves submodule folders empty in a new worktree. CompozyOS does not fill them, because Git
 * then refuses to remove the worktree without force. The person decides.
 */
export function WorktreeSubmoduleNotice({ folders }: { folders: readonly string[] }) {
  const locale = useLocale();
  const list = useMemo(() => new Intl.ListFormat(locale, { type: "conjunction" }), [locale]);
  const names = list.format(folders);

  return (
    <Alert data-slot="worktree-submodule-notice" role="note" variant="warning">
      <AlertTitle>{m.workspace_empty_submodules({}, { locale })}</AlertTitle>
      <AlertDescription>
        {m.workspace_empty_submodules_fill({ folders: names }, { locale })}
      </AlertDescription>
      <CodeBlock
        caption=""
        code={FILL_SUBMODULES_COMMAND}
        density="compact"
        language="bash"
        showPrompt
        wrapLines
      />
    </Alert>
  );
}
