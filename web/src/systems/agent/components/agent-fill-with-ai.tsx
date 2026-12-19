import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Check, Sparkles, TriangleAlert } from "@compozy/ui/icons";

import {
  Button,
  Popover,
  PopoverContent,
  PopoverTitle,
  PopoverTrigger,
  Spinner,
  Textarea,
} from "@compozy/ui";

import {
  RuntimeSelector,
  type RuntimeModelOption,
  type RuntimeProviderOption,
  type RuntimeSelectorValue,
} from "@/systems/runtime";

import { useAgentFillWithAi } from "../hooks/use-agent-fill-with-ai";

function Message({ applied, model }: { applied: boolean; model: string }) {
  const locale = useLocale();

  const Icon = applied ? Check : TriangleAlert;
  return (
    <div className="flex items-start gap-2.5" role="status">
      <Icon
        aria-hidden="true"
        className={applied ? "mt-0.5 size-4 text-success" : "mt-0.5 size-4 text-destructive"}
      />
      <p className="min-w-0 text-small-body text-muted-foreground">
        <span className="block text-fg">
          {applied
            ? m.agent_instructions_added({}, { locale })
            : m.agent_model_couldnt_write_them({ model }, { locale })}
        </span>
        {applied
          ? m.agent_read_them_over_and_change_anything_you_like({}, { locale })
          : m.agent_nothing_was_changed_try_again_or_pick_another({}, { locale })}
      </p>
    </div>
  );
}

type FillModel = ReturnType<typeof useAgentFillWithAi>;

function FillBrief({
  fill,
  value,
  modelName,
}: {
  fill: FillModel;
  value: string;
  modelName: string;
}) {
  const locale = useLocale();

  const generating = fill.status === "generating";
  return (
    <>
      {fill.status === "failed" ? <Message applied={false} model={modelName} /> : null}
      <Textarea
        aria-label={m.agent_what_should_this_agent_do({}, { locale })}
        autoFocus
        disabled={generating}
        onChange={event => fill.setBrief(event.target.value)}
        placeholder={m.agent_what_should_this_agent_do({}, { locale })}
        rows={3}
        value={fill.brief}
      />
      {value.trim() !== "" && !generating ? (
        <p className="text-form-hint text-subtle">
          {m.agent_this_replaces_whats_written_now_you_can_undo({}, { locale })}
        </p>
      ) : null}
    </>
  );
}

function FillBriefActions({
  fill,
  providers,
  models,
}: {
  fill: FillModel;
  providers: RuntimeProviderOption[];
  models: RuntimeModelOption[];
}) {
  const locale = useLocale();

  const { status, brief, model } = fill;
  const generating = status === "generating";
  return (
    <div className="flex items-center justify-between gap-2">
      <RuntimeSelector
        disabled={generating}
        models={models}
        onChange={next => fill.setModel(next)}
        providers={providers}
        value={model}
        variant="composer"
      />
      {generating ? (
        <Button onClick={fill.stop} size="sm" type="button" variant="secondary">
          {m.agent_stop({}, { locale })}
        </Button>
      ) : (
        <Button
          disabled={brief.trim() === "" || !model.provider}
          onClick={() => void fill.start()}
          size="sm"
          type="button"
        >
          {status === "failed"
            ? m.agent_try_again({}, { locale })
            : m.agent_write_it({}, { locale })}
        </Button>
      )}
    </div>
  );
}

function FillApplied({ fill, modelName }: { fill: FillModel; modelName: string }) {
  const locale = useLocale();

  return (
    <>
      <Message applied model={modelName} />
      <div className="flex justify-end gap-2">
        <Button onClick={fill.undo} size="sm" type="button" variant="ghost">
          {m.agent_undo({}, { locale })}
        </Button>
        <Button onClick={fill.finish} size="sm" type="button">
          {m.agent_done({}, { locale })}
        </Button>
      </div>
    </>
  );
}

/** Fill with AI: describe the job, pick a model, and it writes the instructions. */
export function AgentFillWithAi({
  value,
  onChange,
  runtime,
  providers,
  models,
}: {
  value: string;
  onChange: (next: string) => void;
  runtime: RuntimeSelectorValue;
  providers: RuntimeProviderOption[];
  models: RuntimeModelOption[];
}) {
  const locale = useLocale();

  const fill = useAgentFillWithAi({ value, onChange, runtime });
  const { status, model } = fill;
  const modelName =
    models.find(option => option.id === model.model)?.name ??
    (model.model || m.agent_this_model({}, { locale }));

  return (
    <Popover onOpenChange={fill.onOpenChange} open={fill.open}>
      <PopoverTrigger
        render={
          <Button data-testid="agent-fill-with-ai" size="xs" type="button" variant="secondary" />
        }
      >
        {status === "generating" ? <Spinner aria-hidden="true" /> : <Sparkles aria-hidden="true" />}
        {m.agent_fill_with_ai({}, { locale })}
      </PopoverTrigger>
      <PopoverContent align="end" className="flex w-84 flex-col gap-3 p-3.5" sideOffset={8}>
        <PopoverTitle className="flex items-center gap-2 text-small-body font-medium text-fg">
          <Sparkles aria-hidden="true" className="size-3.5 text-muted-foreground" />
          {m.agent_fill_with_ai({}, { locale })}
        </PopoverTitle>
        {status === "applied" ? (
          <FillApplied fill={fill} modelName={modelName} />
        ) : (
          <>
            <FillBrief fill={fill} modelName={modelName} value={value} />
            <FillBriefActions fill={fill} models={models} providers={providers} />
          </>
        )}
      </PopoverContent>
    </Popover>
  );
}
