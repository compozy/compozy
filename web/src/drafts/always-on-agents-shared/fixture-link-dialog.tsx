import { useState } from "react";
import { SessionLinkDialog } from "@/systems/session/components/session-linked-work/session-link-dialog";
import {
  repositoryForgeName,
  repositoryShortName,
  sessionLinkExactMatch,
  sessionLinkSearch,
  parseSessionLinkInput,
} from "@/systems/session/lib/session-link-input";
import {
  candidateKey,
  candidateIsLinked,
  linkedCandidateKeys,
  type SessionLinkedWorkItem,
  type SessionWorkCandidate,
} from "@/systems/session/lib/session-linked-work";
import {
  SESSION_LINK_BRANCHES,
  SESSION_LINK_PULL_REQUESTS,
  sessionLinkFromCandidate,
} from "@/systems/session/mocks/session-links-fixtures";

/** What the server would answer, so the dialog's states read as they do in production. */
function fixtureSearch(query: string, offline: boolean) {
  const input = parseSessionLinkInput(query);
  const term = input.kind === "text" ? input.text.toLowerCase() : String(input.number);
  const matches = (candidate: SessionWorkCandidate) =>
    [candidate.title, candidate.branch, String(candidate.pr_number ?? "")].some(value =>
      value?.toLowerCase().includes(term)
    );
  return {
    pullRequests: offline ? [] : SESSION_LINK_PULL_REQUESTS.filter(matches),
    branches: SESSION_LINK_BRANCHES.filter(matches),
  };
}

export interface LinkDialogPreset {
  query?: string;
  selected?: readonly number[];
  offline?: boolean;
  forks?: readonly number[];
}

const REPOSITORY = SESSION_LINK_PULL_REQUESTS[0]!.repository;

export function FixtureLinkDialog({
  items,
  preset = {},
  onLink,
  onOpenChange,
}: {
  items: readonly SessionLinkedWorkItem[];
  preset?: LinkDialogPreset;
  onLink: (added: readonly SessionLinkedWorkItem[]) => void;
  onOpenChange: (open: boolean) => void;
}) {
  const [query, setQuery] = useState(preset.query ?? "");
  const offline = preset.offline === true;
  const { pullRequests, branches } = fixtureSearch(query, offline);
  const [picked, setPicked] = useState<readonly SessionWorkCandidate[]>(() =>
    SESSION_LINK_PULL_REQUESTS.filter(row => preset.selected?.includes(row.pr_number ?? 0))
  );
  const search = sessionLinkSearch({
    query,
    repository: REPOSITORY,
    pullRequests,
    branches,
    searching: false,
    refused: false,
  });
  const exact = sessionLinkExactMatch(query, pullRequests);
  const selected =
    exact && !picked.some(row => candidateKey(row) === candidateKey(exact))
      ? [...picked, exact]
      : picked;
  return (
    <SessionLinkDialog
      error={null}
      forge={repositoryForgeName(REPOSITORY)}
      forks={preset.forks ?? []}
      hasMore={false}
      linked={linkedCandidateKeys(items)}
      loading={false}
      offline={offline}
      onConfirm={() => {
        const linked = linkedCandidateKeys(items);
        onLink(
          selected.flatMap(candidate =>
            candidateIsLinked(candidate, linked) ? [] : [sessionLinkFromCandidate(candidate)]
          )
        );
        onOpenChange(false);
      }}
      onLoadMore={() => undefined}
      onOpenChange={onOpenChange}
      onQueryChange={setQuery}
      onToggle={candidate =>
        setPicked(current =>
          current.some(row => candidateKey(row) === candidateKey(candidate))
            ? current.filter(row => candidateKey(row) !== candidateKey(candidate))
            : [...current, candidate]
        )
      }
      pending={false}
      project={repositoryShortName(REPOSITORY)}
      query={query}
      search={search}
      selected={selected}
    />
  );
}
