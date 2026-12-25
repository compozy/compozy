import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Check } from "@compozy/ui/icons";

import {
  Button,
  Eyebrow,
  Field,
  FieldError,
  FieldLabel,
  Input,
  MarkdownEditor,
  StreamMarkdown,
  cn,
} from "@compozy/ui";

import type { RuntimeModelOption, RuntimeProviderOption } from "@/systems/runtime";

import type { AgentCreateNameIssue } from "../hooks/use-agent-create-view-state";
import { agentCreateAppearance, type AgentCreateDialogDraft } from "../lib/agent-create-draft";
import {
  AGENT_INSTRUCTION_TEMPLATES,
  isStarterText,
  type AgentInstructionTemplate,
} from "../lib/agent-instruction-templates";
import { AgentAvatarChooser } from "./agent-avatar-chooser";
import { AgentFillWithAi } from "./agent-fill-with-ai";
import { AgentMark } from "./agent-mark";

const INLINE_FIELD =
  "-ml-2.5 h-auto w-[calc(100%+0.625rem)] border-transparent bg-transparent px-2.5 shadow-none hover:bg-hover focus-visible:border-transparent focus-visible:bg-hover focus-visible:shadow-none";

function NameMessage({
  issue,
  onUse,
}: {
  issue: AgentCreateNameIssue;
  onUse: (name: string) => void;
}) {
  const locale = useLocale();

  if (!issue) return null;
  if (issue.kind === "no-letters") {
    return (
      <FieldError data-testid="agent-create-name-error">
        {m.agent_add_at_least_one_letter_or_number_to({}, { locale })}
      </FieldError>
    );
  }
  return (
    <div className="flex items-center gap-2">
      <FieldError data-testid="agent-create-name-error">
        {m.agent_you_already_have_an_agent_with_this_name({}, { locale })}
      </FieldError>
      <Button onClick={() => onUse(issue.suggestion)} size="xs" type="button" variant="secondary">
        {m.agent_use({}, { locale })}
        {issue.suggestion}
      </Button>
    </div>
  );
}

export function AgentCreateIdentity({
  draft,
  issue,
  onChange,
}: {
  draft: AgentCreateDialogDraft;
  issue: AgentCreateNameIssue;
  onChange: (patch: Partial<AgentCreateDialogDraft>) => void;
}) {
  const locale = useLocale();

  return (
    <div className="flex items-start gap-5 @max-sm/agent-create:flex-col @max-sm/agent-create:items-stretch @max-sm/agent-create:gap-3">
      <AgentAvatarChooser
        appearance={agentCreateAppearance(draft)}
        name={draft.displayName}
        onChange={appearance => onChange({ appearance })}
      />
      {/* The name message goes into the space below the fields, so nothing moves while you type. */}
      <div className="flex min-w-0 flex-1 flex-col gap-1 @sm/agent-create:-mb-3 @sm/agent-create:pt-4">
        <Input
          aria-invalid={issue ? true : undefined}
          aria-label={m.agent_name({}, { locale })}
          autoFocus
          className={cn(
            INLINE_FIELD,
            "py-1.5 text-ui-title-lg leading-normal font-medium placeholder:text-subtle"
          )}
          data-testid="agent-create-name"
          maxLength={80}
          onChange={event => onChange({ displayName: event.target.value })}
          placeholder={m.agent_name_your_agent({}, { locale })}
          value={draft.displayName}
        />
        <Input
          aria-label={m.agent_what_it_does({}, { locale })}
          className={cn(INLINE_FIELD, "py-1 text-body text-fg-2 placeholder:text-subtle")}
          data-testid="agent-create-description"
          maxLength={280}
          onChange={event => onChange({ description: event.target.value })}
          placeholder={m.agent_what_does_it_do({}, { locale })}
          value={draft.description}
        />
        <NameMessage issue={issue} onUse={displayName => onChange({ displayName, name: "" })} />
      </div>
    </div>
  );
}

export function AgentCreateIdentityRead({ draft }: { draft: AgentCreateDialogDraft }) {
  return (
    <div className="flex items-center gap-5 @max-sm/agent-create:flex-col @max-sm/agent-create:items-stretch @max-sm/agent-create:gap-3">
      <div className="grid size-28 shrink-0 place-items-center">
        <AgentMark
          appearance={agentCreateAppearance(draft)}
          label={draft.displayName}
          quietIdle
          size={92}
        />
      </div>
      <div className="flex min-w-0 flex-col gap-1">
        <h2 className="wrap-anywhere text-ui-title-lg leading-normal font-medium text-fg">
          {draft.displayName}
        </h2>
        <p className="text-body text-fg-2">{draft.description}</p>
      </div>
    </div>
  );
}

/** Words someone wrote stay: a starting point joins them instead of replacing them. */
function withTemplate(current: string, body: string) {
  const own =
    current.trim() !== "" &&
    !AGENT_INSTRUCTION_TEMPLATES.some(item => isStarterText(item.body, current));
  return own ? `${current}\n\n${body}` : body;
}

const EVERYDAY_TEMPLATES = AGENT_INSTRUCTION_TEMPLATES.filter(item => item.group === "Everyday");
const DEVELOPER_TEMPLATES = AGENT_INSTRUCTION_TEMPLATES.filter(item => item.group === "Developer");

function TemplateGroup({
  heading,
  templates,
  value,
  onSelect,
}: {
  heading: string;
  templates: readonly AgentInstructionTemplate[];
  value: string;
  onSelect: (template: AgentInstructionTemplate) => void;
}) {
  const locale = useLocale();
  return (
    <div className="flex flex-col gap-2">
      <Eyebrow className="text-subtle">{heading}</Eyebrow>
      <div className="flex flex-wrap gap-1.5">
        {templates.map(template => {
          const active = isStarterText(template.body, value);
          return (
            <Button
              aria-pressed={active}
              className={cn(active && "bg-selected text-fg-strong shadow-inset-strong")}
              key={template.id}
              onClick={() => onSelect(template)}
              size="xs"
              type="button"
              variant="secondary"
            >
              {active ? <Check aria-hidden="true" className="size-3" /> : null}
              {template.label({}, { locale })}
            </Button>
          );
        })}
      </div>
    </div>
  );
}

export function AgentCreateInstructions({
  draft,
  error,
  onChange,
  onSelectTemplate,
  providers,
  models,
}: {
  draft: AgentCreateDialogDraft;
  error?: string;
  onChange: (next: string) => void;
  onSelectTemplate?: (template: AgentInstructionTemplate, nextPrompt: string) => void;
  providers: RuntimeProviderOption[];
  models: RuntimeModelOption[];
}) {
  const locale = useLocale();

  const value = draft.prompt;
  const activeTemplate = AGENT_INSTRUCTION_TEMPLATES.find(item => isStarterText(item.body, value));
  const handleSelect = (template: AgentInstructionTemplate) => {
    const nextPrompt = withTemplate(value, template.body({}, { locale }));
    if (onSelectTemplate) onSelectTemplate(template, nextPrompt);
    else onChange(nextPrompt);
  };
  return (
    <div className="flex flex-[1_0_auto] flex-col gap-5">
      <div className="flex flex-col gap-3" data-testid="agent-create-templates">
        <TemplateGroup
          heading={m.agent_everyday_starters({}, { locale })}
          onSelect={handleSelect}
          templates={EVERYDAY_TEMPLATES}
          value={value}
        />
        <TemplateGroup
          heading={m.agent_developer_starters({}, { locale })}
          onSelect={handleSelect}
          templates={DEVELOPER_TEMPLATES}
          value={value}
        />
      </div>
      <Field className="flex-[1_0_auto]" data-invalid={Boolean(error)}>
        <div className="flex flex-wrap items-center justify-between gap-x-4 gap-y-2">
          <FieldLabel
            id="agent-create-prompt-label"
            // A label names and focuses a form control only, and the editor is not one.
            onClick={() => document.getElementById("agent-create-prompt")?.focus()}
          >
            {m.agent_instructions({}, { locale })}
          </FieldLabel>
          <div className="flex flex-wrap items-center gap-2">
            {activeTemplate ? (
              <span className="text-eyebrow text-subtle">
                {m.agent_suggested_schedule({}, { locale })}
                {activeTemplate.scheduleHint({}, { locale })}
              </span>
            ) : null}
            <AgentFillWithAi
              models={models}
              onChange={onChange}
              providers={providers}
              runtime={{
                provider: draft.provider,
                model: draft.model,
                reasoning_effort: draft.reasoningEffort,
              }}
              value={value}
            />
          </div>
        </div>
        <MarkdownEditor
          aria-describedby={error ? "agent-create-prompt-error" : undefined}
          aria-invalid={Boolean(error)}
          aria-labelledby="agent-create-prompt-label"
          className="min-h-60 flex-1 [&>div:last-child]:max-h-none [&>div:last-child]:flex-1"
          contentClassName="min-h-48"
          data-testid="agent-create-prompt"
          id="agent-create-prompt"
          onValueChange={onChange}
          placeholder={m.agent_write_it_the_way_youd_brief_a_new({}, { locale })}
          value={value}
        />
        <FieldError id="agent-create-prompt-error">{error}</FieldError>
      </Field>
    </div>
  );
}

export function AgentCreateInstructionsRead({ value }: { value: string }) {
  const locale = useLocale();

  return (
    <section className="flex flex-col gap-2">
      <h3 className="text-form-label text-muted-foreground">
        {m.agent_instructions({}, { locale })}
      </h3>
      <div className="rounded-md bg-sunken p-4 text-small-body text-fg">
        <StreamMarkdown>{value}</StreamMarkdown>
      </div>
    </section>
  );
}
