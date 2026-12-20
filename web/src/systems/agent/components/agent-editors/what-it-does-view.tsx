import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/agent_editors";
import { useLocale } from "@compozy/i18n/react";
/** S6: what the agent does, in its own words first; tone and hard limits are optional additions. */
import type { AgentAvatarState } from "@compozy/ui";

import { Button, Eyebrow, MarkdownEditor, toast } from "@compozy/ui";

import type { EditorDocument } from "../../hooks/use-editor-document";
import { describeChanges } from "../../lib/agent-frontmatter";
import type { SoulForm } from "../../lib/agent-soul-form";
import type { AgentPayload } from "../../types";
import { ConflictCard } from "./conflict-card";
import { EditorHead } from "./editor-head";
import { FileBlockNotice, ReadOnlyNotice } from "./editor-states";
import { RawFile } from "./raw-file";
import { UnsavedDock } from "./unsaved-dock";
import { NeverCard, SoundCard } from "./what-it-does-cards";

const EXAMPLES = (locale: Locale) => [
  {
    get label() {
      return m.agent_editors_keep_issues_moving({}, { locale });
    },
    body: "Look at open issues every morning. Work out what's stuck, name who can unblock it, and suggest the next step.",
  },
  {
    get label() {
      return m.agent_editors_review_pull_requests({}, { locale });
    },
    body: "Read each new pull request. Point out what could break, and say clearly when it's good to go.",
  },
  {
    get label() {
      return m.agent_editors_write_a_weekly_update({}, { locale });
    },
    body: "Every Friday, sum up what shipped this week and what's next, in a few short lines.",
  },
];

const toneLabels = {
  direct: m.agent_editors_tone_direct,
  formal: m.agent_editors_tone_formal,
  friendly: m.agent_editors_tone_friendly,
};

function toneLine(from: SoulForm, to: SoulForm, locale: Locale = getLocale()) {
  if (from.tone === to.tone && from.customTone === to.customTone) return [];
  return [
    m.agent_editors_sounds_value(
      {
        value:
          to.tone === "custom"
            ? to.customTone
            : to.tone
              ? toneLabels[to.tone]({}, { locale })
              : m.agent_editors_own_tone({}, { locale }),
      },
      { locale }
    ),
  ];
}

function changes(from: SoulForm, to: SoulForm, locale: Locale = getLocale()) {
  return [
    ...describeChanges(from.body, to.body, undefined, locale),
    ...toneLine(from, to, locale),
    ...describeChanges(from.never.join("\n"), to.never.join("\n"), 1, locale),
  ];
}

function Lines({ lines }: { lines: readonly string[] }) {
  return (
    <>
      {lines.map(line => (
        <p key={line}>{line}</p>
      ))}
    </>
  );
}

export interface AgentWhatItDoesViewProps {
  agent: AgentPayload;
  state: AgentAvatarState;
  readOnly: boolean;
  document: EditorDocument<SoulForm>;
}

function WhatItDoesConflict({
  label,
  document,
}: {
  label: string;
  document: EditorDocument<SoulForm>;
}) {
  const locale = useLocale();

  const { form, raw, baseline, conflict } = document;
  if (!conflict) return null;
  return (
    <ConflictCard
      agentLabel={label}
      mine={
        <Lines
          lines={
            raw === null
              ? changes(baseline.form, form, locale)
              : [m.agent_editors_your_edits_to_the_file({}, { locale })]
          }
        />
      }
      onKeepMine={() => void document.save()}
      onUseTheirs={() => {
        document.chooseTheirs();
        toast.message(m.agent_editors_using_label_s_version({ label }, { locale }));
      }}
      theirs={
        <Lines
          lines={
            conflict.block
              ? [m.agent_editors_changes_the_file_in_a_way_this_page({}, { locale })]
              : changes(baseline.form, conflict.form, locale)
          }
        />
      }
      title={m.agent_editors_label_changed_this_while_you_were_editing({ label }, { locale })}
    />
  );
}

function ExampleStarters({ onPick }: { onPick: (body: string) => void }) {
  const locale = useLocale();

  return (
    <div className="flex flex-wrap items-center gap-2">
      <Eyebrow>{m.agent_editors_start_from_an_example({}, { locale })}</Eyebrow>
      {EXAMPLES(locale).map(example => (
        <Button
          key={example.label}
          onClick={() => onPick(example.body)}
          size="sm"
          type="button"
          variant="secondary"
        >
          {example.label}
        </Button>
      ))}
    </div>
  );
}

function WhatItDoesForm({
  agent,
  label,
  readOnly,
  document,
}: Pick<AgentWhatItDoesViewProps, "agent" | "readOnly" | "document"> & { label: string }) {
  const locale = useLocale();

  const { form, raw, baseline, problem } = document;
  const patch = (next: Partial<SoulForm>) => document.setForm({ ...form, ...next });
  const locked = readOnly || raw !== null;
  return (
    <div className="grid grid-cols-1 items-start gap-4 @4xl/editor:grid-cols-[minmax(0,1fr)_21rem] @4xl/editor:gap-5">
      <div className="flex min-w-0 flex-col gap-4">
        <MarkdownEditor
          aria-label={m.agent_editors_instructions({}, { locale })}
          autoFocus={baseline.missing === true && !readOnly}
          className="bg-card"
          contentClassName="min-h-96 px-4 py-3 text-body leading-relaxed"
          disabled={locked}
          height="tall"
          onValueChange={body => patch({ body })}
          placeholder={m.agent_editors_tell_label_what_you_want_it_to_do({ label }, { locale })}
          value={form.body}
        />
        {form.body === "" && !readOnly ? (
          <ExampleStarters onPick={body => patch({ body })} />
        ) : null}
        <RawFile
          defaultOpen={Boolean(problem)}
          error={problem}
          note={
            form.kept.tags.length > 0
              ? m.agent_editors_tags_value({ value: String(form.kept.tags.join(", ")) }, { locale })
              : undefined
          }
          onChange={document.setRaw}
          readOnly={readOnly}
          value={document.source}
        />
      </div>
      <div className="flex min-w-0 flex-col gap-4">
        <SoundCard agent={agent} disabled={locked} form={form} onChange={patch} />
        <NeverCard disabled={locked} items={form.never} onChange={never => patch({ never })} />
      </div>
    </div>
  );
}

export function AgentWhatItDoesView({
  agent,
  state,
  readOnly,
  document,
}: AgentWhatItDoesViewProps) {
  const locale = useLocale();

  const { block, problem } = document;
  const label = agent.label || agent.name;
  return (
    <div className="@container/editor flex min-w-0 flex-col gap-6 py-2">
      <EditorHead
        agent={agent}
        state={state}
        subtitle={agent.description}
        title={m.agent_editors_instructions({}, { locale })}
      />
      {readOnly ? <ReadOnlyNotice agent={agent} /> : null}
      <WhatItDoesConflict document={document} label={label} />
      {block ? (
        <>
          <FileBlockNotice block={block} />
          <RawFile
            defaultOpen
            error={problem}
            onChange={document.setRaw}
            readOnly={readOnly}
            value={document.source}
          />
        </>
      ) : (
        <WhatItDoesForm agent={agent} document={document} label={label} readOnly={readOnly} />
      )}
      {readOnly ? null : (
        <UnsavedDock
          blocked={problem ? m.agent_editors_fix_the_file_first({}, { locale }) : undefined}
          count={document.changes}
          onDiscard={document.discard}
          onSave={() => void document.save()}
          saving={document.saving}
        />
      )}
    </div>
  );
}
