/** The route of the cases list: the address owns the query, and the daemon owns the answer. */
import { useCasesPage } from "../hooks/use-cases-page";
import { useCasesTopbar } from "../hooks/use-cases-topbar";
import type { CaseListSearch } from "../lib/case-search";
import { CaseList } from "./case-list";

export function CasesPage({ search, onBack }: { search: CaseListSearch; onBack: () => void }) {
  useCasesTopbar(onBack);
  const { model, fields, now, online, pausedAgents } = useCasesPage(search);
  return (
    <CaseList fields={fields} model={model} now={now} online={online} pausedAgents={pausedAgents} />
  );
}
