import * as m from "@compozy/i18n/messages/mobile_list";
import { useLocale } from "@compozy/i18n/react";
import Tag from "lucide-react-native/icons/tag";
import { useState } from "react";
import { View } from "react-native";

import {
  Button,
  EmptyState,
  Notice,
  SearchField,
  SectionHeader,
  Sheet,
  Skeleton,
  Text,
} from "@/components/ui";
import type { SessionLabel, SessionLabelCatalog } from "@/data/session-actions";
import { haptic } from "@/lib/haptics";

import { ChoiceRow } from "./choice-row";
import { actionFailureReason } from "./session-action-failure";
import { labelSections } from "./session-labels-model";

/** A shorter list needs no search. */
const SEARCH_FROM = 9;

export type SessionLabelsState =
  | { status: "loading" }
  | { status: "error"; cause: unknown }
  | { status: "ready"; catalog: SessionLabelCatalog; assigned: ReadonlySet<string> };

export interface SessionLabelsSheetProps {
  title: string;
  state: SessionLabelsState;
  /** A change is on its way to the computer. */
  busy?: boolean;
  /** What the last change threw. Null when it worked. */
  failure?: { cause: unknown } | null;
  onToggle(label: SessionLabel): void;
  onRetry(): void;
}

/** The labels of one session. Each tap changes the session at once, as on the desktop. */
export function SessionLabelsSheet(props: SessionLabelsSheetProps) {
  const { title, state, busy = false, failure = null, onToggle, onRetry } = props;
  const locale = useLocale();
  return (
    <Sheet title={m.mobile_list_labels({}, { locale })}>
      <Text variant="meta" tone="muted" numberOfLines={1} className="px-4 pb-1 text-center">
        {title}
      </Text>
      {failure && (
        <View className="px-4 pt-2">
          <Notice tone="destructive" text={actionFailureReason(failure.cause, locale)} />
        </View>
      )}
      {state.status === "loading" && <LabelsSkeleton />}
      {state.status === "error" && (
        <View className="px-4 pt-2">
          <Notice
            tone="destructive"
            text={m.mobile_list_couldnt_load_labels(
              { reason: actionFailureReason(state.cause, locale) },
              { locale }
            )}
          >
            <Button
              label={m.mobile_list_try_again({}, { locale })}
              variant="secondary"
              size="sm"
              onPress={onRetry}
            />
          </Notice>
        </View>
      )}
      {state.status === "ready" && (
        <LabelPicker
          catalog={state.catalog}
          assigned={state.assigned}
          busy={busy}
          onToggle={onToggle}
        />
      )}
    </Sheet>
  );
}

function LabelPicker({
  catalog,
  assigned,
  busy,
  onToggle,
}: {
  catalog: SessionLabelCatalog;
  assigned: ReadonlySet<string>;
  busy: boolean;
  onToggle(label: SessionLabel): void;
}) {
  const locale = useLocale();
  const [search, setSearch] = useState("");
  if (catalog.labels.length === 0) {
    return (
      <EmptyState
        icon={Tag}
        title={m.mobile_list_no_labels_yet({}, { locale })}
        description={m.mobile_list_create_labels({}, { locale })}
      />
    );
  }
  const sections = labelSections(catalog, assigned, search, locale);
  return (
    <>
      {catalog.labels.length >= SEARCH_FROM && (
        <View className="px-4 pt-2">
          <SearchField
            value={search}
            onChangeText={setSearch}
            onClear={() => setSearch("")}
            placeholder={m.mobile_list_search_labels({}, { locale })}
          />
        </View>
      )}
      {sections.length === 0 && (
        <Text variant="callout" tone="muted" className="px-4 py-6 text-center">
          {m.mobile_list_no_labels_found({}, { locale })}
        </Text>
      )}
      {sections.map(({ id, title, single, labels }) => (
        <View key={id}>
          {title && <SectionHeader title={title} />}
          <View className="px-4">
            {labels.map(label => (
              <ChoiceRow
                key={label.id}
                label={label.name}
                detail={label.archived ? m.mobile_list_archived({}, { locale }) : undefined}
                leading={
                  <View
                    className="size-2.5 rounded-pill"
                    style={{ backgroundColor: label.color }}
                  />
                }
                // A tap on the chosen label of a single group removes it.
                pick={single ? "one" : "many"}
                selected={assigned.has(label.id)}
                disabled={busy}
                onPress={() => {
                  haptic("selection");
                  onToggle(label);
                }}
              />
            ))}
          </View>
        </View>
      ))}
    </>
  );
}

function LabelsSkeleton() {
  const locale = useLocale();
  return (
    <View
      className="gap-1 px-4 pt-2"
      accessible
      accessibilityLabel={m.mobile_list_loading_labels({}, { locale })}
    >
      {["w-24", "w-32", "w-20", "w-28"].map(width => (
        <View key={width} className="min-h-11 flex-row items-center gap-3">
          <Skeleton className="size-2.5 rounded-pill" />
          <Skeleton className={`h-3.5 ${width}`} />
        </View>
      ))}
    </View>
  );
}
