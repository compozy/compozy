import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** The agent saved while the person was editing: both versions, side by side, and one choice. */
import { CircleAlert } from "@compozy/ui/icons";
import type { ReactNode } from "react";

import { Button, Eyebrow } from "@compozy/ui";

import { EditorCard } from "./rich-controls";

function Version({
  name,
  action,
  onChoose,
  children,
}: {
  name: string;
  action: string;
  onChoose: () => void;
  children: ReactNode;
}) {
  return (
    <div className="flex min-w-0 flex-col gap-3 rounded-md bg-sunken p-4">
      <Eyebrow>{name}</Eyebrow>
      <div className="min-w-0 flex-1 text-small-body leading-relaxed text-fg-2">{children}</div>
      <Button onClick={onChoose} size="sm" type="button" variant="secondary">
        {action}
      </Button>
    </div>
  );
}

export function ConflictCard({
  agentLabel,
  title,
  mine,
  theirs,
  onKeepMine,
  onUseTheirs,
}: {
  agentLabel: string;
  title: string;
  mine: ReactNode;
  theirs: ReactNode;
  onKeepMine: () => void;
  onUseTheirs: () => void;
}) {
  const locale = useLocale();

  return (
    <EditorCard className="gap-4">
      <div className="flex items-start gap-3">
        <CircleAlert aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-warning" />
        <div className="flex min-w-0 flex-col gap-0.5">
          <h2 className="text-item-title font-medium text-fg">{title}</h2>
          <p className="text-small-body text-muted-foreground">
            {m.agent_editors_nothing_is_lost_yet_pick_the_version_you({}, { locale })}
          </p>
        </div>
      </div>
      <div className="grid grid-cols-2 gap-3">
        <Version
          action={m.agent_editors_keep_mine({}, { locale })}
          name={m.agent_editors_your_version({}, { locale })}
          onChoose={onKeepMine}
        >
          {mine}
        </Version>
        <Version
          action={m.agent_editors_use_theirs({}, { locale })}
          name={m.agent_editors_agent_label_s_version({ agent_label: agentLabel }, { locale })}
          onChoose={onUseTheirs}
        >
          {theirs}
        </Version>
      </div>
    </EditorCard>
  );
}
