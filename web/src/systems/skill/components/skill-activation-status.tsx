import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/skill";
import { useLocale } from "@compozy/i18n/react";
import { AlertCircle } from "@compozy/ui/icons";
import * as React from "react";

import { cn, Pill, Section, type PillProps } from "@compozy/ui";

import type { SkillActivationReasonPayload, SkillPayload } from "../types";

interface SkillActivationPillProps extends Omit<PillProps, "children" | "tone"> {
  active: boolean;
}

function SkillActivationPill({ active, ...props }: SkillActivationPillProps) {
  const locale = useLocale();

  return (
    <Pill form="plain" tone={active ? "success" : "warning"} {...props}>
      <Pill.Dot />
      {active ? m.skill_active_2({}, { locale }) : m.skill_inactive({}, { locale })}
    </Pill>
  );
}

function formatMissing(missing: string[]): string {
  return missing.join(", ");
}

function formatRequiredContext(label: string, missing: string[], locale = getLocale()): string {
  const required = formatMissing(missing);
  return required === ""
    ? m.skill_label_context_unavailable({ label }, { locale })
    : m.skill_label_context_unavailable_required({ label, required }, { locale });
}

function formatMissingItems(singular: string, plural: string, missing: string[]): string {
  const label = missing.length === 1 ? singular : plural;
  return `${label}: ${formatMissing(missing)}`;
}

function formatSkillActivationReason(
  reason: SkillActivationReasonPayload,
  locale = getLocale()
): string {
  const missing = reason.missing ?? [];
  switch (reason.code) {
    case "platform_mismatch":
      return formatMissingItems(
        m.skill_required_platform({}, { locale }),
        m.skill_required_platforms({}, { locale }),
        missing
      );
    case "environment_context_unavailable":
      return formatRequiredContext(m.skill_environment({}, { locale }), missing, locale);
    case "environment_mismatch":
      return formatMissingItems(
        m.skill_required_environment({}, { locale }),
        m.skill_required_environments({}, { locale }),
        missing
      );
    case "tool_context_unavailable":
      return formatRequiredContext(m.skill_tool({}, { locale }), missing, locale);
    case "missing_tool":
      return formatMissingItems(
        m.skill_missing_tool({}, { locale }),
        m.skill_missing_tools({}, { locale }),
        missing
      );
    case "capability_context_unavailable":
      return formatRequiredContext(m.skill_capability({}, { locale }), missing, locale);
    case "missing_capability":
      return formatMissingItems(
        m.skill_missing_capability({}, { locale }),
        m.skill_missing_capabilities({}, { locale }),
        missing
      );
  }
}

interface SkillActivationReasonsProps extends React.ComponentProps<"ul"> {
  reasons: SkillActivationReasonPayload[];
  density?: "compact" | "full";
}

function SkillActivationReasons({
  reasons,
  density = "full",
  className,
  ...props
}: SkillActivationReasonsProps) {
  const locale = useLocale();

  if (reasons.length === 0) return null;

  const visibleReasons = density === "compact" ? reasons.slice(0, 1) : reasons;
  const title = reasons.map(reason => formatSkillActivationReason(reason, locale)).join("; ");

  return (
    <ul
      aria-label={m.skill_inactive_reasons({}, { locale })}
      className={cn("min-w-0", density === "full" && "flex flex-col gap-1.5", className)}
      title={title}
      {...props}
    >
      {visibleReasons.map(reason => (
        <li
          className="flex min-w-0 items-start gap-1.5 text-small-body text-warning"
          key={`${reason.gate}-${reason.code}`}
        >
          <AlertCircle aria-hidden="true" className="mt-0.5 size-3.5 shrink-0" />
          <span className={cn("min-w-0", density === "compact" ? "truncate" : "break-words")}>
            {formatSkillActivationReason(reason, locale)}
            {density === "compact" && reasons.length > 1
              ? m.skill_count_more({ count: reasons.length - 1 }, { locale })
              : null}
          </span>
        </li>
      ))}
    </ul>
  );
}

function SkillActivationSection({ skill }: { skill: SkillPayload }) {
  const locale = useLocale();

  return (
    <Section label={m.skill_activation({}, { locale })}>
      <div className="flex min-w-0 flex-col gap-2" data-testid="skill-activation-section">
        <div className="flex min-w-0 flex-wrap items-center gap-2">
          <SkillActivationPill
            active={skill.activation.active}
            data-testid="skill-detail-activation-status"
          />
          <span className="text-small-body text-muted-foreground">
            {skill.activation.active
              ? m.skill_activation_gates_are_satisfied_in_this_runtime_context({}, { locale })
              : m.skill_activation_gates_withhold_this_skill_from_agent_prompts({}, { locale })}
          </span>
        </div>
        {!skill.activation.active ? (
          <SkillActivationReasons
            data-testid="skill-detail-activation-reasons"
            reasons={skill.activation.reasons ?? []}
          />
        ) : null}
      </div>
    </Section>
  );
}

export { SkillActivationPill, SkillActivationReasons, SkillActivationSection };
export type { SkillActivationPillProps, SkillActivationReasonsProps };
