import * as m from "@compozy/i18n/messages/ui_content";
import { useLocale } from "@compozy/i18n/react";
/**
 * `draft` node (AffectUI `email-draft-clean.tsx`): agent-written email, post, or message. Shows
 * hairline fields (`To`, `Subject`), a variant switch, and the markdown body. `ComponentBlock`
 * owns the selected variant, so sibling `copy`/`prompt_session` actions with
 * `content: "$active_draft"` use the same variant. The body swaps without motion.
 */
import { Markdown } from "../../markdown";
import { PillGroup } from "../../pill-group";
import { useBlockDraft } from "../hooks/use-block-context";
import type { DraftNode } from "../types";

const KIND_LABELS = {
  email: m.ui_content_email_draft,
  post: m.ui_content_post_draft,
  message: m.ui_content_message_draft,
} satisfies Record<DraftNode["props"]["kind"], () => string>;

export function DraftNodeView({ kind, fields = [], body, variants = [] }: DraftNode["props"]) {
  const locale = useLocale();
  const { selectedId, select } = useBlockDraft();
  const active = variants.find(variant => variant.id === selectedId) ?? variants[0];
  const shownBody = active?.body ?? body;
  const switchable = variants.length > 1;

  return (
    <div
      className="flex min-w-0 flex-col overflow-hidden rounded-md bg-surface-2/40 shadow-hairline-inset"
      data-kind={kind}
      data-slot="component-block-draft"
    >
      {fields.length > 0 || switchable ? (
        <div className="flex flex-col gap-2 border-b border-line-soft px-3.5 py-2.5">
          {switchable ? (
            <div className="flex flex-wrap items-center justify-between gap-2">
              <span className="text-eyebrow font-medium text-subtle">
                {KIND_LABELS[kind]({}, { locale })}
              </span>
              {/* The header tint is surface-2, the PillGroup's own active plate. The active
                  variant steps up to `selected` so the choice reads as a neutral plate. */}
              <PillGroup
                aria-label={m.ui_content_draft_variant({}, { locale })}
                className="*:data-[active=true]:bg-selected *:data-[active=true]:text-fg-strong"
                data-slot="component-block-draft-variants"
                items={variants.map(variant => ({ value: variant.id, label: variant.label }))}
                onChange={select}
                size="sm"
                value={active?.id ?? ""}
              />
            </div>
          ) : null}

          {fields.length > 0 ? (
            <dl className="m-0 grid gap-y-1">
              {fields.map(field => (
                <div
                  className="grid grid-cols-[minmax(56px,auto)_minmax(0,1fr)] items-baseline gap-x-3 text-meta leading-5"
                  key={`${field.label}:${field.value}`}
                >
                  <dt className="truncate text-subtle">{field.label}</dt>
                  <dd className="m-0 min-w-0 truncate font-medium text-fg" title={field.value}>
                    {field.value}
                  </dd>
                </div>
              ))}
            </dl>
          ) : null}
        </div>
      ) : null}

      <div className="px-3.5 py-3" data-slot="component-block-draft-body">
        <Markdown className="text-small-body leading-5 text-fg" compact>
          {shownBody}
        </Markdown>
      </div>
    </div>
  );
}
