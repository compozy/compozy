import * as m from "@compozy/i18n/messages/mobile_new_session";
import { useLocale } from "@compozy/i18n/react";
import CircleAlert from "lucide-react-native/icons/circle-alert";
import Folder from "lucide-react-native/icons/folder";
import Monitor from "lucide-react-native/icons/monitor";
import { TextInput, View } from "react-native";

import {
  Button,
  Chip,
  EmptyState,
  Icon,
  SectionHeader,
  Sheet,
  Text,
  useAnnouncement,
} from "@/components/ui";
import type { SessionAgentOption, SessionProjectOption } from "@/data/sessions";
import { useThemeColor } from "@/theme/use-theme-color";

import { ProviderMessage } from "../provider-message";
import { SheetCancel, SheetConfirm } from "../sheet-buttons";
import { AgentOptions, AgentOptionsSkeleton } from "./agent-options";
import { ChoiceChip, ChoiceChipSkeleton } from "./choice-chip";
import { newSessionErrorText, type NewSessionError } from "./start-session";

/** The computer sends the last used project first. The chip above has the complete list. */
const RECENT_PROJECTS = 6;

export interface ComputerOption {
  id: string;
  name: string;
}

export type OptionList<Option> =
  | { status: "loading" }
  | { status: "error" }
  | { status: "ready"; items: readonly Option[] };

export interface NewSessionSheetProps {
  /** Computers that answer now. Null while the list loads. */
  computers: readonly ComputerOption[] | null;
  computerId: string | null;
  projects: OptionList<SessionProjectOption>;
  /** The agents of the chosen project. "loading" until the computer sends them. */
  agents: OptionList<SessionAgentOption>;
  projectId: string | null;
  agentName: string | null;
  prompt: string;
  creating?: boolean;
  error?: NewSessionError | null;
  canStart: boolean;
  onSelectComputer(id: string): void;
  onSelectProject(id: string): void;
  onSelectAgent(name: string): void;
  onChangePrompt(prompt: string): void;
  onRetryOptions(): void;
  onStart(): void;
  onCancel(): void;
  onShowComputers(): void;
}

/** M6: a prompt, then where it runs and who does it (US-016). */
export function NewSessionSheet(props: NewSessionSheetProps) {
  const { computers, computerId, projects, prompt, creating = false, error, canStart } = props;
  const locale = useLocale();
  const placeholder = useThemeColor("subtle");
  const cursor = useThemeColor("brand");
  const cancel = <SheetCancel onPress={props.onCancel} />;

  if (computers?.length === 0) {
    return (
      <Sheet title={m.mobile_new_session_title({}, { locale })} leading={cancel}>
        <EmptyState
          icon={Monitor}
          title={m.mobile_new_session_no_computer_title({}, { locale })}
          description={m.mobile_new_session_no_computer_body({}, { locale })}
          actions={
            <Button
              label={m.mobile_new_session_see_computers({}, { locale })}
              variant="secondary"
              onPress={props.onShowComputers}
            />
          }
        />
      </Sheet>
    );
  }

  return (
    <Sheet
      title={m.mobile_new_session_title({}, { locale })}
      leading={cancel}
      trailing={
        <SheetConfirm
          label={m.mobile_new_session_start({}, { locale })}
          accessibilityLabel={m.mobile_new_session_start_session({}, { locale })}
          enabled={canStart}
          busy={creating}
          onPress={props.onStart}
        />
      }
    >
      <View className="gap-3 px-4 pt-1">
        <TextInput
          className="max-h-56 min-h-32 rounded-xl border border-line bg-card px-3.5 py-3 font-sans text-body text-foreground"
          value={prompt}
          onChangeText={props.onChangePrompt}
          editable={!creating}
          multiline
          placeholder={m.mobile_new_session_prompt_placeholder({}, { locale })}
          placeholderTextColor={placeholder}
          selectionColor={cursor}
          accessibilityLabel={m.mobile_new_session_prompt({}, { locale })}
          textAlignVertical="top"
        />
        {error && <CreateError error={error} />}
        <View className="flex-row flex-wrap gap-x-2">
          {computers ? (
            <ChoiceChip
              label={m.mobile_new_session_computer({}, { locale })}
              icon={Monitor}
              value={computerId}
              choices={computers.map(({ id, name }) => ({ id, title: name }))}
              disabled={creating}
              onSelect={props.onSelectComputer}
            />
          ) : (
            <ChoiceChipSkeleton label={m.mobile_new_session_computer({}, { locale })} />
          )}
          {projects.status === "loading" && (
            <ChoiceChipSkeleton label={m.mobile_new_session_project({}, { locale })} />
          )}
          {projects.status === "ready" && (
            <ChoiceChip
              label={m.mobile_new_session_project({}, { locale })}
              icon={Folder}
              value={props.projectId}
              choices={projects.items.map(({ id, name }) => ({ id, title: name }))}
              emptyText={m.mobile_new_session_no_projects({}, { locale })}
              disabled={creating}
              onSelect={props.onSelectProject}
            />
          )}
        </View>
      </View>
      {projects.status === "error" ? (
        <OptionsError text={m.mobile_new_session_projects_failed({}, { locale })} {...props} />
      ) : (
        <>
          <SectionHeader title={m.mobile_new_session_agent({}, { locale })} />
          <Agents {...props} />
          {projects.status === "ready" && projects.items.length > 1 && (
            <RecentProjects
              projects={projects.items}
              selected={props.projectId}
              disabled={creating}
              onSelect={props.onSelectProject}
            />
          )}
        </>
      )}
    </Sheet>
  );
}

function OptionsError({
  text,
  onRetryOptions,
}: { text: string } & Pick<NewSessionSheetProps, "onRetryOptions">) {
  const locale = useLocale();
  return (
    <View className="flex-row items-center gap-3 px-4 py-3">
      <Text variant="callout" tone="muted" className="flex-1">
        {text}
      </Text>
      <Button
        label={m.mobile_new_session_try_again({}, { locale })}
        variant="secondary"
        size="sm"
        onPress={onRetryOptions}
      />
    </View>
  );
}

function Agents({
  agents,
  computerId,
  projectId,
  agentName,
  creating = false,
  onSelectAgent,
  onRetryOptions,
}: NewSessionSheetProps) {
  const locale = useLocale();
  if (agents.status === "loading") return <AgentOptionsSkeleton />;
  if (agents.status === "error") {
    return (
      <OptionsError
        text={m.mobile_new_session_agents_failed({}, { locale })}
        onRetryOptions={onRetryOptions}
      />
    );
  }
  if (agents.items.length === 0) {
    return (
      <Text variant="callout" tone="muted" className="px-4 py-2">
        {m.mobile_new_session_no_agents({}, { locale })}
      </Text>
    );
  }
  return (
    <AgentOptions
      // Each project has its own agents and its own first rows.
      key={`${computerId}:${projectId}`}
      agents={agents.items}
      selected={agentName}
      disabled={creating}
      onSelect={onSelectAgent}
    />
  );
}

function RecentProjects({
  projects,
  selected,
  disabled,
  onSelect,
}: {
  projects: readonly SessionProjectOption[];
  selected: string | null;
  disabled: boolean;
  onSelect(id: string): void;
}) {
  const locale = useLocale();
  const recent = projects.filter(({ id }) => id !== selected).slice(0, RECENT_PROJECTS);
  return (
    <>
      <SectionHeader title={m.mobile_new_session_recent_projects({}, { locale })} />
      <View className="flex-row flex-wrap gap-2 px-4 pt-1">
        {recent.map(({ id, name }) => (
          <Chip key={id} label={name} onPress={disabled ? undefined : () => onSelect(id)} />
        ))}
      </View>
    </>
  );
}

function CreateError({ error }: { error: NewSessionError }) {
  const { title, detail } = newSessionErrorText(error, useLocale());
  useAnnouncement([title, detail].filter(Boolean).join(" "));
  return (
    <View
      className="flex-row gap-2.5 rounded-xl bg-destructive-tint px-3.5 py-3"
      accessible
      accessibilityRole="alert"
      accessibilityLiveRegion="polite"
    >
      <View className="pt-0.5">
        <Icon icon={CircleAlert} size={16} color="destructive" />
      </View>
      <View className="flex-1 gap-0.5">
        <ProviderMessage variant="callout" tone="destructive" weight="medium">
          {title}
        </ProviderMessage>
        {detail && (
          <ProviderMessage variant="meta" tone="destructive">
            {detail}
          </ProviderMessage>
        )}
      </View>
    </View>
  );
}
