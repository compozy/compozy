import * as m from "@compozy/i18n/messages/mobile_ui";
import { useLocale } from "@compozy/i18n/react";
import GitMerge from "lucide-react-native/icons/git-merge";
import GitPullRequest from "lucide-react-native/icons/git-pull-request";
import GitPullRequestClosed from "lucide-react-native/icons/git-pull-request-closed";
import GitPullRequestDraft from "lucide-react-native/icons/git-pull-request-draft";
import type { ReactNode } from "react";
import { View } from "react-native";

import type { ThemeColorToken } from "@/theme/use-theme-color";

import { Icon, type IconComponent } from "./icon";
import { Text, type TextTone } from "./text";

function Outline({ label, children }: { label: string; children: ReactNode }) {
  return (
    <View
      accessible
      accessibilityLabel={label}
      className="min-h-5.5 max-w-full shrink flex-row items-center gap-1.25 rounded-pill border border-line px-2"
    >
      {children}
    </View>
  );
}

export interface LabelChipProps {
  name: string;
  /** The color that the label saved. It is user data, not a theme token. */
  color: string;
}

/** A session label: its color as a dot, its name in quiet ink. */
export function LabelChip({ name, color }: LabelChipProps) {
  const locale = useLocale();
  return (
    <Outline label={m.mobile_ui_label({ name }, { locale })}>
      <View className="size-1.75 rounded-pill" style={{ backgroundColor: color }} />
      <Text variant="badge" weight="normal" tone="secondary" numberOfLines={1} className="shrink">
        {name}
      </Text>
    </Outline>
  );
}

interface PullRequestStyle {
  icon: IconComponent;
  color: ThemeColorToken;
  tone: TextTone;
  /** The spoken state. */
  words: typeof m.mobile_ui_pull_request_open;
}

const OPEN: PullRequestStyle = {
  icon: GitPullRequest,
  color: "success",
  tone: "success",
  words: m.mobile_ui_pull_request_open,
};

const PULL_REQUEST: Readonly<Record<string, PullRequestStyle>> = {
  open: OPEN,
  draft: {
    icon: GitPullRequestDraft,
    color: "muted-foreground",
    tone: "muted",
    words: m.mobile_ui_pull_request_draft,
  },
  merged: {
    icon: GitMerge,
    color: "spectrum-violet",
    tone: "merged",
    words: m.mobile_ui_pull_request_merged,
  },
  closed: {
    icon: GitPullRequestClosed,
    color: "destructive",
    tone: "destructive",
    words: m.mobile_ui_pull_request_closed,
  },
};

export interface PullRequestChipProps {
  number: number;
  /** `open`, `draft`, `merged`, or `closed`, as the daemon reports it. */
  state: string;
}

/** The pull request of a session. The icon shape and the color both carry its state. */
export function PullRequestChip({ number, state }: PullRequestChipProps) {
  const locale = useLocale();
  const style = PULL_REQUEST[state.toLowerCase()] ?? OPEN;
  return (
    <Outline label={style.words({ number }, { locale })}>
      <Icon icon={style.icon} size={13} color={style.color} />
      <Text variant="badge" weight="normal" tone={style.tone} tabular numberOfLines={1}>
        {`#${number}`}
      </Text>
    </Outline>
  );
}
