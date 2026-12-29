/** The route of one case: reads it, keeps the selection in the address, and shows every read state. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";

import { Alert, AlertTitle } from "@compozy/ui";
import { WifiOff } from "@compozy/ui/icons";

// Direct file: the agent barrel imports this system.
import { AgentIdentityScopeContext } from "@/systems/agent/lib/agent-identity-context";
import { useDaemonConnectionStatus } from "@/systems/status";

import { isCaseUnavailable } from "../adapters/cases-api";
import { useCase } from "../hooks/use-case";
import { useCaseAttempts } from "../hooks/use-case-attempts";
import { useCaseStream } from "../hooks/use-case-stream";
import { useCaseTopbar } from "../hooks/use-case-topbar";
import { useCaseView } from "../hooks/use-case-view";
import { useMinuteNow } from "../hooks/use-minute-now";
import { useCaseMemory } from "../hooks/use-case-memory";
import type { CaseDetailSearch, CaseListSearch } from "../lib/case-search";
import { clock } from "../lib/format";
import { caseAgentScope, rowOfSession } from "../lib/selectors";
import { caseMemory } from "../lib/view-memory";
import type { Case } from "../types";
import { CaseLoading, CaseReadError, CaseUnavailable } from "./case-placeholders";
import { CaseScreen } from "./case-screen";

function StaleNotice({ at }: { at: number }) {
  const locale = useLocale();
  return (
    <Alert role="status" variant="warning">
      <WifiOff aria-hidden="true" />
      <AlertTitle>
        {m.cases_list_stale_read({ time: clock(new Date(at).toISOString(), locale) }, { locale })}
      </AlertTitle>
    </Alert>
  );
}

function LoadedCase({
  data: detail,
  search,
  notice,
}: {
  data: Case;
  search: CaseDetailSearch;
  notice: ReactNode;
}) {
  const navigate = useNavigate();
  const now = useMinuteNow();
  const { window, memory } = useCaseMemory();
  // A link from a session selects that session's attempt until the reader picks another one.
  const selectedId =
    search.attempt ??
    (search.session ? (rowOfSession(detail, search.session)?.attempt.id ?? null) : null);
  const { data, paging } = useCaseAttempts(detail, selectedId);
  const go = (next: CaseDetailSearch) =>
    void navigate({ to: "/cases/$id", params: { id: data.id }, search: next, replace: true });
  // The address keeps the view and the filter; only the selection changes with a click.
  const kept: CaseDetailSearch = {
    ...(search.view ? { view: search.view } : {}),
    ...(search.kind ? { kind: search.kind } : {}),
  };
  const model = useCaseView(
    data,
    selectedId,
    attemptId => go({ ...kept, ...(attemptId ? { attempt: attemptId } : {}) }),
    paging
  );
  const selection = selectedId ? { attempt: selectedId } : {};
  return (
    <AgentIdentityScopeContext value={caseAgentScope(detail)}>
      <CaseScreen
        kinds={search.kind ?? []}
        model={model}
        notice={notice}
        now={now}
        onKinds={kinds =>
          go({
            ...selection,
            view: "events",
            ...(kinds.length > 0 ? { kind: kinds } : {}),
          })
        }
        onView={view => {
          caseMemory.trigger.viewChosen({ window, view });
          go({ ...kept, ...selection, view });
        }}
        view={search.view ?? memory.view}
      />
    </AgentIdentityScopeContext>
  );
}

export function CaseDetailPage({
  id,
  search,
  onBack,
}: {
  id: string;
  search: CaseDetailSearch;
  /** Back to the list of cases, with the query that the list had. */
  onBack: (list: CaseListSearch) => void;
}) {
  const locale = useLocale();
  const { query, scopeKey } = useCase(id, search.attempt);
  const connection = useDaemonConnectionStatus();
  const { memory } = useCaseMemory();
  const back = () => onBack(memory.list);
  useCaseStream();
  const data = query.data;
  const unavailable = query.isError && isCaseUnavailable(query.error);
  useCaseTopbar(
    data && !unavailable
      ? data.origin.accessible
        ? data.title
        : m.cases_origin_denied({}, { locale })
      : null,
    back
  );

  if (unavailable) return <CaseUnavailable onBack={back} />;
  if (!data) {
    if (query.isError) {
      return (
        <div className="p-6">
          <CaseReadError
            at={null}
            onRetry={() => void query.refetch()}
            retrying={query.isFetching}
          />
        </div>
      );
    }
    return (
      <div className="p-6">
        <CaseLoading />
      </div>
    );
  }
  const notice = query.isError ? (
    <CaseReadError
      at={query.dataUpdatedAt}
      onRetry={() => void query.refetch()}
      retrying={query.isFetching}
    />
  ) : connection === "connected" ? null : (
    <StaleNotice at={query.dataUpdatedAt} />
  );
  return <LoadedCase key={scopeKey} data={data} notice={notice} search={search} />;
}
