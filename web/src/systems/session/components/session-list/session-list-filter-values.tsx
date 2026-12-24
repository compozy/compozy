import * as m from "@compozy/i18n/messages/session_sidebar";
import { useLocale } from "@compozy/i18n/react";
/** The marks and values the session list's Filter facets draw in their menus and chips. */
import { KindIcon, providerKindIconRegistry, type FilterOption } from "@compozy/ui";

import { AgentMark } from "@/systems/agent/components/agent-mark";
import { useAgentIdentityView } from "@/systems/agent/hooks/use-agent-identity-view";
import { RuntimeModelFilter, runtimeModelFilterOptions } from "@/systems/runtime";

import { useSessionListModelCatalog } from "../../hooks/use-session-list-filter-sources";

export function SessionListProviderMark({ provider }: { provider: string }) {
  return (
    <KindIcon
      className="size-3.5 shrink-0"
      kind={provider}
      registry={providerKindIconRegistry}
      size="sm"
    />
  );
}

export function SessionListAgentOptionMark({ name }: { name: string }) {
  const agent = useAgentIdentityView(name);
  return <AgentMark appearance={agent.appearance} label={agent.label} quietIdle size={16} />;
}

/**
 * A chip's values, named: one or two labels in full, then "+N". The marks of the first two lead,
 * so a chip reads "Model is Opus 5.5, GPT-6.2 Sol" instead of "2 selected".
 */
export function SessionListFilterChipValues({
  values,
  options,
}: {
  values: readonly string[];
  options: readonly FilterOption<string>[];
}) {
  const locale = useLocale();

  const picked = values.map(
    value => options.find(option => option.value === value) ?? { value, label: value }
  );
  const shown = picked.slice(0, 2);
  const rest = picked.length - shown.length;
  // An option without a mark reserves no place for one, so its label starts the chip.
  const marked = shown.flatMap(option =>
    "icon" in option && option.icon ? [{ value: option.value, icon: option.icon }] : []
  );
  return (
    <span className="flex min-w-0 items-center gap-1.5">
      {marked.length > 0 ? (
        <span className="flex shrink-0 items-center gap-0.5">
          {marked.map(({ value, icon }) => (
            <span
              className="grid size-3 shrink-0 place-items-center overflow-hidden *:size-3!"
              key={value}
            >
              {icon}
            </span>
          ))}
        </span>
      ) : null}
      <span className="max-w-36 truncate">
        {shown.length === 0
          ? m.session_sidebar_select({}, { locale })
          : shown.map(option => option.label).join(", ")}
      </span>
      {rest > 0 ? <span className="shrink-0 text-subtle tabular-nums">+{rest}</span> : null}
    </span>
  );
}

/** The Model chip names its models from the catalog the picker lists. */
export function SessionListModelChipValues({ values }: { values: readonly string[] }) {
  const locale = useLocale();

  const { providers, models } = useSessionListModelCatalog();
  const options = runtimeModelFilterOptions(providers, models, values, locale).map(option => ({
    value: option.value,
    label: option.label,
    icon: <SessionListProviderMark provider={option.provider} />,
  }));
  return <SessionListFilterChipValues options={options} values={values} />;
}

export function SessionListModelFilterPanel({
  values,
  onChange,
}: {
  values: string[];
  onChange: (values: string[]) => void;
}) {
  const { providers, models } = useSessionListModelCatalog();
  return (
    <RuntimeModelFilter models={models} onChange={onChange} providers={providers} values={values} />
  );
}
