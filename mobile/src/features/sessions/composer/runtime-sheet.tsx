import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import { View } from "react-native";

import {
  Button,
  Chip,
  Notice,
  ProviderMark,
  Row,
  SectionHeader,
  Sheet,
  Skeleton,
  Text,
} from "@/components/ui";
import { SettingsSwitch } from "@/features/settings/settings-switch";
import { haptic } from "@/lib/haptics";

import { ChoiceChip } from "../new-session/choice-chip";
import { SheetCancel, SheetConfirm } from "../sheet-buttons";
import {
  chooseModel,
  chooseProvider,
  effortChoices,
  effortLabel,
  runtimeProviders,
  sameRuntime,
  type RuntimeDraft,
} from "./runtime-draft";
import { RuntimeModels } from "./runtime-models";
import { runtimeErrorText, type RuntimeState } from "./runtime-store";

export interface RuntimeSheetProps extends RuntimeState {
  onChange(draft: RuntimeDraft): void;
  onSave(): void;
  /** Removes the saved selection, so the session runs what it used last. */
  onReset(): void;
  onRetry(): void;
  onCancel(): void;
}

/** What runs the next message: provider, model, effort, and speed. */
export function RuntimeSheet(props: RuntimeSheetProps) {
  const locale = useLocale();
  const { status, draft, current, saving, error, onSave, onCancel, onRetry } = props;
  return (
    <Sheet
      title={m.mobile_composer_runtime({}, { locale })}
      leading={<SheetCancel onPress={onCancel} />}
      trailing={
        status === "ready" && (
          <SheetConfirm
            label={m.mobile_composer_runtime_save({}, { locale })}
            enabled={draft !== null && !sameRuntime(draft, current)}
            busy={saving}
            onPress={onSave}
          />
        )
      }
      footer={
        status === "ready" &&
        error && <Notice tone="destructive" text={runtimeErrorText(error, locale)} />
      }
    >
      {status === "loading" && <RuntimeSkeleton />}
      {status === "error" && (
        <View className="px-4 py-3">
          <Notice
            tone="destructive"
            text={
              error
                ? runtimeErrorText(error, locale)
                : m.mobile_composer_runtime_load_failed({}, { locale })
            }
          >
            <Button
              label={m.mobile_composer_runtime_try_again({}, { locale })}
              variant="secondary"
              size="sm"
              onPress={onRetry}
            />
          </Notice>
        </View>
      )}
      {status === "ready" && <Choices {...props} />}
    </Sheet>
  );
}

function Choices({
  options,
  current,
  draft,
  canReset,
  saving,
  onChange,
  onReset,
}: RuntimeSheetProps) {
  const locale = useLocale();
  const providers = runtimeProviders(options, current);
  const provider = providers.find(({ id }) => id === draft?.provider);
  const model = provider?.models.find(({ id }) => id === draft?.model);
  const efforts = draft ? effortChoices(model, draft.effort) : [];
  const hasFast = Boolean(draft?.fast || model?.speeds.includes("fast"));

  const pick = (next: RuntimeDraft) => {
    haptic("selection");
    onChange(next);
  };

  return (
    <>
      <Text variant="meta" tone="muted" className="px-4">
        {m.mobile_composer_runtime_applies_next({}, { locale })}
      </Text>
      <SectionHeader title={m.mobile_composer_runtime_provider({}, { locale })} />
      <View className="flex-row px-4">
        <ChoiceChip
          label={m.mobile_composer_runtime_provider({}, { locale })}
          leading={provider && <ProviderMark provider={provider.id} size={15} />}
          value={draft?.provider ?? null}
          choices={providers.map(({ id, name }) => ({ id, title: name }))}
          emptyText={m.mobile_composer_runtime_no_provider({}, { locale })}
          disabled={saving}
          onSelect={id => pick(chooseProvider(current, id))}
        />
      </View>
      {draft && provider && provider.models.length > 0 && (
        <>
          <SectionHeader title={m.mobile_composer_runtime_model({}, { locale })} />
          <RuntimeModels
            // Each provider has its own models and its own search.
            key={provider.id}
            models={provider.models}
            selected={draft.model}
            disabled={saving}
            onSelect={next => pick(chooseModel(draft, next))}
          />
        </>
      )}
      {draft && efforts.length > 0 && (
        <>
          <SectionHeader title={m.mobile_composer_runtime_effort({}, { locale })} />
          <View className="flex-row flex-wrap gap-2 px-4 pt-1">
            <Chip
              label={
                model?.defaultEffort
                  ? m.mobile_composer_runtime_default_effort(
                      { effort: effortLabel(model.defaultEffort, locale) },
                      { locale }
                    )
                  : m.mobile_composer_runtime_default({}, { locale })
              }
              selected={draft.effort === null}
              onPress={saving ? undefined : () => pick({ ...draft, effort: null })}
            />
            {efforts.map(effort => (
              <Chip
                key={effort}
                label={effortLabel(effort, locale)}
                selected={draft.effort === effort}
                onPress={saving ? undefined : () => pick({ ...draft, effort })}
              />
            ))}
          </View>
        </>
      )}
      {draft && hasFast && (
        <View className="pt-3">
          <Row
            title={m.mobile_composer_runtime_fast({}, { locale })}
            divider={false}
            trailing={
              <SettingsSwitch
                label={m.mobile_composer_runtime_fast({}, { locale })}
                value={draft.fast}
                disabled={saving}
                onChange={fast => onChange({ ...draft, fast })}
              />
            }
          />
        </View>
      )}
      {canReset && (
        <View className="items-start px-4 pt-4">
          <Button
            label={m.mobile_composer_runtime_reset({}, { locale })}
            variant="secondary"
            size="sm"
            disabled={saving}
            onPress={onReset}
          />
        </View>
      )}
    </>
  );
}

function RuntimeSkeleton() {
  const locale = useLocale();
  return (
    <View
      className="gap-4 px-4 py-2"
      accessible
      accessibilityLabel={m.mobile_composer_runtime_loading({}, { locale })}
      accessibilityState={{ busy: true }}
    >
      <Skeleton className="h-9 w-36 rounded-pill" />
      {["w-28", "w-36", "w-24"].map(width => (
        <Skeleton key={width} className={`h-5 ${width}`} />
      ))}
    </View>
  );
}
