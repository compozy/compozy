import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_work";
import { useLocale } from "@compozy/i18n/react";
/** One screen to link work by hand: paste a link or search, tick what belongs, done. */
import { Check, Link2, Unlink } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Checkbox,
  Command,
  CommandGroup,
  CommandInput,
  CommandItem,
  CommandList,
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
  Empty,
  Icon,
  Pill,
  Spinner,
} from "@compozy/ui";

import { repositoryShortName, type SessionLinkSearch } from "../../lib/session-link-input";
import {
  candidateIsLinked,
  candidateKey,
  linkForkTitle,
  type SessionWorkCandidate,
} from "../../lib/session-linked-work";

const GROUP_CLASS =
  "p-0 **:[[cmdk-group-heading]]:px-3 **:[[cmdk-group-heading]]:pt-2 **:[[cmdk-group-heading]]:pb-2";

const CANDIDATE_STATE_LABEL = (locale: Locale): Record<string, string> => ({
  get open() {
    return m.session_work_open({}, { locale });
  },
  get draft() {
    return m.session_work_draft({}, { locale });
  },
  get merged() {
    return m.session_work_merged({}, { locale });
  },
  get closed() {
    return m.session_work_closed({}, { locale });
  },
});

function candidateStateLabel(
  candidate: SessionWorkCandidate,
  locale: Locale = getLocale()
): string {
  if (!candidate.pr_number) return m.session_work_no_pull_request_yet({}, { locale });
  return (
    CANDIDATE_STATE_LABEL(locale)[candidate.state ?? ""] ?? m.session_work_open({}, { locale })
  );
}

function Candidate({
  candidate,
  checked,
  linked,
  outdated,
  onToggle,
}: {
  candidate: SessionWorkCandidate;
  checked: boolean;
  linked: boolean;
  outdated: boolean;
  onToggle: () => void;
}) {
  const locale = useLocale();

  const number = candidate.pr_number;
  return (
    <CommandItem
      // The checkbox is decoration, and cmdk spends `aria-selected` on the highlighted row.
      aria-checked={linked ? undefined : checked}
      className="min-h-14 gap-3 rounded-lg px-3 py-2.5"
      data-slot="session-link-candidate"
      disabled={linked || outdated}
      onSelect={onToggle}
      value={candidateKey(candidate)}
    >
      {linked ? (
        <Icon as={Check} className="size-4 shrink-0 text-subtle" />
      ) : (
        <Checkbox
          aria-hidden="true"
          checked={checked}
          className="pointer-events-none"
          tabIndex={-1}
        />
      )}
      <span className="flex min-w-0 flex-1 flex-col gap-1">
        <span className="line-clamp-2 wrap-anywhere text-small-body font-medium whitespace-normal text-fg">
          {candidate.title || candidate.branch}
        </span>
        <span className="flex min-w-0 items-center gap-1.5 text-eyebrow text-subtle">
          <Pill className="shrink-0" form="plain" tone="neutral">
            {candidateStateLabel(candidate, locale)}
          </Pill>
          {candidate.title ? (
            <>
              <span aria-hidden="true" className="text-faint">
                ·
              </span>
              <span className="min-w-0 truncate" title={candidate.branch}>
                {candidate.branch}
              </span>
            </>
          ) : null}
        </span>
      </span>
      <span className="shrink-0 font-mono text-mono-id tracking-mono-id text-subtle tabular-nums">
        {linked || !number ? null : `#${number}`}
      </span>
      {linked ? (
        <span className="shrink-0 text-eyebrow text-subtle">
          {m.session_work_already_linked({}, { locale })}
        </span>
      ) : null}
    </CommandItem>
  );
}

function NoResult({
  search,
  project,
  forge,
}: {
  search: Exclude<SessionLinkSearch, { kind: "results" }>;
  project: string;
  forge: string;
}) {
  const locale = useLocale();

  return search.kind === "other-project" ? (
    <Empty
      className="py-8"
      data-slot="session-link-other-project"
      description={m.session_work_this_session_is_in_project_open_a_session(
        { project },
        { locale }
      )}
      fill={false}
      icon={Unlink}
      size="compact"
      title={m.session_work_number_belongs_to_detail1(
        { number: search.number, detail1: repositoryShortName(search.repository) },
        { locale }
      )}
    />
  ) : (
    <Empty
      className="py-8"
      data-slot="session-link-unknown"
      description={m.session_work_check_the_number_or_copy_the_full_link({ forge }, { locale })}
      fill={false}
      icon={Unlink}
      size="compact"
      title={m.session_work_cant_find_query({ query: search.query }, { locale })}
    />
  );
}

function LinkNotices({
  offline,
  forgeless,
  forge,
  forks,
  error,
}: Pick<SessionLinkDialogProps, "offline" | "forgeless" | "forge" | "forks" | "error">) {
  const locale = useLocale();

  return (
    <>
      {offline ? (
        <Alert variant="warning">
          <AlertTitle>
            {forgeless
              ? m.session_work_pull_requests_arent_available_here({}, { locale })
              : m.session_work_forge_isnt_connected({ forge }, { locale })}
          </AlertTitle>
          <AlertDescription>
            {forgeless
              ? m.session_work_this_project_isnt_on_a_hosted_service_you({}, { locale })
              : m.session_work_you_can_still_link_a_branch_its_pull({ forge }, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}
      {forks.length > 0 ? (
        <Alert variant="destructive">
          <AlertTitle>{linkForkTitle(forks, locale)}</AlertTitle>
          <AlertDescription>
            {m.session_work_pull_requests_from_forks_cant_be_linked_yet({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}
      {error ? (
        <Alert variant="destructive">
          <AlertDescription>{error}</AlertDescription>
        </Alert>
      ) : null}
    </>
  );
}

function CandidateResults({
  search,
  loading,
  selected,
  linked,
  outdated = false,
  hasMore,
  fetchingMore = false,
  onToggle,
  onLoadMore,
}: Pick<
  SessionLinkDialogProps,
  | "loading"
  | "selected"
  | "linked"
  | "outdated"
  | "hasMore"
  | "fetchingMore"
  | "onToggle"
  | "onLoadMore"
> & { search: Extract<SessionLinkSearch, { kind: "results" }> }) {
  const locale = useLocale();

  const chosen = new Set(selected.map(candidateKey));
  const row = (candidate: SessionWorkCandidate) => (
    <Candidate
      candidate={candidate}
      checked={chosen.has(candidateKey(candidate))}
      key={candidateKey(candidate)}
      linked={candidateIsLinked(candidate, linked)}
      onToggle={() => onToggle(candidate)}
      outdated={outdated}
    />
  );
  return (
    <>
      {search.pullRequests.length > 0 ? (
        <CommandGroup
          className={GROUP_CLASS}
          heading={m.session_work_pull_requests({}, { locale })}
        >
          {search.pullRequests.map(row)}
        </CommandGroup>
      ) : null}
      {search.branches.length > 0 ? (
        <CommandGroup
          className={GROUP_CLASS}
          heading={m.session_work_branches_with_no_pull_request({}, { locale })}
        >
          {search.branches.map(row)}
        </CommandGroup>
      ) : null}
      {loading ? (
        <Spinner
          aria-label={m.session_work_searching({}, { locale })}
          className="mx-auto my-6 size-4"
        />
      ) : null}
      {hasMore ? (
        <Button
          className="mx-auto mt-2 flex"
          disabled={fetchingMore}
          onClick={onLoadMore}
          size="xs"
          type="button"
          variant="quiet"
        >
          {m.session_work_show_more({}, { locale })}
        </Button>
      ) : null}
    </>
  );
}

export interface SessionLinkDialogProps {
  query: string;
  search: SessionLinkSearch;
  /** The first read for this query is still out. */
  loading: boolean;
  /** Pull request search is unavailable: only branches can be offered. */
  offline: boolean;
  /** The forge's name for copy, from the repository's host. */
  forge: string;
  /** This project has no hosted forge at all, so nothing here is waiting to come back. */
  forgeless?: boolean;
  /** Pull requests the last confirm was refused because they come from a fork. */
  forks: readonly number[];
  /** The session project's short name for copy. */
  project: string;
  linked: ReadonlySet<string>;
  selected: readonly SessionWorkCandidate[];
  hasMore: boolean;
  /** The next page is on its way; another click would ask for the same one. */
  fetchingMore?: boolean;
  /** The rows belong to the last search, so they can't be picked yet. */
  outdated?: boolean;
  pending: boolean;
  /** Why the last confirm failed, when the search itself can't say it. */
  error: string | null;
  onQueryChange: (query: string) => void;
  onToggle: (candidate: SessionWorkCandidate) => void;
  onLoadMore: () => void;
  onConfirm: () => void;
  onOpenChange: (open: boolean) => void;
}

export function SessionLinkDialog({
  query,
  search,
  loading,
  offline,
  forge,
  forgeless = false,
  forks,
  project,
  linked,
  selected,
  hasMore,
  fetchingMore,
  outdated,
  pending,
  error,
  onQueryChange,
  onToggle,
  onLoadMore,
  onConfirm,
  onOpenChange,
}: SessionLinkDialogProps) {
  const locale = useLocale();

  return (
    <Dialog onOpenChange={onOpenChange} open>
      <DialogContent className="sm:max-w-150" data-testid="session-link-dialog" unframed>
        <DialogHeader variant="ruled">
          <DialogTitle>{m.session_work_link_a_pull_request_or_branch({}, { locale })}</DialogTitle>
          <DialogDescription>
            {m.session_work_it_shows_up_on_this_session_the_agent({}, { locale })}
          </DialogDescription>
        </DialogHeader>
        <Command className="min-w-0 rounded-none bg-transparent" shouldFilter={false}>
          <div className="flex flex-col gap-3 px-5 pt-4 pb-3">
            <LinkNotices
              error={error}
              forge={forge}
              forgeless={forgeless}
              forks={forks}
              offline={offline}
            />
            <CommandInput
              autoFocus
              onValueChange={onQueryChange}
              placeholder={m.session_work_paste_a_link_or_search_by_number_title({}, { locale })}
              value={query}
            />
          </div>
          <CommandList className="h-96 max-h-[48vh] px-3 pb-3">
            {search.kind === "results" ? (
              <CandidateResults
                fetchingMore={fetchingMore}
                hasMore={hasMore}
                linked={linked}
                loading={loading}
                onLoadMore={onLoadMore}
                onToggle={onToggle}
                outdated={outdated || pending}
                search={search}
                selected={selected}
              />
            ) : (
              <NoResult forge={forge} project={project} search={search} />
            )}
          </CommandList>
        </Command>
        <DialogFooter className="items-center sm:justify-between" variant="ruled">
          <span className="text-small-body text-muted-foreground">
            {selected.length > 0
              ? m.session_work_value_selected({ value: selected.length }, { locale })
              : null}
          </span>
          <span className="flex items-center gap-2">
            <Button onClick={() => onOpenChange(false)} type="button" variant="secondary">
              {m.session_work_cancel({}, { locale })}
            </Button>
            <Button disabled={selected.length === 0 || pending} onClick={onConfirm} type="button">
              <Icon as={Link2} data-icon="inline-start" size="sm" />
              {selected.length > 1
                ? m.session_work_link_length({ length: selected.length }, { locale })
                : m.session_work_link({}, { locale })}
            </Button>
          </span>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
