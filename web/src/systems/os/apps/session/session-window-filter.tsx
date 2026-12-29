import {
  SessionListFilterButton,
  SessionListFilterChips,
  type SessionListFilterProps,
  type SessionWindowFilters,
} from "@/systems/session";
import { SessionListModelProvider } from "@/systems/session/components/session-list/session-list-model-provider";

interface SessionWindowFilterProps {
  window: SessionWindowFilters;
  /** Null when no computer can filter by labels. */
  labels: SessionListFilterProps["labels"];
  testIdPrefix: string;
}

function controlProps({ window, labels, testIdPrefix }: SessionWindowFilterProps) {
  const { agents, filters, projects, setFilters } = window;
  return { agents, filters, projects, onChange: setFilters, labels, testIdPrefix };
}

/** The Filter of the window in the head of the board and of the map. The list has the same one. */
export function SessionWindowFilterButton(props: SessionWindowFilterProps) {
  return (
    <SessionListModelProvider>
      <SessionListFilterButton {...controlProps(props)} />
    </SessionListModelProvider>
  );
}

/** The filters that are on, over the board or the map. These views have no search field. */
export function SessionWindowFilterChips(props: SessionWindowFilterProps) {
  const { search, setSearch } = props.window;
  return (
    <div className="pt-2 empty:hidden">
      <SessionListModelProvider>
        <SessionListFilterChips
          {...controlProps(props)}
          search={{ text: search, onClear: () => setSearch("") }}
        />
      </SessionListModelProvider>
    </div>
  );
}
