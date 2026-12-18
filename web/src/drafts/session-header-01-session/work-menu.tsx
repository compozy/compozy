import { useState } from "react";
import {
  Button,
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
  MenuTreeItems,
  Pill,
  Popover,
  PopoverContent,
  PopoverTrigger,
  Spinner,
  Tooltip,
  TooltipContent,
  TooltipTrigger,
  toast,
} from "@compozy/ui";
import {
  CheckCircle2,
  ChevronDown,
  CircleAlert,
  CircleHelp,
  CircleX,
  Clock,
  FolderGit2,
  GitBranch,
  GitPullRequest,
  Link2,
} from "@compozy/ui/icons";
import { SessionLinkedWorkPanel } from "@/systems/session/components/session-linked-work/session-linked-work-panel";
import { PULL_REQUEST_SHAPE_ICON } from "@/systems/session/components/session-pull-request-chip-style";
import { SessionPullRequestDetails } from "@/systems/session/components/session-pull-request-details";
import { pullRequestMenuTree } from "@/systems/session/lib/pull-request-menu-tree";
import {
  pullRequestChipModel,
  type PullRequestChipModel,
} from "@/systems/session/lib/pull-request-signal";
import { copySessionText } from "@/systems/session/lib/session-copy";
import {
  linkCount,
  linkedCountLabel,
  needsYouLabel,
} from "@/systems/session/lib/session-linked-work";
import type { SessionPullRequestFacts } from "@/systems/session/lib/session-pull-request";
import type { HeaderProps } from "./header";
import { linkedWork, worktreeBlocked } from "./sessions.fixtures";

export function showInlineWork({ active, phone, links, viewer }: HeaderProps) {
  if (phone || active.computerOffline || worktreeBlocked(active)) return false;
  return active.id === "linked" ? links.items.length > 0 || !viewer : Boolean(linkedWork(active));
}

const TRIGGER = "h-6.5 gap-1.5 rounded-md px-2 text-eyebrow text-fg-2 data-popup-open:bg-surface-2";

function LinkedWork({ options }: { options: HeaderProps }) {
  const { active, viewer, links, openLinkDialog } = options;
  const [open, setOpen] = useState(false);
  const { items, unlink } = links;
  const count = linkCount(items);
  const readOnly = () => toast.message("Only operators can change linked work.");
  if (!count.total)
    return viewer ? null : (
      <Button variant="quiet" size="sm" onClick={openLinkDialog}>
        <Link2 />
        Link work
      </Button>
    );
  const label = count.needsYou
    ? linkedCountLabel(count) + ", " + needsYouLabel(count.needsYou)
    : linkedCountLabel(count);
  return (
    <Popover open={open} onOpenChange={setOpen}>
      <PopoverTrigger
        render={
          <Button
            size="sm"
            variant="quiet"
            className={TRIGGER}
            data-testid="session-links-summary"
            aria-label={label}
          />
        }
      >
        {count.allPullRequests ? (
          <GitPullRequest className="size-3.5" />
        ) : (
          <Link2 className="size-3.5" />
        )}
        {count.total} {count.allPullRequests ? (count.total === 1 ? "PR" : "PRs") : "linked"}
        {count.needsYou > 0 && <Pill.Dot size="sm" tone="attn" />}
        <ChevronDown className="size-3 text-subtle" />
      </PopoverTrigger>
      <PopoverContent
        align="end"
        className="w-120 max-w-[calc(100vw-2rem)] gap-0 overflow-hidden p-0"
      >
        <SessionLinkedWorkPanel
          items={items}
          agentLabel={active.agent}
          runsIn={{ kind: "project", name: active.project }}
          actions={{
            controllable: !viewer,
            refreshing: false,
            isOwn: () => false,
            onLink: viewer
              ? readOnly
              : () => {
                  setOpen(false);
                  openLinkDialog();
                },
            onUnlink: viewer ? readOnly : unlink,
            onOpenSession: options.select,
            onRefresh: () => toast.message("Linked work is up to date"),
          }}
        />
      </PopoverContent>
    </Popover>
  );
}

// Only one mark can accompany the number. A blocker takes precedence over activity.
function WorkMark({ model, refreshing }: { model: PullRequestChipModel; refreshing: boolean }) {
  if (model.kind === "branch") {
    if (model.marker === "pending") return <Spinner className="size-3" />;
    return model.marker ? <CircleHelp className="size-3.5 text-subtle" /> : null;
  }
  if (model.stale) return <Clock className="size-3 text-muted-foreground" />;
  const failure = model.signals.find(s => s.tone === "destructive");
  if (failure)
    return failure.id === "checks" ? (
      <CircleX className="size-3.5 text-destructive" />
    ) : (
      <CircleAlert className="size-3.5 text-destructive" />
    );
  if (refreshing || model.signals.some(s => s.mark === "spinner"))
    return <Spinner className="size-3 text-muted-foreground" />;
  return model.signals.some(s => s.id === "ready") ? (
    <CheckCircle2 className="size-3.5 text-success" />
  ) : null;
}

function WorkMenu({ options, facts }: { options: HeaderProps; facts: SessionPullRequestFacts }) {
  const { active, viewer, reveal, send, stopped } = options;
  const [open, setOpen] = useState(false);
  const model = pullRequestChipModel(facts);
  if (!model) return null;
  const refreshing = active.pullRequestState === "refreshing";
  const Glyph = model.kind === "branch" ? GitBranch : PULL_REQUEST_SHAPE_ICON[model.shape];
  const summary =
    model.kind === "branch"
      ? model.ariaLabel
      : [model.ariaLabel, ...model.signals.map(item => item.label), model.stale ? "Stale" : null]
          .filter(Boolean)
          .join(" · ");
  const canCreate = active.id === "continued" && !active.prNumber;
  const actions = pullRequestMenuTree({
    pullRequest: facts.pull_request,
    branch: facts.branch,
    controllable: !viewer && !stopped && !active.stream && !active.computerOffline,
    refreshing,
    onRefresh: active.computerOffline
      ? undefined
      : () => toast.message("Showing the latest saved result"),
    ...(canCreate
      ? {
          exitPlan: {
            blocked: false,
            primary: { action: "open_pr", label: "Create pull request", enabled: true },
          },
          onExitAction: () => options.update({ prNumber: 981 }),
        }
      : {}),
    onPrompt: (_, message) => send(message),
    onReviewChanges: active.computerOffline ? undefined : () => reveal("Changes"),
    onCopy: (text, kind) => void copySessionText(text, kind),
    testId: id => "session-pull-request-action-" + id,
  });
  return (
    <DropdownMenu open={open} onOpenChange={setOpen}>
      <Tooltip disabled={open}>
        <TooltipTrigger
          render={
            <DropdownMenuTrigger
              render={
                <Button
                  variant="quiet"
                  size="sm"
                  className={TRIGGER}
                  data-testid="session-pull-request-chip"
                  aria-label={summary}
                />
              }
            />
          }
        >
          <Glyph className="size-3.5 text-muted-foreground" />
          {model.kind === "branch" ? (
            <span className="max-w-60 truncate font-mono text-mono-id tracking-mono-id">
              {model.branchLabel}
            </span>
          ) : (
            <span className="tabular-nums">#{model.number}</span>
          )}
          <WorkMark model={model} refreshing={refreshing} />
          <ChevronDown className="size-3 text-subtle" />
        </TooltipTrigger>
        <TooltipContent side="bottom" className="max-w-80 text-wrap wrap-anywhere">
          {summary}
        </TooltipContent>
      </Tooltip>
      <DropdownMenuContent
        align="end"
        className="w-80 max-w-[calc(100vw-2rem)]"
        data-testid="session-pull-request-menu"
        aria-label={model.kind === "branch" ? "Branch actions" : "Pull request actions"}
      >
        <div className="flex min-w-0 flex-col gap-2.5 px-2.5 py-2.5">
          <div className="flex items-center gap-2 text-small-body font-medium">
            <Glyph className="size-4 shrink-0 text-muted-foreground" />
            {model.kind === "branch" ? (
              "Branch"
            ) : (
              <>
                Pull request #{model.number}
                <span className="ml-auto text-eyebrow text-muted-foreground">{model.word}</span>
              </>
            )}
          </div>
          <SessionPullRequestDetails model={model} />
        </div>
        <DropdownMenuSeparator />
        <MenuTreeItems host="dropdown" nodes={actions} />
        {active.branch && options.panel !== "Details" && (
          <DropdownMenuItem
            data-testid="session-pull-request-action-worktree"
            onClick={() => reveal("Details")}
          >
            <FolderGit2 aria-hidden className="size-3" />
            Worktree details
          </DropdownMenuItem>
        )}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

export function WorkLink({ options }: { options: HeaderProps }) {
  if (options.active.id === "linked") return <LinkedWork options={options} />;
  const facts = linkedWork(options.active);
  return facts ? <WorkMenu key={options.active.id} options={options} facts={facts} /> : null;
}
