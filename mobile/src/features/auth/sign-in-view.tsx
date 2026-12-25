import * as m from "@compozy/i18n/messages/mobile_auth";
import { useLocale } from "@compozy/i18n/react";
import { StatusBar } from "expo-status-bar";
import { useEffect, useEffectEvent, useState } from "react";
import { ActivityIndicator, Pressable, ScrollView, View } from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
import { ScopedTheme } from "uniwind";

import { Button, Text, useAnnouncement } from "@/components/ui";
import type { AuthProvider } from "@/data/types";
import { LanguageButton } from "@/features/language/language-button";
import { LINKS, openLink, openSupport } from "@/lib/links";
import { useThemeColor } from "@/theme/use-theme-color";

import { ProviderLogo } from "./provider-logo";
import {
  PROVIDER_LABEL,
  signInMessage,
  type SignInMessage,
  type SignInState,
} from "./sign-in-state";
import { Reveal } from "./welcome/reveal";
import { useSceneClock } from "./welcome/use-scene-clock";
import { SCENE_BACKGROUND } from "./welcome/wave-scene";
import { MIN_ART_HEIGHT, WelcomeArt } from "./welcome/welcome-art";

/** Start of each part of the entrance in ms. */
const ENTER = { headline: 700, buttons: 850, language: 900, legal: 950 };
/** The text and the buttons show after this time also when the symbol does not load. */
const SYMBOL_WAIT_MS = 1000;

const CONTINUE = {
  apple: m.mobile_auth_continue_apple,
  google: m.mobile_auth_continue_google,
  github: m.mobile_auth_continue_github,
} satisfies Record<AuthProvider, unknown>;

export interface SignInViewProps {
  state: SignInState;
  /** Text about a sign-out or a deletion that needs a word. It shows until a new attempt. */
  signOutNotice?: string | null;
  /** Plays the entrance from the frame of the native splash. Only a cold start has it. */
  entrance?: boolean;
  /** Another screen is over this one, so the art stops. */
  paused?: boolean;
  /** A fixed time of the art in ms, so a capture is repeatable. */
  time?: number;
  /** The first frame is on the screen, so the native splash can go. */
  onShown?(): void;
  onLanguage(): void;
  onProvider(provider: AuthProvider): void;
  onRetry(): void;
}

/** M1 sign-in: the welcome screen. It is dark in both themes. The route owns the sign-in flow. */
export function SignInView(props: SignInViewProps) {
  return (
    <ScopedTheme theme="dark">
      <StatusBar style="light" />
      <Welcome {...props} />
    </ScopedTheme>
  );
}

function Welcome({
  state,
  signOutNotice,
  entrance = false,
  paused = false,
  time,
  onShown,
  onLanguage,
  onProvider,
  onRetry,
}: SignInViewProps) {
  const locale = useLocale();
  const insets = useSafeAreaInsets();
  const [screen, setScreen] = useState<{ width: number; height: number } | null>(null);
  const [artHeight, setArtHeight] = useState<number | null>(null);
  const [shown, setShown] = useState(false);
  const ms = useSceneClock({ time, entrance, running: shown && !paused });

  // The symbol or the timer shows the screen. The second one changes nothing.
  const show = () => {
    if (shown) return;
    setShown(true);
    onShown?.();
  };
  const showLate = useEffectEvent(show);

  useEffect(() => {
    if (shown) return;
    const timer = setTimeout(() => showLate(), SYMBOL_WAIT_MS);
    return () => clearTimeout(timer);
  }, [shown]);

  // The sign-out notice belongs to the resting screen. A new attempt replaces it.
  const notice = state.status === "idle" ? signOutNotice : null;
  const message: SignInMessage | null = notice
    ? { text: notice, action: null }
    : signInMessage(state, locale);

  return (
    <View className="flex-1" style={{ backgroundColor: SCENE_BACKGROUND }}>
      <ScrollView
        className="flex-1"
        alwaysBounceVertical={false}
        contentContainerClassName="grow"
        onLayout={({ nativeEvent: { layout } }) =>
          setScreen({ width: layout.width, height: layout.height })
        }
      >
        {screen && artHeight !== null && (
          <WelcomeArt
            stage={{ width: screen.width, screenHeight: screen.height, artHeight }}
            ms={ms}
            onShown={show}
          />
        )}
        <View
          className="grow"
          style={{ minHeight: MIN_ART_HEIGHT }}
          onLayout={event => setArtHeight(event.nativeEvent.layout.height)}
        />
        <View
          className="w-full max-w-110 self-center"
          // The legal line ends 46 pt above the edge of a phone with a home indicator.
          style={{ paddingBottom: insets.bottom + 12 }}
        >
          <Reveal ms={ms} delay={ENTER.headline}>
            <Text
              variant="hero"
              tone="strong"
              accessibilityRole="header"
              className="px-4 text-center"
            >
              {m.mobile_auth_headline({}, { locale })}
            </Text>
          </Reveal>
          <MessageLine message={message} failed={state.status === "error"} onRetry={onRetry} />
          <Reveal ms={ms} delay={ENTER.buttons}>
            <Providers state={state} onProvider={onProvider} />
          </Reveal>
          <Reveal ms={ms} delay={ENTER.legal}>
            <LegalText />
          </Reveal>
        </View>
      </ScrollView>
      <Reveal
        ms={ms}
        delay={ENTER.language}
        style={{ position: "absolute", top: insets.top + 4, right: 20 }}
      >
        <LanguageButton onPress={onLanguage} />
      </Reveal>
    </View>
  );
}

/** Apple first (its ordering rule), also on Android: one account works on every platform. */
function Providers({
  state,
  onProvider,
}: {
  state: SignInState;
  onProvider(provider: AuthProvider): void;
}) {
  const locale = useLocale();
  const active = state.status === "provider_open" ? state.provider : null;
  // The session is ready but the next screen is not on yet: keep the progress view.
  const finishing = state.status === "finishing" || state.status === "signed_in";

  const button = (provider: AuthProvider) => {
    const sentence = CONTINUE[provider]({}, { locale });
    const main = provider === "apple";
    return (
      <Button
        size="xl"
        variant={main ? "primary" : "secondary"}
        className={main ? undefined : "flex-1"}
        label={main ? sentence : PROVIDER_LABEL[provider]}
        accessibilityLabel={sentence}
        loading={active === provider}
        disabled={active !== null && active !== provider}
        onPress={() => onProvider(provider)}
        leading={({ color, disabled }) => (
          <ProviderLogo provider={provider} color={color} monochrome={disabled} />
        )}
      />
    );
  };

  return (
    <View className="px-6">
      <View
        className={finishing ? "gap-2.5 opacity-0" : "gap-2.5"}
        accessibilityElementsHidden={finishing}
        importantForAccessibility={finishing ? "no-hide-descendants" : "auto"}
        pointerEvents={finishing ? "none" : "auto"}
      >
        {button("apple")}
        <View className="flex-row gap-2.5">
          {button("google")}
          {button("github")}
        </View>
      </View>
      {finishing && <Finishing />}
    </View>
  );
}

/** Covers the hidden buttons, so the layout keeps its height while enrollment runs. */
function Finishing() {
  const locale = useLocale();
  const spinner = useThemeColor("muted-foreground");
  const label = m.mobile_auth_signing_in({}, { locale });
  useAnnouncement(label);
  return (
    <View
      className="absolute inset-0 flex-row items-center justify-center gap-3"
      accessible
      accessibilityLiveRegion="polite"
      accessibilityLabel={label}
    >
      <ActivityIndicator color={spinner} />
      <Text variant="body" tone="muted">
        {label}
      </Text>
    </View>
  );
}

/** One short line between the headline and the buttons. Its space stays, so the art does not move. */
function MessageLine({
  message,
  failed,
  onRetry,
}: {
  message: SignInMessage | null;
  /** The sign-in failed. A message about a past sign-out is information. */
  failed: boolean;
  onRetry(): void;
}) {
  const locale = useLocale();
  useAnnouncement(message?.text);
  return (
    <View className="min-h-8.5 flex-row flex-wrap items-center justify-center gap-x-2 px-6 py-1">
      {message && (
        <Text
          variant="meta"
          tone={failed ? "destructive" : "secondary"}
          className="text-center"
          accessibilityRole="alert"
          accessibilityLiveRegion="polite"
        >
          {message.text}
        </Text>
      )}
      {message?.action === "retry" && (
        <MessageAction label={m.mobile_auth_try_again({}, { locale })} onPress={onRetry} />
      )}
      {message?.action === "support" && (
        <MessageAction
          label={m.mobile_auth_contact_support({}, { locale })}
          onPress={openSupport}
        />
      )}
    </View>
  );
}

function MessageAction({ label, onPress }: { label: string; onPress(): void }) {
  return (
    <Pressable
      accessibilityRole="button"
      accessibilityLabel={label}
      className="active:opacity-70"
      // The line is 22 pt high. The slop makes a touch target of 44 pt.
      hitSlop={11}
      onPress={onPress}
    >
      <Text variant="meta" weight="medium" className="underline">
        {label}
      </Text>
    </Pressable>
  );
}

const TERMS = "[terms]";
const PRIVACY = "[privacy]";

/** One sentence with two links. Each language sets the place of the links. */
function LegalText() {
  const locale = useLocale();
  const sentence = m.mobile_auth_legal({ terms: TERMS, privacy: PRIVACY }, { locale });
  return (
    <Text variant="badge" weight="normal" tone="muted" className="px-4 pt-5.5 text-center">
      {sentence.split(/(\[terms\]|\[privacy\])/).map(part => {
        if (part === TERMS) {
          const label = m.mobile_auth_terms({}, { locale });
          return <LegalLink key={part} label={label} url={LINKS.terms} />;
        }
        if (part === PRIVACY) {
          const label = m.mobile_auth_privacy({}, { locale });
          return <LegalLink key={part} label={label} url={LINKS.privacy} />;
        }
        return part;
      })}
    </Text>
  );
}

function LegalLink({ label, url }: { label: string; url: string }) {
  return (
    <Text
      variant="badge"
      weight="normal"
      tone="secondary"
      className="underline"
      accessibilityRole="link"
      onPress={() => openLink(url)}
    >
      {label}
    </Text>
  );
}
