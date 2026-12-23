/** The route of one case: reads it, keeps the selection in the address, and shows every read state. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { useQuery } from "@tanstack/react-query";
import { useNavigate } from "@tanstack/react-router";
import type { ReactNode } from "react";

import { Alert, AlertTitle } from "@compozy/ui";
import { WifiOff } from "@compozy/ui/icons";

import { useDaemonConnectionStatus } from "@/systems/status";

import { isCaseUnavailable } from "../adapters/cases-api";
import { useCaseTopbar } from "../hooks/use-case-topbar";
import { useCaseView } from "../hooks/use-case-view";
import { useMinuteNow } from "../hooks/use-minute-now";
import type { CaseDetailSearch } from "../lib/case-search";
import { clock } from "../lib/format";
import { caseOptions } from "../lib/query-options";
import { rowOfSession } from "../lib/selectors";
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
  data,
  search,
  notice,
}: {
  data: Case;
  search: CaseDetailSearch;
  notice: ReactNode;
}) {
  const navigate = useNavigate();
  const now = useMinuteNow();
  // A link from a session selects that session's attempt until the reader picks another one.
  const selectedId =
    search.attempt ??
    (search.session ? (rowOfSession(data, search.session)?.attempt.id ?? null) : null);
  const model = useCaseView(
    data,
    selectedId,
    attemptId =>
      void navigate({
        to: "/cases/$id",
        params: { id: data.id },
        search: attemptId ? { attempt: attemptId } : {},
        replace: true,
      })
  );
  return <CaseScreen model={model} notice={notice} now={now} />;
}

export function CaseDetailPage({
  id,
  search,
  onBack,
}: {
  id: string;
  search: CaseDetailSearch;
  /** Back to the list of cases. */
  onBack: () => void;
}) {
  const locale = useLocale();
  // The key is the case alone: a later selection stays on the client and reads nothing.
  const query = useQuery(caseOptions(id, search.attempt));
  const connection = useDaemonConnectionStatus();
  const data = query.data;
  const unavailable = query.isError && isCaseUnavailable(query.error);
  useCaseTopbar(
    data && !unavailable
      ? data.origin.accessible
        ? data.title
        : m.cases_origin_denied({}, { locale })
      : null,
    onBack
  );

  if (unavailable) return <CaseUnavailable onBack={onBack} />;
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
  return <LoadedCase data={data} notice={notice} search={search} />;
}
