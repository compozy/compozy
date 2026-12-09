import { Link } from "@tanstack/react-router";
import { AlertTriangle, Check, ChevronDown } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Empty, Panel, Pill, Section, StateGlyph, Time } from "@compozy/ui";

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

function glyphForItem(item: HomeNeedsYouItem): {
  state: "attention" | "failed";
  label: string;
} {
  switch (item.kind) {
    case "session_failed":
      return { state: "failed", label: "Failed" };
    case "loop_quarantined":
      return { state: "attention", label: "Needs a decision" };
    case "session_permission":
      return { state: "attention", label: "Waiting for permission" };
    case "session_question":
    case "loop_question":
      return { state: "attention", label: "Waiting for your answer" };
    case "loop_review":
      return { state: "attention", label: "Waiting for your review" };
    case "safety_hook":
      return { state: "attention", label: "Safety hook retired" };
    default:
      return { state: "attention", label: "Needs attention" };
  }
}

function renderItemLink(
  item: HomeNeedsYouItem,
  openSearch: { workspace: string } | undefined,
  variant: "secondary" | "ghost",
  label: string
) {
  switch (item.link.kind) {
    case "session":
      return (
        <Button
          nativeButton={false}
          render={
            <Link
              params={{ name: item.link.agentName, id: item.link.sessionId }}
              search={openSearch}
              to="/agents/$name/sessions/$id"
            />
          }
          size="sm"
          variant={variant}
        >
          {label}
        </Button>
      );
    case "loop_run": {
      const workspace = openSearch?.workspace ?? item.link.workspaceId;
      return (
        <Button
          nativeButton={false}
          render={
            <Link
              params={{ runId: item.link.runId }}
              search={workspace ? { workspace } : undefined}
              to="/loop-runs/$runId"
            />
          }
          size="sm"
          variant={variant}
        >
          {label}
        </Button>
      );
    }
    case "hooks":
      return (
        <Button
          nativeButton={false}
          render={<Link to="/settings/hooks" />}
          size="sm"
          variant={variant}
        >
          {label}
        </Button>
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
  if (resolved) {
    return (
      <div
        className="grid grid-cols-[14px_minmax(0,1fr)_auto] items-center gap-3 bg-success-tint px-4 py-3"
        data-resolved={resolved}
        data-slot="home-attention-row"
      >
        <StateGlyph label="Resolved" state="done" />
        <span className="truncate text-small-body text-muted-foreground">
          Retrying — <span className="font-medium text-fg-strong">{item.title}</span> is queued
          again
        </span>
        <span className="font-mono text-mono-id tabular-nums text-subtle">now</span>
      </div>
    );
  }

  const glyph = glyphForItem(item);
  const retryTarget = item.retryTarget;

  return (
    <div
      className="grid grid-cols-[14px_minmax(0,1fr)_auto_auto] items-center gap-3 px-4 py-3 transition-colors duration-base hover:bg-surface-2 max-[760px]:grid-cols-[14px_minmax(0,1fr)_auto]"
      data-kind={item.kind}
      data-slot="home-attention-row"
    >
      <StateGlyph label={glyph.label} state={glyph.state} />
      <span className="flex min-w-0 items-center gap-2">
        {showProject && item.project ? (
          <WorkspaceBadge
            className="max-w-32 shrink-[1000]"
            data-testid={`home-attention-project-${item.id}`}
            identity={item.project.badge}
          />
        ) : null}
        {item.kind === "loop_quarantined" ? (
          <Pill className="shrink-0" size="xs" tone="attn">
            Needs a decision
          </Pill>
        ) : null}
        <span className="min-w-0 truncate text-small-body text-muted-foreground max-[760px]:whitespace-normal">
          <span className="font-medium text-fg-strong">{item.title}</span> · {item.sentence}
        </span>
      </span>
      <span className="flex items-center gap-2 text-eyebrow tabular-nums text-subtle max-[760px]:hidden">
        {item.expiresAt ? (
          <span className="text-warning">
            closes <Time iso={item.expiresAt} />
          </span>
        ) : null}
        <Time iso={item.occurredAt} />
      </span>
      <span className="flex items-center justify-end gap-1.5">
        {item.canMarkRead && item.notificationId ? (
          <Button
            aria-label={`Mark ${item.title} as read`}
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
              Retry
            </Button>
            {renderItemLink(item, openSearch, "ghost", "Open")}
          </>
        ) : (
          renderItemLink(item, openSearch, "secondary", item.actionLabel)
        )}
      </span>
    </div>
  );
}

function HomeAttentionPartialNote() {
  return (
    <div
      className="flex items-center gap-2 border-b border-line-soft px-4 py-2 text-small-body text-warning"
      data-slot="home-attention-partial"
    >
      <AlertTriangle aria-hidden="true" className="size-3.5 shrink-0" />
      <span>Some items needing you could not be loaded — this list may be incomplete.</span>
    </div>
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
  scopeLabel = "Selected scope",
  bindItemsToOwner = false,
}: HomeAttentionZoneProps) {
  const [showAll, setShowAll] = useState(false);
  const {
    resolvedById,
    pendingIds,
    onRetryNode,
    onAcknowledge,
    acknowledgementPending,
    acknowledgementError,
  } = actions;

  if (needsYou.items.length === 0 && needsYou.status !== "error") {
    return null;
  }

  if (needsYou.items.length === 0 && needsYou.status === "error") {
    return (
      <Section data-slot="home-attention" label="Needs you">
        <Empty
          data-slot="home-attention-error"
          description={needsYou.errorMessage ?? "Try again in a moment."}
          icon={AlertTriangle}
          title="Couldn't load items needing you"
        />
      </Section>
    );
  }

  const clearable = hasClearableNeedsYouItems(needsYou.items);
  const acknowledgementDisabled =
    acknowledgementPending || !needsYou.snapshot || !notificationScope;
  const visible = showAll ? needsYou.items : needsYou.items.slice(0, VISIBLE_NEEDS_YOU);
  const countLabel = needsYou.hasMoreTotal ? `${needsYou.total}+` : needsYou.total;

  return (
    <Section
      count={countLabel}
      data-slot="home-attention"
      label="Needs you"
      right={
        clearable ? (
          <Button
            aria-label={`Clear all notifications in ${scopeLabel}`}
            disabled={acknowledgementDisabled}
            onClick={() => onAcknowledge()}
            size="sm"
            variant="quiet"
          >
            {acknowledgementPending ? "Clearing…" : "Clear all"}
          </Button>
        ) : undefined
      }
    >
      <Panel
        bodyClassName="p-0"
        className="overflow-hidden"
        foot={
          needsYou.items.length > VISIBLE_NEEDS_YOU ? (
            <Button onClick={() => setShowAll(prev => !prev)} size="sm" variant="link">
              {showAll ? "Show less" : `Show all ${countLabel}`}
              <ChevronDown aria-hidden="true" className={showAll ? "rotate-180" : undefined} />
            </Button>
          ) : undefined
        }
      >
        {needsYou.status === "partial" ? <HomeAttentionPartialNote /> : null}
        {acknowledgementError ? (
          <p
            className="border-b border-line-soft px-4 py-2 text-small-body text-destructive"
            role="alert"
          >
            {acknowledgementError}
          </p>
        ) : null}
        <div className="divide-y divide-line-soft">
          {visible.map(item => (
            <HomeAttentionRow
              acknowledgementDisabled={acknowledgementDisabled}
              isMutating={pendingIds.has(item.id)}
              item={item}
              key={item.id}
              onAcknowledge={onAcknowledge}
              onRetryNode={onRetryNode}
              openSearch={
                bindItemsToOwner && item.workspaceId !== undefined
                  ? itemBindingSearch(item.workspaceId)
                  : bindItemsToOwner && item.project
                    ? { workspace: item.project.binding }
                    : undefined
              }
              resolved={resolvedById[item.id]}
              showProject={bindItemsToOwner}
            />
          ))}
        </div>
      </Panel>
    </Section>
  );
}
