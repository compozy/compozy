import * as m from "@compozy/i18n/messages/mobile_account";
import { useLocale } from "@compozy/i18n/react";
import CreditCard from "lucide-react-native/icons/credit-card";
import LogOut from "lucide-react-native/icons/log-out";
import Monitor from "lucide-react-native/icons/monitor";
import TriangleAlert from "lucide-react-native/icons/triangle-alert";
import { useState, type ReactNode } from "react";
import { ScrollView, View } from "react-native";
import { KeyboardAvoidingView } from "react-native-keyboard-controller";
import { useSafeAreaInsets } from "react-native-safe-area-context";

import {
  Button,
  Icon,
  IconWell,
  Notice,
  Surface,
  Text,
  TextField,
  type IconComponent,
} from "@/components/ui";
import type { StoreSource } from "@/data/account";
import type { AuthProvider } from "@/data/types";
import { PROVIDER_LABEL } from "@/features/auth/sign-in-state";
import { ProviderLogo } from "@/features/auth/provider-logo";
import { STORE_NAME } from "@/features/billing/subscription-model";

import {
  problemText,
  REAUTH_CODE_LENGTH,
  type DeleteAccountProblem,
  type DeleteAccountState,
} from "./delete-account-state";

export interface DeleteAccountViewProps {
  state: DeleteAccountState;
  account: { email: string; provider: AuthProvider };
  /** The store that bills this account. It keeps billing after the deletion (US-006.AC-2). */
  storeSubscription: StoreSource | null;
  /** The account pays on compozy.com. The deletion cancels that subscription (US-006.AC-3). */
  cancelsSubscription?: boolean;
  onReauthenticate(): void;
  onSubmitCode(code: string): void;
  onResendCode(): void;
  onDelete(email: string): void;
  onManageSubscription(): void;
}

/** The deletion flow of US-006. Pure view: the flow store owns the order of the steps. */
export function DeleteAccountView(props: DeleteAccountViewProps) {
  const { state } = props;
  switch (state.step) {
    case "intro":
      return <IntroStep {...props} state={state} />;
    case "code":
      return <CodeStep {...props} state={state} />;
    case "email":
      return <EmailStep {...props} state={state} />;
  }
}

type StepState<Step extends DeleteAccountState["step"]> = Extract<
  DeleteAccountState,
  { step: Step }
>;

function IntroStep({
  state,
  account,
  storeSubscription,
  cancelsSubscription = false,
  onReauthenticate,
  onManageSubscription,
}: DeleteAccountViewProps & { state: StepState<"intro"> }) {
  const locale = useLocale();
  return (
    <StepLayout
      title={m.mobile_account_delete_title({}, { locale })}
      text={m.mobile_account_delete_text({}, { locale })}
      footer={
        <>
          <ProblemNotice problem={state.error} provider={account.provider} />
          <Button
            label={
              state.busy === "checking"
                ? m.mobile_account_delete_checking({}, { locale })
                : m.mobile_account_delete_sign_in(
                    { provider: PROVIDER_LABEL[account.provider] },
                    { locale }
                  )
            }
            size="lg"
            loading={state.busy !== null}
            onPress={onReauthenticate}
            leading={({ color, disabled }) => (
              <ProviderLogo provider={account.provider} color={color} monochrome={disabled} />
            )}
          />
          <Text variant="caption" tone="muted" className="text-center">
            {m.mobile_account_delete_sign_in_reason({}, { locale })}
          </Text>
        </>
      }
    >
      <Surface className="gap-4">
        <Consequence icon={LogOut} text={m.mobile_account_delete_signs_out({}, { locale })} />
        <Consequence icon={Monitor} text={m.mobile_account_delete_unlinks({}, { locale })} />
        {cancelsSubscription && (
          <Consequence
            icon={CreditCard}
            text={m.mobile_account_delete_cancels_web({}, { locale })}
          />
        )}
      </Surface>
      {storeSubscription && (
        <StoreWarning store={storeSubscription} onManage={onManageSubscription} />
      )}
    </StepLayout>
  );
}

function CodeStep({
  state,
  account,
  onSubmitCode,
  onResendCode,
}: DeleteAccountViewProps & { state: StepState<"code"> }) {
  const locale = useLocale();
  const [code, setCode] = useState("");
  const busy = state.busy !== null;
  const complete = code.length === REAUTH_CODE_LENGTH;
  return (
    <StepLayout
      title={m.mobile_account_code_title({}, { locale })}
      text={
        state.sentTo
          ? m.mobile_account_code_text(
              { count: REAUTH_CODE_LENGTH, email: state.sentTo },
              { locale }
            )
          : m.mobile_account_code_text_no_email({ count: REAUTH_CODE_LENGTH }, { locale })
      }
      footer={
        <>
          <ProblemNotice problem={state.notice} provider={account.provider} />
          <Button
            label={m.mobile_account_code_continue({}, { locale })}
            size="lg"
            loading={state.busy === "code"}
            disabled={!complete || state.busy === "resend"}
            onPress={() => onSubmitCode(code)}
          />
          <Button
            label={m.mobile_account_code_resend({}, { locale })}
            size="lg"
            variant="ghost"
            loading={state.busy === "resend"}
            disabled={state.busy === "code"}
            onPress={() => {
              setCode("");
              onResendCode();
            }}
          />
        </>
      }
    >
      <TextField
        label={m.mobile_account_code_label({}, { locale })}
        value={code}
        error={state.error && problemText(state.error, account.provider, locale)}
        disabled={busy}
        autoFocus
        keyboardType="number-pad"
        textContentType="oneTimeCode"
        autoComplete="one-time-code"
        maxLength={REAUTH_CODE_LENGTH}
        inputClassName="text-(length:--text-heading) tracking-widest"
        onChangeText={text => setCode(text.replace(/\D/g, ""))}
        onSubmitEditing={() => complete && onSubmitCode(code)}
      />
    </StepLayout>
  );
}

function EmailStep({
  state,
  account,
  storeSubscription,
  onDelete,
}: DeleteAccountViewProps & { state: StepState<"email"> }) {
  const locale = useLocale();
  const [email, setEmail] = useState("");
  const busy = state.busy !== null;
  return (
    <StepLayout
      title={m.mobile_account_email_title({}, { locale })}
      text={m.mobile_account_email_text({}, { locale })}
      footer={
        <>
          <ProblemNotice problem={state.notice} provider={account.provider} />
          <Button
            label={m.mobile_account_delete({}, { locale })}
            size="lg"
            variant="destructive"
            loading={busy}
            disabled={email.trim() === ""}
            onPress={() => onDelete(email)}
          />
        </>
      }
    >
      <TextField
        label={m.mobile_account_email_label({}, { locale })}
        value={email}
        hint={account.email}
        error={state.error && problemText(state.error, account.provider, locale)}
        disabled={busy}
        autoFocus
        autoCapitalize="none"
        autoCorrect={false}
        autoComplete="off"
        spellCheck={false}
        keyboardType="email-address"
        returnKeyType="done"
        onChangeText={setEmail}
      />
      {storeSubscription && (
        <Text variant="meta" tone="warning" className="px-1">
          {m.mobile_account_store_continues_until(
            { store: STORE_NAME[storeSubscription] },
            { locale }
          )}
        </Text>
      )}
    </StepLayout>
  );
}

function StepLayout({
  title,
  text,
  children,
  footer,
}: {
  title: string;
  text: string;
  children: ReactNode;
  footer: ReactNode;
}) {
  const insets = useSafeAreaInsets();
  return (
    <View className="flex-1 bg-background">
      <KeyboardAvoidingView
        behavior="padding"
        automaticOffset
        // The footer already keeps the space of the home indicator.
        keyboardVerticalOffset={-insets.bottom}
        style={{ flex: 1 }}
      >
        <ScrollView
          className="flex-1"
          alwaysBounceVertical={false}
          keyboardShouldPersistTaps="handled"
          contentContainerClassName="grow"
        >
          <View className="w-full max-w-lg gap-6 self-center px-6 pb-4 pt-6">
            <View className="gap-2">
              <Text variant="title" accessibilityRole="header">
                {title}
              </Text>
              <Text variant="body" tone="muted">
                {text}
              </Text>
            </View>
            {children}
          </View>
        </ScrollView>
        {/* Outside the scroll view, so the open keyboard never covers the action. */}
        <View
          className="w-full max-w-lg gap-3 self-center px-6 pt-3"
          style={{ paddingBottom: insets.bottom + 16 }}
        >
          {footer}
        </View>
      </KeyboardAvoidingView>
    </View>
  );
}

function Consequence({ icon, text }: { icon: IconComponent; text: string }) {
  return (
    <View className="flex-row items-center gap-3" accessible>
      <IconWell icon={icon} tone="neutral" size={34} />
      <Text variant="callout" className="flex-1">
        {text}
      </Text>
    </View>
  );
}

/** What stopped the step, above its button. */
function ProblemNotice({
  problem,
  provider,
}: {
  problem: DeleteAccountProblem | null;
  provider: AuthProvider;
}) {
  const locale = useLocale();
  return problem && <Notice tone="destructive" text={problemText(problem, provider, locale)} />;
}

function StoreWarning({ store, onManage }: { store: StoreSource; onManage(): void }) {
  const locale = useLocale();
  return (
    <Surface variant="sunken" className="gap-3.5">
      <View className="flex-row items-start gap-3">
        <Icon icon={TriangleAlert} size={20} color="warning" />
        <View className="flex-1 gap-1">
          <Text variant="callout" weight="semibold" tone="warning">
            {m.mobile_account_store_continues({ store: STORE_NAME[store] }, { locale })}
          </Text>
          <Text variant="meta">{m.mobile_account_store_continues_text({}, { locale })}</Text>
        </View>
      </View>
      <Button
        label={m.mobile_account_manage_subscription({}, { locale })}
        variant="secondary"
        onPress={onManage}
      />
    </Surface>
  );
}
