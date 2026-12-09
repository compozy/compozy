/**
 * `attention` block renderer (`_dx.md` §Block catalog (v1), US-031 AC-2).
 * Renders all three item kinds in one flat queue: session question with choices (and
 * failed-to-send Retry), session approval via `PermissionDockView`, and program items
 * with bound actions. Keeps at most one amber attention accent per region.
 */
import { AlertCircle, Check, RotateCcw } from "@compozy/ui/icons";
import { useState } from "react";

import { Button, Dock, Skeleton, StateGlyph } from "@compozy/ui";

import { PermissionDockView } from "@/systems/session/components/permission-dock-view";
import { terminalPermissionDetail } from "@/systems/terminal/lib/terminal-permission";

import { AgentAvatar } from "../../always-on-agents-shared/agent-avatar";
import { ActionButton } from "./action-block";
import { AttentionQuestion } from "./attention-question";
import { CatalogRelativeTime } from "./catalog-time";
import type { CatalogAttentionEntry } from "./catalog-types";

export interface AttentionBlockProps {
  items: readonly CatalogAttentionEntry[];
  loading?: boolean;
  error?: string;
}

function decisionCopy(decision: string): string {
  if (decision === "allow-once") return "Allowed once";
  if (decision === "allow-always") return "Always allowed";
  if (decision === "reject-always") return "Never allowed";
  return "Declined";
}

function ResolvedRow({ source, text }: { source: string; text: string }) {
  return (
    <div
      className="flex min-h-10 items-center gap-2.5 rounded-md border border-line-soft bg-canvas-soft px-3 py-2 text-meta text-muted-foreground"
      data-state="answered"
    >
      <Check aria-hidden="true" className="size-3.5 shrink-0 text-success" />
      <span className="shrink-0 font-medium text-fg">{source}</span>
      <span className="min-w-0 flex-1 truncate">{text}</span>
      <span className="shrink-0 text-micro text-subtle">Resolved</span>
    </div>
  );
}

export function AttentionBlock({
  items: initialItems,
  loading = false,
  error,
}: AttentionBlockProps) {
  const [items, setItems] = useState<readonly CatalogAttentionEntry[]>(initialItems);
  const [drafts, setDrafts] = useState<Record<string, string>>({});

  if (loading) {
    return (
      <div aria-busy="true" className="flex flex-col gap-2.5" data-slot="catalog-attention-block">
        <Skeleton className="h-32 w-full rounded-lg" />
        <Skeleton className="h-24 w-full rounded-lg" />
      </div>
    );
  }

  if (error) {
    return (
      <div
        className="flex items-center gap-2 rounded-md border border-line bg-destructive-tint px-3 py-2.5 text-meta text-destructive"
        data-slot="catalog-attention-block"
        role="alert"
      >
        <AlertCircle aria-hidden="true" className="size-4 shrink-0" />
        <span>{error}</span>
      </div>
    );
  }

  const openItems = items.filter(item => item.status !== "answered");
  const primaryOpenId = openItems[0]?.id ?? null;

  const resolveItem = (id: string, answerText: string) => {
    setItems(prev =>
      prev.map(entry =>
        entry.id === id
          ? { ...entry, status: "answered", answerText, errorCause: undefined }
          : entry
      )
    );
  };

  const retryItem = (id: string) => {
    setItems(prev =>
      prev.map(entry =>
        entry.id === id ? { ...entry, status: "sending", errorCause: undefined } : entry
      )
    );
    window.setTimeout(() => {
      setItems(prev =>
        prev.map(entry => (entry.id === id ? { ...entry, status: "answered" } : entry))
      );
    }, 360);
  };

  if (items.length === 0) {
    return (
      <p className="m-0 py-1 text-meta text-muted-foreground" data-slot="catalog-attention-block">
        Nothing needs your input right now.
      </p>
    );
  }

  return (
    <div className="flex min-w-0 flex-col gap-2" data-slot="catalog-attention-block">
      {items.map((item, idx) => {
        const isFirstOpen = item.id === primaryOpenId;

        if (item.status === "answered") {
          const source = item.kind === "program" ? item.title : item.sourceName;
          return <ResolvedRow key={item.id} source={source} text={item.answerText ?? "Done"} />;
        }

        if (item.kind === "approval") {
          return (
            <div key={item.id}>
              <PermissionDockView
                agentName={item.sourceName}
                asker={
                  <AgentAvatar
                    appearance={{ avatar: "generated", seed: item.sourceName }}
                    label={item.sourceName}
                    quietIdle
                    size={28}
                    state={isFirstOpen ? "needs-you" : "idle"}
                    still
                  />
                }
                countLabel={openItems.length > 1 ? `${idx + 1} of ${items.length}` : null}
                decide={decision => resolveItem(item.id, decisionCopy(decision))}
                decisionOptions={["allow-once", "allow-always", "reject-once"]}
                isSubmitting={item.status === "sending"}
                origin={
                  <span className="inline-flex items-center gap-1 text-micro text-subtle">
                    <span>{item.sourceName}</span>
                    <span aria-hidden="true">·</span>
                    <CatalogRelativeTime className="text-micro text-subtle" iso={item.since} />
                  </span>
                }
                permission={item.permission}
                subject={item.subject ?? null}
                terminalDetail={terminalPermissionDetail(
                  item.permission.toolName,
                  item.permission.toolInput
                )}
              />
            </div>
          );
        }

        if (item.kind === "program") {
          return (
            <Dock className="gap-2.5 p-3" key={item.id}>
              <Dock.Head className="flex-nowrap items-start gap-2">
                <span className="mt-0.5 shrink-0">
                  <StateGlyph size="md" state={isFirstOpen ? "attention" : "queued"} still />
                </span>
                <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                  <Dock.Title className="text-small-body leading-snug">{item.title}</Dock.Title>
                  <span className="inline-flex items-center gap-1.5 text-micro text-subtle">
                    <span>Extension check</span>
                    <span aria-hidden="true">·</span>
                    <CatalogRelativeTime className="text-micro text-subtle" iso={item.since} />
                  </span>
                </span>
              </Dock.Head>
              <p className="m-0 text-meta leading-relaxed text-muted-foreground">{item.text}</p>
              {item.errorCause ? (
                <div
                  className="flex items-center justify-between gap-2 rounded-md border border-line bg-destructive-tint px-2.5 py-1.5 text-xs text-destructive"
                  role="alert"
                >
                  <span>{item.errorCause}</span>
                  <Button
                    onClick={() => retryItem(item.id)}
                    size="xs"
                    type="button"
                    variant="secondary"
                  >
                    <RotateCcw aria-hidden="true" className="size-3" />
                    Retry
                  </Button>
                </div>
              ) : null}
              <Dock.Actions className="justify-end border-t border-line pt-2.5">
                {item.actions.map(action => (
                  <ActionButton
                    action={action}
                    key={action.id}
                    onRun={ran => resolveItem(item.id, ran.label)}
                    size="sm"
                  />
                ))}
              </Dock.Actions>
            </Dock>
          );
        }

        return (
          <Dock className="gap-1.5 p-2.5" key={item.id}>
            <Dock.Head className="flex-nowrap items-start gap-2">
              <AgentAvatar
                appearance={{ avatar: "generated", seed: item.sourceName }}
                label={item.sourceName}
                quietIdle
                size={24}
                state={isFirstOpen ? "needs-you" : "idle"}
                still
              />
              <span className="flex min-w-0 flex-1 flex-col gap-0.5">
                <Dock.Title className="text-small-body leading-snug">{item.title}</Dock.Title>
                <span className="inline-flex items-center gap-1.5 text-micro text-subtle">
                  <span>{item.sourceName}</span>
                  <span aria-hidden="true">·</span>
                  <CatalogRelativeTime className="text-micro text-subtle" iso={item.since} />
                </span>
              </span>
              {openItems.length > 1 ? (
                <Dock.Count className="shrink-0">
                  {idx + 1} of {items.length}
                </Dock.Count>
              ) : null}
            </Dock.Head>
            <AttentionQuestion
              allowOwnWords={item.allowOwnWords}
              answerText={item.answerText}
              choices={item.choices}
              detail={item.detail}
              draft={drafts[item.id] ?? ""}
              errorCause={item.errorCause}
              onAnswer={answer => resolveItem(item.id, answer)}
              onDraftChange={text => setDrafts(prev => ({ ...prev, [item.id]: text }))}
              onRetry={() => retryItem(item.id)}
              status={item.status}
              title={item.title}
            />
          </Dock>
        );
      })}
    </div>
  );
}
