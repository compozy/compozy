import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/dashboard";
import { useLocale } from "@compozy/i18n/react";
import { Link } from "@tanstack/react-router";
import { AlertTriangle, Check, ChevronDown } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, buttonVariants, Empty, Panel, Pill, Section, StateGlyph, Time } from "@compozy/ui";

import type { AttentionNotificationScope } from "@/systems/notifications";
import { itemBindingSearch, WorkspaceBadge } from "@/systems/workspace";

import type {
  HomeAttentionActions,
  HomeAttentionResolvedKind,
} from "../hooks/use-home-attention-actions";
import { hasClearableNeedsYouItems } from "../lib/home-needs-you";
import type { HomeNeedsYouItem, HomeNeedsYouModel, HomeNeedsYouRetryTarget } from "../types";

const VISIBLE_NEEDS_YOU = 6;

export interface HomeAttentionZoneProps {
  needsYou: HomeNeedsYouModel;
  actions: HomeAttentionActions;
  notificationScope?: AttentionNotificationScope;
  scopeLabel?: string;
  /** All projects: items show their project badge and open in place bound to it. */
  bindItemsToOwner?: boolean;
}

interface HomeAttentionRowProps {
  item: HomeNeedsYouItem;
  showProject: boolean;
  openSearch?: { workspace: string };
  onAcknowledge: (id?: string) => void;
  acknowledgementDisabled: boolean;
  resolved: HomeAttentionResolvedKind | undefined;
  onRetryNode: (itemId: string, target: HomeNeedsYouRetryTarget) => void;
  isMutating: boolean;
}

function glyphForItem(
  item: HomeNeedsYouItem,
  locale: Locale = getLocale()
): {
  state: "attention" | "failed";
  label: string;
} {
  switch (item.kind) {
    case "session_failed":
      return { state: "failed", label: m.dashboard_failed({}, { locale }) };
    case "loop_quarantined":
      return { state: "attention", label: m.dashboard_needs_a_decision({}, { locale }) };
    case "session_permission":
      return { state: "attention", label: m.dashboard_waiting_for_permission({}, { locale }) };
    case "session_question":
    case "loop_question":
      return { state: "attention", label: m.dashboard_waiting_for_your_answer({}, { locale }) };
    case "loop_review":
      return { state: "attention", label: m.dashboard_waiting_for_your_review({}, { locale }) };
    case "safety_hook":
      return { state: "attention", label: m.dashboard_safety_hook_retired({}, { locale }) };
    default:
      return { state: "attention", label: m.dashboard_needs_attention({}, { locale }) };
  }
}

function renderItemLink(
  item: HomeNeedsYouItem,
  openSearch: { workspace: string } | undefined,
  variant: "secondary" | "ghost",
  label: string
) {
  const linkClassName = buttonVariants({ size: "sm", variant });
  switch (item.link.kind) {
    case "session":
      return (
        <Link
          className={linkClassName}
          params={{ name: item.link.agentName, id: item.link.sessionId }}
          search={openSearch}
          to="/agents/$name/sessions/$id"
        >
          {label}
        </Link>
      );
    case "loop_run": {
      const workspace = openSearch?.workspace ?? item.link.workspaceId;
      return (
        <Link
          className={linkClassName}
          params={{ runId: item.link.runId }}
          search={workspace ? { workspace } : undefined}
          to="/loop-runs/$runId"
        >
          {label}
        </Link>
      );
    }
    case "hooks":
      return (
        <Link className={linkClassName} to="/settings/hooks">
          {label}
        </Link>
      );
  }
}

function HomeAttentionRow({
  item,
  showProject,
  openSearch,
  onAcknowledge,
  acknowledgementDisabled,
  resolved,
  onRetryNode,
  isMutating,
}: HomeAttentionRowProps) {
  const locale = useLocale();

  if (resolved) {
    return (
      <div
        className="grid grid-cols-[14px_minmax(0,1fr)_auto] items-center gap-3 bg-success-tint px-4 py-3"
        data-resolved={resolved}
        data-slot="home-attention-row"
      >
        <StateGlyph label={m.dashboard_resolved({}, { locale })} state="done" />
        <span className="wrap-anywhere text-small-body text-muted-foreground">
          {m.dashboard_retrying({}, { locale })}
          <span className="font-medium text-fg-strong">{item.title}</span>
          {m.dashboard_is_queued_again({}, { locale })}
        </span>
        <span className="font-mono text-mono-id tabular-nums text-subtle">
          {m.dashboard_now({}, { locale })}
        </span>
      </div>
    );
  }

  const glyph = glyphForItem(item, locale);
  const retryTarget = item.retryTarget;

  return (
    <div
      className="grid grid-cols-[14px_minmax(0,1fr)_auto_auto] items-center gap-x-3 gap-y-2 px-4 py-3 transition-colors duration-fast hover:bg-surface-2 focus-within:bg-surface-2 @max-2xl/attention:grid-cols-[14px_minmax(0,1fr)_auto] @max-sm/attention:grid-cols-[14px_minmax(0,1fr)]"
      data-kind={item.kind}
      data-slot="home-attention-row"
    >
      <StateGlyph label={glyph.label} state={glyph.state} />
      <span className="flex min-w-0 items-center gap-2 @max-2xl/attention:col-[2/-1] @max-2xl/attention:flex-wrap">
        {showProject && item.project ? (
          <WorkspaceBadge
            className="max-w-32 shrink-[1000]"
            data-testid={`home-attention-project-${item.id}`}
            identity={item.project.badge}
          />
        ) : null}
        {item.kind === "loop_quarantined" ? (
          <Pill className="shrink-0" size="xs" tone="attn">
            {m.dashboard_needs_a_decision({}, { locale })}
          </Pill>
        ) : null}
        <span className="min-w-0 wrap-anywhere text-small-body text-muted-foreground">
          <span className="font-medium text-fg-strong">{item.title}</span> · {item.sentence}
        </span>
      </span>
      <span className="flex flex-wrap items-center gap-x-2 text-meta tabular-nums text-subtle @max-2xl/attention:col-start-2">
        {item.expiresAt ? (
          <span className="text-warning">
            {m.dashboard_closes({}, { locale })}
            <Time iso={item.expiresAt} />
          </span>
        ) : null}
        <Time iso={item.occurredAt} />
      </span>
      <span className="flex flex-wrap items-center justify-end gap-1.5 @max-sm/attention:col-start-2 @max-sm/attention:justify-start">
        {item.canMarkRead && item.notificationId ? (
          <Button
            aria-label={m.dashboard_mark_title_as_read({ title: item.title }, { locale })}
            disabled={isMutating || acknowledgementDisabled}
            onClick={() => onAcknowledge(item.notificationId)}
            size="icon-sm"
            variant="quiet"
          >
            <Check aria-hidden="true" />
          </Button>
        ) : null}
        {retryTarget ? (
          <>
            <Button
              disabled={isMutating}
              onClick={() => onRetryNode(item.id, retryTarget)}
              size="sm"
              variant="secondary"
            >
              {m.dashboard_retry({}, { locale })}
            </Button>
            {renderItemLink(item, openSearch, "ghost", m.dashboard_open({}, { locale }))}
          </>
        ) : (
          renderItemLink(item, openSearch, "secondary", item.actionLabel)
        )}
      </span>
    </div>
  );
}

function HomeAttentionPartialNote() {
  const locale = useLocale();

  return (
    <div
      className="flex items-center gap-2 border-b border-line-soft px-4 py-2 text-small-body text-warning"
      data-slot="home-attention-partial"
    >
      <AlertTriangle aria-hidden="true" className="size-3.5 shrink-0" />
      <span>{m.dashboard_some_items_needing_you_could_not_be_loaded({}, { locale })}</span>
    </div>
  );
}

function resolveAttentionOpenSearch(
  item: HomeNeedsYouItem,
  bindItemsToOwner: boolean
): { workspace: string } | undefined {
  if (!bindItemsToOwner) return undefined;
  if (item.workspaceId !== undefined) return itemBindingSearch(item.workspaceId);
  return item.project ? { workspace: item.project.binding } : undefined;
}

function HomeAttentionErrorSection({ errorMessage }: { errorMessage: string | null }) {
  const locale = useLocale();

  return (
    <Section data-slot="home-attention" label={m.dashboard_needs_you({}, { locale })}>
      <Empty
        data-slot="home-attention-error"
        description={errorMessage ?? m.dashboard_try_again_in_a_moment({}, { locale })}
        icon={AlertTriangle}
        title={m.dashboard_couldnt_load_items_needing_you({}, { locale })}
      />
    </Section>
  );
}

function HomeAttentionClearAllButton({
  scopeLabel,
  disabled,
  pending,
  onClearAll,
}: {
  scopeLabel: string;
  disabled: boolean;
  pending: boolean;
  onClearAll: () => void;
}) {
  const locale = useLocale();

  return (
    <Button
      aria-label={m.dashboard_clear_all_notifications_in_scope_label(
        { scope_label: scopeLabel },
        { locale }
      )}
      disabled={disabled}
      onClick={onClearAll}
      size="sm"
      variant="quiet"
    >
      {pending ? m.dashboard_clearing({}, { locale }) : m.dashboard_clear_all({}, { locale })}
    </Button>
  );
}

function HomeAttentionExpandButton({
  countLabel,
  showAll,
  onToggle,
}: {
  countLabel: number | string;
  showAll: boolean;
  onToggle: () => void;
}) {
  const locale = useLocale();

  return (
    <Button onClick={onToggle} size="sm" variant="link">
      {showAll
        ? m.dashboard_show_less({}, { locale })
        : m.dashboard_show_all_count_label({ count_label: countLabel }, { locale })}
      <ChevronDown aria-hidden="true" className={showAll ? "rotate-180" : undefined} />
    </Button>
  );
}

function HomeAttentionBanners({
  partial,
  acknowledgementError,
}: {
  partial: boolean;
  acknowledgementError: string | null | undefined;
}) {
  return (
    <>
      {partial ? <HomeAttentionPartialNote /> : null}
      {acknowledgementError ? (
        <p
          className="border-b border-line-soft px-4 py-2 text-small-body text-destructive"
          role="alert"
        >
          {acknowledgementError}
        </p>
      ) : null}
    </>
  );
}

/**
 * Zone 1 — everything currently waiting on the person: sessions, Loop requests,
 * Loop nodes needing a decision or attention, and retired safety hooks.
 * Loop items end when resolved; Clear all skips safety hooks and hides when
 * nothing clearable remains.
 */
export function HomeAttentionZone({
  needsYou,
  actions,
  notificationScope,
  scopeLabel: scopeLabelProp,
  bindItemsToOwner = false,
}: HomeAttentionZoneProps) {
  const locale = useLocale();
  const scopeLabel =
    scopeLabelProp === undefined ? m.dashboard_selected_scope({}, { locale }) : scopeLabelProp;

  const [showAll, setShowAll] = useState(false);

  if (needsYou.items.length === 0) {
    return needsYou.status === "error" ? (
      <HomeAttentionErrorSection errorMessage={needsYou.errorMessage} />
    ) : null;
  }

  const clearable = hasClearableNeedsYouItems(needsYou.items);
  const acknowledgementDisabled =
    actions.acknowledgementPending || !needsYou.snapshot || !notificationScope;
  const visible = showAll ? needsYou.items : needsYou.items.slice(0, VISIBLE_NEEDS_YOU);
  const countLabel = needsYou.hasMoreTotal ? `${needsYou.total}+` : needsYou.total;

  return (
    <Section
      count={countLabel}
      data-slot="home-attention"
      label={m.dashboard_needs_you({}, { locale })}
      right={
        clearable ? (
          <HomeAttentionClearAllButton
            disabled={acknowledgementDisabled}
            onClearAll={() => actions.onAcknowledge()}
            pending={actions.acknowledgementPending}
            scopeLabel={scopeLabel}
          />
        ) : undefined
      }
    >
      <Panel
        bodyClassName="p-0"
        className="overflow-hidden"
        foot={
          needsYou.items.length > VISIBLE_NEEDS_YOU ? (
            <HomeAttentionExpandButton
              countLabel={countLabel}
              onToggle={() => setShowAll(prev => !prev)}
              showAll={showAll}
            />
          ) : undefined
        }
      >
        <HomeAttentionBanners
          acknowledgementError={actions.acknowledgementError}
          partial={needsYou.status === "partial"}
        />
        <div className="@container/attention divide-y divide-line-soft">
          {visible.map(item => (
            <HomeAttentionRow
              acknowledgementDisabled={acknowledgementDisabled}
              isMutating={actions.pendingIds.has(item.id)}
              item={item}
              key={item.id}
              onAcknowledge={actions.onAcknowledge}
              onRetryNode={actions.onRetryNode}
              openSearch={resolveAttentionOpenSearch(item, bindItemsToOwner)}
              resolved={actions.resolvedById[item.id]}
              showProject={bindItemsToOwner}
            />
          ))}
        </div>
      </Panel>
    </Section>
  );
}
