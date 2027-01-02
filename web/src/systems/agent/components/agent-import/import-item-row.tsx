/** One item of the preview: whether it enters, why not, and its full text on request. */
import * as m from "@compozy/i18n/messages/agent";
import { useLocale } from "@compozy/i18n/react";
import { Checkbox, Disclosure } from "@compozy/ui";
import { Ban } from "@compozy/ui/icons";
import { useId } from "react";

import { isSingular } from "@/lib/plural";
import { describeSchedule } from "@/systems/automation";

import { importItemReason, importItemTitle, importKindLabel } from "../../lib/agent-import";
import type { AgentImportItem } from "../../types";

function ImportSecretLines({ count }: { count: number }) {
  const locale = useLocale();
  const shown = count.toLocaleString(locale);
  return (
    <span className="text-small-body text-muted-foreground">
      {isSingular(count, locale)
        ? m.agent_import_secret_lines_one({ count: shown }, { locale })
        : m.agent_import_secret_lines_many({ count: shown }, { locale })}
    </span>
  );
}

/** The text comes from another app, so it stays plain text. */
function ImportItemText({ item, title }: { item: AgentImportItem; title: string }) {
  const locale = useLocale();
  if (!item.text) return null;
  return (
    <Disclosure
      label={m.agent_import_full_text({}, { locale })}
      triggerProps={{ "aria-label": m.agent_import_full_text_of({ title }, { locale }) }}
    >
      {item.rule ? (
        <p className="pb-2 text-small-body wrap-anywhere text-muted-foreground">
          {m.agent_import_rule({ rule: item.rule }, { locale })}
        </p>
      ) : null}
      <pre
        aria-label={title}
        className="max-h-80 overflow-auto rounded-md bg-sunken p-3 font-mono text-mono-id wrap-anywhere whitespace-pre-wrap text-fg-2 outline-none focus-visible:shadow-focus-ring"
        role="region"
        // A long text scrolls, so the keyboard must reach it.
        // oxlint-disable-next-line jsx-a11y/no-noninteractive-tabindex
        tabIndex={0}
      >
        {item.text}
      </pre>
    </Disclosure>
  );
}

export function ImportItemRow({
  item,
  chosen,
  disabled,
  onChoose,
}: {
  item: AgentImportItem;
  chosen: boolean;
  disabled: boolean;
  onChoose: (chosen: boolean) => void;
}) {
  const locale = useLocale();
  const id = useId();
  const title = importItemTitle(item, locale);
  const reason = importItemReason(item, chosen, locale);
  return (
    <li className="flex min-w-0 items-start gap-3 px-4 py-3">
      {item.selectable ? (
        <Checkbox
          aria-describedby={reason ? `${id}-reason` : undefined}
          aria-labelledby={`${id}-title`}
          checked={chosen}
          className="mt-0.5"
          disabled={disabled}
          onCheckedChange={onChoose}
        />
      ) : (
        <Ban aria-hidden="true" className="mt-0.5 size-4 shrink-0 text-faint" />
      )}
      <div className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="flex min-w-0 flex-wrap items-baseline gap-x-2">
          <span className="text-body font-medium wrap-anywhere text-fg-strong" id={`${id}-title`}>
            {title}
          </span>
          {item.kind === "excluded" || title === importKindLabel(item, locale) ? null : (
            <span className="text-small-body text-muted-foreground">
              {importKindLabel(item, locale)}
            </span>
          )}
        </span>
        {item.schedule ? (
          <span className="text-small-body text-muted-foreground">
            {describeSchedule(item.schedule, {}, locale)}
          </span>
        ) : null}
        {reason ? (
          <span className="text-small-body text-pretty wrap-anywhere text-fg-2" id={`${id}-reason`}>
            {reason}
          </span>
        ) : null}
        {item.secret_lines > 0 ? <ImportSecretLines count={item.secret_lines} /> : null}
        <ImportItemText item={item} title={title} />
      </div>
    </li>
  );
}
