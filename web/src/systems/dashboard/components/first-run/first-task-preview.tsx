import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import type { Ref } from "react";
import { Play } from "@compozy/ui/icons";

import { Button } from "@compozy/ui";

import type { FirstRunActions, FirstTaskPreviewModel } from "../../hooks/use-first-run";
import { firstTaskLine } from "../../lib/first-run-copy";
import { FirstRunActionBar, FirstRunBackButton, FirstRunHeading } from "./first-run-parts";
import { FirstTaskScopeCard, FirstTaskText } from "./first-task-inputs";
import { FirstTaskNotices } from "./first-task-notices";

/** One task before its run. Nothing starts before the person confirms it here. */
export function FirstTaskPreview({
  actions,
  headingRef,
  preview,
  projectName,
}: {
  actions: FirstRunActions;
  headingRef?: Ref<HTMLHeadingElement>;
  preview: FirstTaskPreviewModel;
  projectName: string | null;
}) {
  const locale = useLocale();
  const { catalog, option } = preview;
  const line = firstTaskLine(option.id, locale);
  return (
    <div className="flex flex-col gap-5" data-testid="home-first-task-preview">
      <header className="flex flex-col items-start gap-1">
        <FirstRunBackButton onBack={actions.closeTask} />
        <FirstRunHeading ref={headingRef}>{option.title}</FirstRunHeading>
        {line ? <p className="text-small-body text-pretty text-muted-foreground">{line}</p> : null}
      </header>
      <FirstTaskNotices
        onCheckAgain={actions.checkAgain}
        onProvider={actions.chooseProvider}
        preview={preview}
      />
      <FirstTaskScopeCard preview={preview} projectName={projectName} />
      {option.input === "text" ? (
        <FirstTaskText onText={actions.changeText} text={preview.text} />
      ) : null}
      <FirstRunActionBar note={catalog.credit_notice}>
        <Button
          data-testid="home-first-task-run"
          disabled={!preview.canRun}
          onClick={() => actions.start(catalog, option)}
          type="button"
          variant="primary"
        >
          {preview.ended ? null : <Play aria-hidden="true" />}
          {runLabel(preview, locale)}
        </Button>
      </FirstRunActionBar>
    </div>
  );
}

function runLabel(preview: FirstTaskPreviewModel, locale: ReturnType<typeof useLocale>): string {
  if (preview.starting) return m.dashboard_first_starting({}, { locale });
  return preview.ended
    ? m.dashboard_first_try_again({}, { locale })
    : m.dashboard_first_run({}, { locale });
}
