import type { ReactNode } from "react";
import { useLocale } from "@compozy/i18n/react";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/settings_forms";
import * as shell from "@compozy/i18n/messages/shell_core";
import * as mcp from "@compozy/i18n/messages/settings_mcp";
import { Button, Pill, Spinner } from "@compozy/ui";
import {
  SettingRow,
  SettingsGroup,
  SettingsApiError,
  useProjectApprovals,
} from "@/systems/settings";

function kindLabel(kind: string, locale: Locale) {
  switch (kind) {
    case "agent":
      return m.settings_forms_kind_agent({}, { locale });
    case "hook":
      return m.settings_forms_kind_hook({}, { locale });
    case "permissions":
      return m.settings_forms_kind_permissions({}, { locale });
    case "provider":
      return m.settings_forms_kind_provider({}, { locale });
    case "role":
      return m.settings_forms_kind_role({}, { locale });
    default:
      return kind;
  }
}

// A fallback chain can use the same provider and command more than once.
function keyedDetails(details: readonly { field: string; value: string }[]) {
  const occurrences = new Map<string, number>();
  return details.map(detail => {
    const occurrence = occurrences.get(detail.field) ?? 0;
    occurrences.set(detail.field, occurrence + 1);
    return { ...detail, key: JSON.stringify([detail.field, occurrence]) };
  });
}

export function ProjectApprovals({
  openAll,
  fallback = null,
}: {
  openAll?: () => void;
  fallback?: ReactNode;
}) {
  const review = useProjectApprovals();
  const locale = useLocale();
  const { project, profile, data, error, isLoading, failure } = review;
  if (!project) return fallback;
  const items = (data ?? []).filter(item => !openAll || item.kind === "hook");
  if (openAll && !isLoading && !error && !failure && items.length === 0) return fallback;
  return (
    <SettingsGroup
      title={
        openAll
          ? m.settings_forms_project_hooks({ project }, { locale })
          : m.settings_forms_project_approvals({ project, profile }, { locale })
      }
      description={items.length ? m.settings_forms_approval_immediate({}, { locale }) : undefined}
      action={
        openAll ? (
          <Button variant="quiet" size="sm" onClick={openAll}>
            {m.settings_forms_view_approvals({}, { locale })}
          </Button>
        ) : null
      }
      data-testid="project-approvals"
    >
      <ApprovalStatusRows review={review} empty={items.length === 0} />
      {items.map(item => (
        <ProjectDeclarationRow
          key={item.id + item.digest}
          item={item}
          disabled={review.pending || Boolean(error)}
          onChange={review.change}
        />
      ))}
    </SettingsGroup>
  );
}

type ApprovalReview = ReturnType<typeof useProjectApprovals>;

function ApprovalStatusRows({ review, empty }: { review: ApprovalReview; empty: boolean }) {
  const locale = useLocale();
  const { isLoading, error, failure } = review;
  const changed =
    failure instanceof SettingsApiError && failure.code === "project_declaration_changed";
  return (
    <>
      {isLoading ? (
        <SettingRow
          label={<span role="status">{m.settings_forms_loading_approvals({}, { locale })}</span>}
          control={<Spinner />}
        />
      ) : null}
      {error ? (
        <SettingRow
          label={
            <span role="alert">
              {error instanceof SettingsApiError
                ? error.message
                : shell.shell_core_read_approvals({}, { locale })}
            </span>
          }
          control={
            <Button size="sm" variant="neutral" onClick={() => void review.retry()}>
              {m.settings_forms_retry({}, { locale })}
            </Button>
          }
        />
      ) : null}
      {failure ? (
        <div className="px-4 py-3 text-form-label text-destructive" role="alert">
          {changed
            ? m.settings_forms_review_changed({}, { locale })
            : failure instanceof SettingsApiError
              ? failure.message
              : m.settings_forms_approval_error({}, { locale })}
        </div>
      ) : null}
      {!isLoading && !error && empty ? (
        <SettingRow label={m.settings_forms_no_declarations({}, { locale })} />
      ) : null}
    </>
  );
}

function ProjectDeclarationRow({
  item,
  disabled,
  onChange,
}: {
  item: NonNullable<ApprovalReview["data"]>[number];
  disabled: boolean;
  onChange: ApprovalReview["change"];
}) {
  const locale = useLocale();
  const approved = item.state === "approved";
  return (
    <SettingRow
      label={
        <span className="flex flex-wrap items-center gap-2">
          <span>
            {kindLabel(item.kind, locale)} · {item.name}
          </span>
          <Pill form="plain" tone={approved ? "neutral" : "warning"}>
            <Pill.Dot />
            {approved
              ? m.settings_forms_approved({}, { locale })
              : mcp.settings_mcp_waiting_for_approval({}, { locale })}
          </Pill>
        </span>
      }
      description={
        <div className="flex flex-col gap-1">
          <span>{item.source}</span>
          {keyedDetails(item.details).map(({ key, field, value }) => (
            <code className="min-w-0 font-mono whitespace-pre-wrap wrap-anywhere text-fg" key={key}>
              {field} = {value}
            </code>
          ))}
          {!approved ? (
            <span>
              {item.active
                ? m.settings_forms_approval_active({}, { locale })
                : m.settings_forms_approval_inactive({}, { locale })}
            </span>
          ) : null}
        </div>
      }
      control={
        <Button
          disabled={disabled}
          onClick={() => onChange(item)}
          variant={approved ? "quiet" : "neutral"}
          size="sm"
        >
          {approved
            ? m.settings_forms_revoke({}, { locale })
            : mcp.settings_mcp_allow({}, { locale })}
        </Button>
      }
    />
  );
}
