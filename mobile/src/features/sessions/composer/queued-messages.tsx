import * as m from "@compozy/i18n/messages/mobile_composer";
import { useLocale } from "@compozy/i18n/react";
import { MenuView, type MenuAction } from "@expo/ui/community/menu";
import Ellipsis from "lucide-react-native/icons/ellipsis";
import ListPlus from "lucide-react-native/icons/list-plus";
import { useId, useRef, useState } from "react";
import { ScrollView, View } from "react-native";
import Svg, { Defs, LinearGradient, Rect, Stop } from "react-native-svg";

import { Icon, Text } from "@/components/ui";
import { cn } from "@/lib/cn";
import { useThemeColor } from "@/theme/use-theme-color";

import {
  queuedFacts,
  queuedPreviewText,
  type QueueAction,
  type QueuedPrompt,
} from "./queued-prompts";

export interface QueuedMessagesProps {
  queued: readonly QueuedPrompt[];
  /** A turn runs, so a queued message can join it. */
  canSteer: boolean;
  onAction(action: QueueAction, prompt: QueuedPrompt): void;
}

/** The waiting messages above the field. A long list scrolls, and a fade shows that it goes on. */
export function QueuedMessages({ queued, canSteer, onAction }: QueuedMessagesProps) {
  const sizes = useRef({ frame: 0, content: 0, offset: 0 });
  const [more, setMore] = useState(false);
  /** A scroll draws the list again only when the fade appears or goes away. */
  const measure = (change: Partial<typeof sizes.current>) => {
    sizes.current = { ...sizes.current, ...change };
    const { frame, content, offset } = sizes.current;
    // A fraction of a point can stay below the end of the list.
    setMore(frame > 0 && content - frame - offset > 1);
  };
  return (
    <View>
      <ScrollView
        className="max-h-36 grow-0"
        keyboardShouldPersistTaps="handled"
        alwaysBounceVertical={false}
        scrollEventThrottle={32}
        onLayout={event => measure({ frame: event.nativeEvent.layout.height })}
        onContentSizeChange={(_width, height) => measure({ content: height })}
        onScroll={event => measure({ offset: event.nativeEvent.contentOffset.y })}
      >
        {/* react-doctor-disable-next-line react-doctor/rn-no-scrollview-mapped-list -- These are only the messages that wait for one turn. The rows have different heights, and max-h-36 clips them. */}
        {queued.map((prompt, index) => (
          <QueuedRow
            key={prompt.id}
            prompt={prompt}
            canSteer={canSteer}
            first={index === 0}
            onAction={action => onAction(action, prompt)}
          />
        ))}
      </ScrollView>
      {more && <EndFade />}
    </View>
  );
}

/** The last visible row melts into the background, so a cut row does not look like the end. */
function EndFade() {
  const id = useId();
  const background = useThemeColor("background");
  return (
    <View pointerEvents="none" className="absolute inset-x-0 bottom-0 h-10">
      <Svg width="100%" height="100%">
        <Defs>
          <LinearGradient id={id} x1="0" y1="0" x2="0" y2="1">
            <Stop offset={0} stopColor={background} stopOpacity={0} />
            <Stop offset={1} stopColor={background} stopOpacity={1} />
          </LinearGradient>
        </Defs>
        <Rect width="100%" height="100%" fill={`url(#${id})`} />
      </Svg>
    </View>
  );
}

/** The words come from the language of the app at each render. */
const ACTION: Record<
  QueueAction,
  { title: typeof m.mobile_composer_queued_edit } & Pick<MenuAction, "image" | "attributes">
> = {
  edit: { title: m.mobile_composer_queued_edit, image: "pencil" },
  steer: { title: m.mobile_composer_queued_steer, image: "arrow.turn.down.right" },
  remove: {
    title: m.mobile_composer_queued_remove,
    image: "trash",
    attributes: { destructive: true },
  },
};

/** One waiting message. Its menu has only the changes that the computer accepts. */
function QueuedRow({
  prompt,
  canSteer,
  first,
  onAction,
}: {
  prompt: QueuedPrompt;
  canSteer: boolean;
  first: boolean;
  onAction(action: QueueAction): void;
}) {
  const locale = useLocale();
  const preview = queuedPreviewText(prompt, locale);
  const facts = queuedFacts(prompt, locale);
  const actions = prompt.actions.filter(action => action !== "steer" || canSteer);
  return (
    <View
      className={cn("min-h-11 flex-row items-center pl-1.5", !first && "border-t border-line-soft")}
    >
      <View
        className="flex-1 flex-row items-center gap-2.5 py-1.5"
        accessible
        accessibilityLabel={[m.mobile_composer_queued({}, { locale }), preview, ...facts].join(
          ", "
        )}
      >
        <Icon icon={ListPlus} size={15} color="subtle" />
        <View className="flex-1">
          <Text variant={prompt.code ? "mono" : "callout"} numberOfLines={1}>
            {preview}
          </Text>
          {facts.length > 0 && (
            <Text variant="meta" tone="muted" numberOfLines={1}>
              {facts.join(" · ")}
            </Text>
          )}
        </View>
      </View>
      {actions.length > 0 && (
        <MenuView
          actions={actions.map(action => ({
            ...ACTION[action],
            id: action,
            title: ACTION[action].title({}, { locale }),
          }))}
          onPressAction={({ nativeEvent }) => {
            const action = actions.find(id => id === nativeEvent.event);
            if (action) onAction(action);
          }}
        >
          <View
            className="size-11 items-center justify-center"
            accessible
            accessibilityRole="button"
            accessibilityLabel={m.mobile_composer_queued_actions({ message: preview }, { locale })}
          >
            <Icon icon={Ellipsis} size={18} color="muted-foreground" />
          </View>
        </MenuView>
      )}
    </View>
  );
}
