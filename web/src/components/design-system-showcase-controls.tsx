import * as m from "@compozy/i18n/messages/design_showcase";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import {
  Button,
  ButtonGroup,
  ConnectionIndicator,
  Eyebrow,
  Field,
  FieldDescription,
  FieldLabel,
  Input,
  InputGroup,
  InputGroupAddon,
  InputGroupInput,
  InputGroupText,
  Kbd,
  KbdGroup,
  Label,
  Metric,
  NativeSelect,
  NativeSelectOption,
  Pill,
  PillGroup,
  Progress,
  ProgressLabel,
  ProgressValue,
  SearchInput,
  Section,
  Select,
  SelectContent,
  SelectItem,
  StateGlyph,
  type StateGlyphState,
  SelectTrigger,
  SelectValue,
  Separator,
  SkeletonRegion,
  SkeletonText,
  Spinner,
  Switch,
  Textarea,
  ToggleGroup,
  ToggleGroupItem,
} from "@compozy/ui";
import { PlusIcon, SearchIcon } from "@compozy/ui/icons";

import { SectionLink } from "./design-system-showcase-section-link";
import { sectionById } from "./design-system-showcase-sections";

export function ButtonsAndPillsSection() {
  const locale = useLocale();

  const [pillFilter, setPillFilter] = useState("active");
  return (
    <Section
      id="buttons"
      data-testid="section-buttons"
      label={
        <SectionLink section={sectionById("buttons", locale)}>
          {m.design_showcase_buttons_pills({}, { locale })}
        </SectionLink>
      }
      right={
        <Pill mono tone="neutral">
          {m.design_showcase_action({}, { locale })}
        </Pill>
      }
    >
      <div className="flex flex-col gap-6 pt-4">
        <div className="flex flex-wrap items-center gap-3">
          <Button>{m.design_showcase_primary({}, { locale })}</Button>
          <Button variant="outline">{m.design_showcase_outline({}, { locale })}</Button>
          <Button variant="ghost">{m.design_showcase_ghost({}, { locale })}</Button>
          <Button variant="secondary">{m.design_showcase_secondary({}, { locale })}</Button>
          <Button variant="destructive">{m.design_showcase_destructive({}, { locale })}</Button>
          <Button variant="link">{m.design_showcase_link({}, { locale })}</Button>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <Button size="xs">XS</Button>
          <Button size="sm">{m.design_showcase_small({}, { locale })}</Button>
          <Button>{m.design_showcase_default({}, { locale })}</Button>
          <Button size="lg">{m.design_showcase_large({}, { locale })}</Button>
          <Button size="icon" aria-label={m.design_showcase_icon_action({}, { locale })}>
            <PlusIcon />
          </Button>
        </div>
        <div className="flex flex-wrap items-center gap-4">
          <ButtonGroup>
            <Button variant="outline">{m.design_showcase_day({}, { locale })}</Button>
            <Button variant="outline">{m.design_showcase_week({}, { locale })}</Button>
            <Button variant="outline">{m.design_showcase_month({}, { locale })}</Button>
          </ButtonGroup>
          <KbdGroup>
            <Kbd>⌘</Kbd>
            <Kbd>K</Kbd>
          </KbdGroup>
        </div>
        <div className="flex flex-wrap items-center gap-3">
          <Pill tone="neutral">{m.design_showcase_neutral({}, { locale })}</Pill>
          <Pill tone="attn">{m.design_showcase_needs_you({}, { locale })}</Pill>
          <Pill tone="success">{m.design_showcase_stable({}, { locale })}</Pill>
          <Pill tone="warning">{m.design_showcase_pending({}, { locale })}</Pill>
          <Pill tone="destructive">{m.design_showcase_error({}, { locale })}</Pill>
          <Pill tone="info">{m.design_showcase_info({}, { locale })}</Pill>
        </div>
        <PillGroup
          value={pillFilter}
          onChange={setPillFilter}
          items={[
            { label: m.design_showcase_active({}, { locale }), value: "active", badge: 3 },
            { label: m.design_showcase_queued({}, { locale }), value: "queued" },
            { label: m.design_showcase_done({}, { locale }), value: "done", badge: 12 },
            {
              label: m.design_showcase_archived({}, { locale }),
              value: "archived",
              disabled: true,
            },
          ]}
        />
      </div>
    </Section>
  );
}

export function InputsAndSearchSection() {
  const locale = useLocale();

  const [textareaValue, setTextareaValue] = useState<string>();
  const exampleText = m.design_showcase_multiline_textarea_geist_14px_1_6_leading({}, { locale });

  return (
    <Section
      id="inputs"
      data-testid="section-inputs"
      label={
        <SectionLink section={sectionById("inputs", locale)}>
          {m.design_showcase_inputs_search({}, { locale })}
        </SectionLink>
      }
      right={<Pill mono>{m.design_showcase_form_primitives({}, { locale })}</Pill>}
    >
      <div className="grid gap-6 pt-4 @2xl/showcase:grid-cols-2">
        <Field>
          <FieldLabel htmlFor="showcase-name">
            {m.design_showcase_display_name({}, { locale })}
          </FieldLabel>
          <Input
            id="showcase-name"
            placeholder={m.design_showcase_e_g_compozy_core({}, { locale })}
          />
          <FieldDescription>
            {m.design_showcase_used_across_session_headers_and_agent_metadata({}, { locale })}
          </FieldDescription>
        </Field>
        <Field>
          <FieldLabel htmlFor="showcase-notes">
            {m.design_showcase_notes({}, { locale })}
          </FieldLabel>
          <Textarea
            id="showcase-notes"
            rows={3}
            value={textareaValue ?? exampleText}
            onChange={event => setTextareaValue(event.target.value)}
          />
        </Field>
        <Field>
          <FieldLabel htmlFor="showcase-agent">
            {m.design_showcase_agent({}, { locale })}
          </FieldLabel>
          <Select defaultValue="claude">
            <SelectTrigger id="showcase-agent">
              <SelectValue placeholder={m.design_showcase_select_an_agent({}, { locale })} />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="claude">Claude Code</SelectItem>
              <SelectItem value="codex">Codex CLI</SelectItem>
              <SelectItem value="gemini">Gemini CLI</SelectItem>
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor="showcase-env">
            {m.design_showcase_environment({}, { locale })}
          </FieldLabel>
          <NativeSelect id="showcase-env" defaultValue="dev">
            <NativeSelectOption value="dev">
              {m.design_showcase_development({}, { locale })}
            </NativeSelectOption>
            <NativeSelectOption value="stage">
              {m.design_showcase_staging({}, { locale })}
            </NativeSelectOption>
            <NativeSelectOption value="prod">
              {m.design_showcase_production({}, { locale })}
            </NativeSelectOption>
          </NativeSelect>
        </Field>
        <InputGroup>
          <InputGroupAddon align="inline-start">
            <SearchIcon className="size-3.5" />
          </InputGroupAddon>
          <InputGroupInput placeholder={m.design_showcase_filter_sessions({}, { locale })} />
          <InputGroupAddon align="inline-end">
            <InputGroupText>
              <Kbd>⌘</Kbd>
              <Kbd>F</Kbd>
            </InputGroupText>
          </InputGroupAddon>
        </InputGroup>
        <SearchInput
          placeholder={m.design_showcase_search_skills({}, { locale })}
          kbd={
            <KbdGroup>
              <Kbd>⌘</Kbd>
              <Kbd>K</Kbd>
            </KbdGroup>
          }
        />
        <div className="flex flex-col gap-3">
          <Label>{m.design_showcase_toggle_group({}, { locale })}</Label>
          <ToggleGroup defaultValue={["tasks"]}>
            <ToggleGroupItem value="tasks" aria-label={m.design_showcase_tasks({}, { locale })}>
              {m.design_showcase_tasks({}, { locale })}
            </ToggleGroupItem>
            <ToggleGroupItem
              value="sessions"
              aria-label={m.design_showcase_sessions({}, { locale })}
            >
              {m.design_showcase_sessions({}, { locale })}
            </ToggleGroupItem>
            <ToggleGroupItem value="skills" aria-label={m.design_showcase_skills({}, { locale })}>
              {m.design_showcase_skills({}, { locale })}
            </ToggleGroupItem>
          </ToggleGroup>
        </div>
        <div className="flex items-center gap-3">
          <Switch defaultChecked id="showcase-switch" />
          <Label htmlFor="showcase-switch">
            {m.design_showcase_autostart_agents_on_boot({}, { locale })}
          </Label>
        </div>
      </div>
    </Section>
  );
}

// Mint ring = in progress, dashed = queued, filled mint check = done, amber = needs you.
const STATE_GLYPH_DEMO: ReadonlyArray<readonly [StateGlyphState, typeof m.design_showcase_idle]> = [
  ["running", m.design_showcase_in_progress],
  ["queued", m.design_showcase_queued],
  ["delegated", m.design_showcase_awaiting_child],
  ["done", m.design_showcase_done],
  ["attention", m.design_showcase_needs_you],
  ["failed", m.design_showcase_failed],
  ["stopped", m.design_showcase_stopped],
  ["idle", m.design_showcase_idle],
];

export function StatusAndMetricSection() {
  const locale = useLocale();

  return (
    <Section
      id="status"
      data-testid="section-status"
      label={
        <SectionLink section={sectionById("status", locale)}>
          {m.design_showcase_status_metric_monobadge({}, { locale })}
        </SectionLink>
      }
      right={
        <Pill mono tone="info">
          {m.design_showcase_signal({}, { locale })}
        </Pill>
      }
    >
      <div className="grid gap-3 pt-4 @3xl/showcase:grid-cols-3">
        <Metric label={m.design_showcase_active_sessions({}, { locale })} value="12" detail="+3" />
        <Metric
          label={m.design_showcase_throughput({}, { locale })}
          value="248"
          subtext={m.design_showcase_messages_minute_across_all_workspaces({}, { locale })}
          tone="success"
        />
        <Metric
          label={m.design_showcase_error_rate({}, { locale })}
          value={(0.004).toLocaleString(locale, { style: "percent", maximumFractionDigits: 1 })}
          subtext={m.design_showcase_last_24h_within_slo({}, { locale })}
          tone="warning"
        />
      </div>
      <div className="flex flex-wrap items-center gap-4 pt-4">
        <div className="inline-flex items-center gap-2">
          <Pill.Dot tone="success" />
          <span className="text-small-body text-muted-foreground">
            {m.design_showcase_connected({}, { locale })}
          </span>
        </div>
        <div className="inline-flex items-center gap-2">
          <Pill.Dot tone="warning" pulse />
          <span className="text-small-body text-muted-foreground">
            {m.design_showcase_connecting({}, { locale })}
          </span>
        </div>
        <div className="inline-flex items-center gap-2">
          <Pill.Dot tone="destructive" />
          <span className="text-small-body text-muted-foreground">
            {m.design_showcase_disconnected({}, { locale })}
          </span>
        </div>
        <ConnectionIndicator status="connected" />
        <ConnectionIndicator status="connecting" />
        <ConnectionIndicator status="disconnected" />
      </div>
      <div className="flex flex-wrap items-center gap-2 pt-4">
        <Pill mono tone="neutral">
          id_01HQ…
        </Pill>
        <Pill mono tone="neutral">
          {m.design_showcase_idle_lower({}, { locale })}
        </Pill>
        <Pill mono tone="success">
          {m.design_showcase_running({}, { locale })}
        </Pill>
        <Pill mono tone="success">
          {m.design_showcase_done_9({}, { locale })}
        </Pill>
        <Pill mono tone="warning">
          {m.design_showcase_partial({}, { locale })}
        </Pill>
        <Pill mono tone="destructive">
          {m.design_showcase_error_9({}, { locale })}
        </Pill>
        <Pill mono tone="info">
          {m.design_showcase_info_9({}, { locale })}
        </Pill>
      </div>
      <div className="flex flex-wrap items-center gap-4 pt-4" data-testid="showcase-state-glyphs">
        {STATE_GLYPH_DEMO.map(([state, label]) => (
          <div key={state} className="inline-flex items-center gap-2">
            <StateGlyph state={state} />
            <span className="text-small-body text-muted-foreground">{label({}, { locale })}</span>
          </div>
        ))}
      </div>
      <div className="flex flex-col gap-3 pt-6">
        <div className="flex flex-wrap items-center gap-4">
          <Spinner className="size-4 text-success" />
          <SkeletonRegion
            className="w-40"
            label={m.design_showcase_loading_example({}, { locale })}
          >
            <SkeletonText className="text-small-body" lines={2} />
          </SkeletonRegion>
          <Separator orientation="vertical" className="h-6" />
          <Eyebrow className="text-subtle">
            {m.design_showcase_spinners_skeletons_separators({}, { locale })}
          </Eyebrow>
        </div>
        <Progress value={64} data-testid="showcase-progress">
          <ProgressLabel>{m.design_showcase_skill_index_rebuild({}, { locale })}</ProgressLabel>
          <ProgressValue />
        </Progress>
      </div>
    </Section>
  );
}
