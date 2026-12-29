import {
  isReachRequest,
  pendingInteractionPermission,
  permissionCardModel,
  reachQuestion,
  type PermissionCardModel,
  type PermissionChoice,
  type PermissionRequest,
} from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_needs_you";
import { useLocale } from "@compozy/i18n/react";
import ChevronDown from "lucide-react-native/icons/chevron-down";
import ChevronUp from "lucide-react-native/icons/chevron-up";
import Folder from "lucide-react-native/icons/folder";
import TriangleAlert from "lucide-react-native/icons/triangle-alert";
import { useMemo, useState } from "react";
import { Pressable, useWindowDimensions, View } from "react-native";

import { Button, Dock, Icon, Text } from "@/components/ui";

import { AnswerProblemLine, AskBody, OutcomeReceipt } from "./card-parts";
import { decisionLabel, decisionShortLabel } from "./interaction-copy";
import type { NeedsYouEntry } from "./needs-you-store";
import { choiceVariant, MAX_ROW, permissionChoiceLayout } from "./permission-choices";
import {
  describePermission,
  detailsShown,
  permissionFolder,
  permissionNote,
  permissionTitle,
  type PermissionSubject,
} from "./permission-request";
import { reachPlaceName } from "./reach-place";
import { permissionIcon } from "./request-icon";
import { RequestChange, RequestText } from "./request-text";
import { permissionToolName, terminalRisk, type TerminalRisk } from "./terminal-request";

/** Above this Dynamic Type scale, or on a narrower screen, three choices do not fit in one row. */
const STACK_FONT_SCALE: Record<Locale, number> = { en: 1.15, "pt-BR": 1.08 };
const STACK_WIDTH = 350;
/** Each choice gets the width of its words and an equal part of the space that remains. */
const ROW_CLASS = "min-w-0 shrink grow basis-auto";

export interface PermissionCardProps {
  entry: NeedsYouEntry;
  /** The card replaces the composer of the session, so its body scrolls in a limited height. */
  docked?: boolean;
  /** "1/2" when more requests wait behind this one. */
  count?: string | null;
  /** Project and computer, when nothing around the card names them. */
  place?: string | null;
  onDecide?(decision: string): void;
}

/** The request of a card: the action, what it changes, and the place when the question has one. */
function useAskedPermission({ item: { interaction }, permission: loaded }: NeedsYouEntry) {
  const card = permissionCardModel(interaction, loaded);
  const isReach = isReachRequest({
    supportedDecisions: card.choices.map(({ decision }) => decision),
  });
  // The pending row has the place and the action too, for the time before the transcript loads.
  const request = useMemo(
    () => loaded ?? (isReach ? pendingInteractionPermission(interaction) : null),
    [loaded, isReach, interaction]
  );
  const reach = useMemo(() => request && reachQuestion(request), [request]);
  // Without its place, the input of a reach question is not the action.
  const permission = isReach ? (reach?.action ?? null) : request;
  const subject = useMemo(() => describePermission(permission), [permission]);
  const tool = permissionToolName(permission, card.toolId ?? card.title);
  // The computer refuses an irreversible command before a reach question, and sends no `risk`.
  const input = permission?.toolInput ?? {};
  const risk = terminalRisk(tool, reach ? { risk: "ordinary", ...input } : input);
  return { card, isReach, reach, permission, subject, tool, risk };
}

/** The title of the card, and the words under it. */
function permissionWords(
  { card, isReach, reach, subject, tool }: ReturnType<typeof useAskedPermission>,
  locale: Locale
): { title: string; note: string | null } {
  const action = permissionTitle(tool, subject, locale);
  if (reach) {
    const place = reachPlaceName(reach.place, locale);
    return {
      title: m.mobile_needs_you_reach_title({ agent: reach.agent, place }, { locale }),
      note: isReach ? action : permissionNote(card.title, subject),
    };
  }
  if (isReach) {
    // The title of the computer names the place while the request is not loaded.
    return { title: m.mobile_needs_you_reach_elsewhere({}, { locale }), note: card.title };
  }
  return { title: action, note: permissionNote(card.title, subject) };
}

/**
 * M8: what the agent wants to do, and every choice that it offers (US-018). A reach question leads
 * with the place and shows the action itself, because one answer covers both.
 */
export function PermissionCard({
  entry,
  docked = false,
  count,
  place,
  onDecide,
}: PermissionCardProps) {
  const locale = useLocale();
  const { phase, item } = entry;
  const asked = useAskedPermission(entry);
  const { card, isReach, permission, subject, tool, risk } = asked;
  const { title, note } = permissionWords(asked, locale);
  // The computer removes private fields from the pending row, so only the transcript is complete.
  const complete = entry.permission !== null && detailsShown(permission, subject, tool);
  return (
    <View className="gap-3">
      <Dock.Head icon={permissionIcon(tool, subject)} title={title} count={count ?? undefined} />
      <AskBody docked={docked}>
        <Details
          card={card}
          note={note}
          permission={permission}
          subject={subject}
          risk={risk}
          complete={complete}
        />
        {place && (
          <Text variant="mono" tone="muted">
            {place}
          </Text>
        )}
      </AskBody>
      {phase.kind === "settled" ? (
        <OutcomeReceipt phase={phase} question={false} reach={isReach} />
      ) : (
        <>
          {phase.kind === "idle" && phase.problem && (
            <AnswerProblemLine problem={phase.problem} computerName={item.computerName} />
          )}
          <Choices
            choices={card.choices}
            reach={isReach}
            // The computer remembers a place, not the command, so each choice stays.
            risk={permission && !isReach ? risk : "ordinary"}
            detailsShown={complete}
            pending={phase.kind === "idle" ? null : phase.choice}
            onDecide={onDecide}
          />
        </>
      )}
    </View>
  );
}

/** What the tool will do, and every warning about it. */
function Details({
  card,
  note,
  permission,
  subject,
  risk,
  complete,
}: {
  card: PermissionCardModel;
  /** The words under the title. */
  note: string | null;
  permission: PermissionRequest | null;
  subject: PermissionSubject | null;
  risk: TerminalRisk;
  /** False when the card cannot show a part of the request. */
  complete: boolean;
}) {
  const locale = useLocale();
  const folder = permissionFolder(permission);
  return (
    <>
      {note && (
        <Text variant="callout" tone="muted">
          {note}
        </Text>
      )}
      {card.description && (
        <Text variant="callout" tone="muted">
          {card.description}
        </Text>
      )}
      {risk === "irreversible" && <CannotBeUndone />}
      {subject && <Subject subject={subject} />}
      {!complete && (
        <Text variant="callout" tone="warning">
          {m.mobile_needs_you_incomplete({}, { locale })}
        </Text>
      )}
      {permission && risk === "unclassifiable" && (
        <Text variant="meta" tone="muted">
          {m.mobile_needs_you_unclassified({}, { locale })}
        </Text>
      )}
      {folder && <FolderLine folder={folder} />}
    </>
  );
}

/** The words of the desktop (`web/src/systems/terminal/components/terminal-approval-detail.tsx`). */
function CannotBeUndone() {
  const locale = useLocale();
  return (
    <View className="flex-row items-center gap-1.5">
      <Icon icon={TriangleAlert} size={15} color="destructive" />
      <Text variant="meta" weight="semibold" tone="destructive" className="shrink">
        {m.mobile_needs_you_irreversible({}, { locale })}
      </Text>
    </View>
  );
}

function FolderLine({ folder }: { folder: string }) {
  const locale = useLocale();
  return (
    <View
      className="flex-row items-start gap-1.5"
      accessible
      accessibilityLabel={m.mobile_needs_you_in_folder({ folder }, { locale })}
    >
      <View className="pt-1">
        <Icon icon={Folder} size={13} color="muted-foreground" />
      </View>
      <Text variant="mono" tone="muted" className="min-w-0 flex-1">
        {folder}
      </Text>
    </View>
  );
}

/** The name of a language for `highlightCode`. A path has none. */
const LANGUAGE = { command: "bash", text: "json", resource: "text" };

function Subject({ subject }: { subject: PermissionSubject }) {
  const locale = useLocale();
  if (subject.kind === "change") return <RequestChange change={subject} />;
  return (
    <RequestText
      text={subject.text}
      language={LANGUAGE[subject.kind]}
      moreLabel={
        subject.kind === "command"
          ? m.mobile_needs_you_full_command({}, { locale })
          : m.mobile_needs_you_full_request({}, { locale })
      }
    />
  );
}

/** Up to three choices in the desktop order. The other ones open with "More choices". */
function Choices({
  choices,
  reach,
  risk,
  detailsShown,
  pending,
  onDecide,
}: {
  choices: readonly PermissionChoice[];
  reach: boolean;
  risk: TerminalRisk;
  detailsShown: boolean;
  pending: string | null;
  onDecide?(decision: string): void;
}) {
  const locale = useLocale();
  const { fontScale, width } = useWindowDimensions();
  const [opened, setOpened] = useState(false);
  const { row, more } = permissionChoiceLayout(choices, risk);
  const open = opened || more.some(({ decision }) => decision === pending);
  const stacked = fontScale > STACK_FONT_SCALE[locale] || width < STACK_WIDTH;
  const crowded = row.length === MAX_ROW;
  const button = (choice: PermissionChoice, className: string) => (
    <Button
      key={choice.decision}
      label={
        crowded && className === ROW_CLASS
          ? decisionShortLabel(choice.decision, locale, reach)
          : decisionLabel(choice.decision, locale, reach)
      }
      // The short label drops "once", so a screen reader gets the full one.
      accessibilityLabel={decisionLabel(choice.decision, locale, reach)}
      size={className === ROW_CLASS ? "row" : "md"}
      variant={choiceVariant(choice, { detailsShown, risk })}
      loading={pending === choice.decision}
      disabled={pending !== null && pending !== choice.decision}
      onPress={() => onDecide?.(choice.decision)}
      className={className}
    />
  );
  return (
    <View className="border-t border-line-soft pt-3">
      {stacked ? (
        // In a column, the main action comes first.
        <View className="gap-2">{[...row].reverse().map(choice => button(choice, "w-full"))}</View>
      ) : (
        <View className="flex-row gap-1.75">{row.map(choice => button(choice, ROW_CLASS))}</View>
      )}
      {open && more.length > 0 && (
        <View className="gap-2 pt-2">{more.map(choice => button(choice, "w-full"))}</View>
      )}
      {more.length > 0 && (
        <Pressable
          accessibilityRole="button"
          accessibilityState={{ expanded: open }}
          onPress={() => setOpened(!open)}
          className="-mb-2 min-h-11 flex-row items-center justify-center gap-1 active:opacity-70"
        >
          <Text variant="meta" tone="muted">
            {open
              ? m.mobile_needs_you_fewer_choices({}, { locale })
              : m.mobile_needs_you_more_choices({}, { locale })}
          </Text>
          <Icon icon={open ? ChevronDown : ChevronUp} size={14} color="muted-foreground" />
        </Pressable>
      )}
    </View>
  );
}
