import { useLocale } from "@compozy/i18n/react";
import Folder from "lucide-react-native/icons/folder";
import GitBranch from "lucide-react-native/icons/git-branch";
import Monitor from "lucide-react-native/icons/monitor";
import { Pressable, View } from "react-native";

import {
  Icon,
  LabelChip,
  ProviderMark,
  PullRequestChip,
  Sheet,
  StateGlyph,
  Text,
  type IconComponent,
} from "@/components/ui";
import { SessionAgentFace, useAgentName } from "@/features/agents/session-agent-face";

import { projectName } from "../session-status";
import { SESSION_ACTION_ICON } from "./session-action-icons";
import { sessionMenu, type SessionAction, type SessionMenuItem } from "./session-menu";
import { agentFaceState, faceState, rowView, sessionModelText } from "./session-row-model";
import type { ListedSession } from "./session-threads";

export interface SessionActionsSheetProps {
  row: ListedSession;
  now: Date;
  onAction(action: SessionAction): void;
}

/** Long press on a row: a preview of the session, then every verb that it can take now. */
export function SessionActionsSheet({ row, now, onAction }: SessionActionsSheetProps) {
  const locale = useLocale();
  const live = row.staleLabel === null;
  return (
    <Sheet>
      <SessionPreview row={row} now={now} />
      {sessionMenu(row.session, live, locale).map(group => (
        <View key={group[0]!.action} className="mx-4 border-t border-line-soft py-1.5">
          {group.map(item => (
            <ActionRow key={item.action} item={item} onPress={() => onAction(item.action)} />
          ))}
        </View>
      ))}
    </Sheet>
  );
}

function SessionPreview({ row, now }: { row: ListedSession; now: Date }) {
  const locale = useLocale();
  const { session, computerName, signal, staleLabel } = row;
  const live = staleLabel === null;
  const agentName = useAgentName({ ...row.ref, agentName: session.agent_name });
  const view = rowView(row, { child: false, branch: null, now, locale, agentName });
  const model = sessionModelText(session);
  const project = projectName(session, locale);
  const labels = (session.session_labels ?? []).filter(label => !label.archived);
  const status = view.detail.tone === "model" ? signal.label : view.detail.text;
  return (
    <View className="gap-3 px-4 pb-4 pt-1">
      <View className="flex-row items-center gap-3.5">
        <SessionAgentFace
          computerId={row.ref.computerId}
          workspaceId={row.ref.workspaceId}
          agentName={session.agent_name}
          size={44}
          state={row.agent ? agentFaceState(row) : live ? faceState(signal.glyph) : "idle"}
          decorative
        />
        <View className="min-w-0 flex-1">
          <Text variant="heading" numberOfLines={2} accessibilityRole="header">
            {view.title}
          </Text>
          {view.subtitle && (
            <Text variant="meta" tone="muted" numberOfLines={1}>
              {view.subtitle}
            </Text>
          )}
          <View className="mt-0.5 flex-row items-center gap-1.5">
            <StateGlyph state={view.glyph} size={12} />
            <Text variant="meta" tone="muted" numberOfLines={1} className="shrink">
              {[status, ...view.notes, view.time].join(" · ")}
            </Text>
          </View>
        </View>
      </View>
      <View className="flex-row flex-wrap items-center gap-x-4 gap-y-1.5">
        <View className="max-w-full flex-row items-center gap-1.5">
          <ProviderMark provider={session.provider} size={15} muted={!live} />
          <Text variant="caption" tone="secondary" numberOfLines={1} className="shrink">
            {[session.agent_name, model].filter(Boolean).join(" · ")}
          </Text>
        </View>
        {project && <Fact icon={Folder} text={project} />}
        <Fact icon={Monitor} text={computerName} />
        {session.branch && <Fact icon={GitBranch} text={session.branch} />}
      </View>
      {(view.pullRequest || labels.length > 0) && (
        <View className="flex-row flex-wrap items-center gap-1.5">
          {view.pullRequest && (
            <PullRequestChip number={view.pullRequest.number} state={view.pullRequest.state} />
          )}
          {labels.map(label => (
            <LabelChip key={label.id} name={label.name} color={label.color} />
          ))}
        </View>
      )}
    </View>
  );
}

function Fact({ icon, text }: { icon: IconComponent; text: string }) {
  return (
    <View className="max-w-full flex-row items-center gap-1.5">
      <Icon icon={icon} size={14} color="muted-foreground" />
      <Text variant="caption" tone="secondary" numberOfLines={1} className="shrink">
        {text}
      </Text>
    </View>
  );
}

function ActionRow({ item, onPress }: { item: SessionMenuItem; onPress(): void }) {
  const { action, label, destructive = false } = item;
  return (
    <Pressable
      className="-mx-1.5 min-h-12 flex-row items-center gap-3 rounded-lg px-1.5 py-2.5 active:bg-surface-2"
      accessibilityRole="button"
      onPress={onPress}
    >
      <Icon
        icon={SESSION_ACTION_ICON[action]}
        size={19}
        color={destructive ? "destructive" : "muted-foreground"}
      />
      <Text variant="item" weight="normal" tone={destructive ? "destructive" : "default"}>
        {label}
      </Text>
    </Pressable>
  );
}
