import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/computers";
import { useCallback, useMemo, useState } from "react";

import { toast } from "@compozy/ui";

import { remoteRejectionMessage } from "@/lib/remote-error-copy";
import { useProfileReadScopeParams } from "@/systems/profiles";
import { useProviders } from "@/systems/providers";
import {
  createTerminal,
  holdPendingTerminalCommand,
  TerminalApiError,
} from "@/systems/terminal/parts";
import { itemBindingSearch, USER_SCOPE_SELECTOR } from "@/systems/workspace";

import { providerLoginCommand, toComputerProviderAuthView } from "../lib/provider-view";
import type { ComputerFixture, ComputerProviderAuthFixture } from "../mocks/remote-computers-types";

export interface RemoteTerminalWindowSpec {
  app: "terminal";
  instanceKey: string;
  route: {
    pathname: string;
    search: Record<string, string>;
  };
}

export interface UseComputerProvidersOptions {
  openTerminalWindow?: (spec: RemoteTerminalWindowSpec) => Promise<unknown> | void;
}

export interface ComputerProvidersController {
  providers: readonly ComputerProviderAuthFixture[];
  isLoading: boolean;
  error: Error | null;
  refetch: () => void;
  signingInProviderId: string | null;
  signInProvider: (provider: ComputerProviderAuthFixture, command?: string) => Promise<void>;
}

/**
 * Live provider sign-in readiness for a selected remote computer (`_uiux.md` U7,
 * `_user_stories.md` US-013) plus the `Sign in on <name>` remote terminal launcher.
 */
export function useComputerProviders(
  computer: ComputerFixture | null,
  options: UseComputerProvidersOptions = {}
): ComputerProvidersController {
  const locale = useLocale();

  const { openTerminalWindow } = options;
  const profileScope = useProfileReadScopeParams();
  const profile =
    "profile" in profileScope && profileScope.profile ? profileScope.profile : "default";
  const [signingInProviderId, setSigningInProviderId] = useState<string | null>(null);

  const canFetch = Boolean(computer && computer.status === "connected");
  const query = useProviders({
    computerId: computer?.id,
    enabled: canFetch,
  });

  const providers = useMemo<ComputerProviderAuthFixture[]>(() => {
    if (!query.data) return [];
    return query.data.providers.map(toComputerProviderAuthView);
  }, [query.data]);

  const signInProvider = useCallback(
    async (provider: ComputerProviderAuthFixture, explicitCommand?: string) => {
      if (!computer) return;
      const command = explicitCommand?.trim() || providerLoginCommand(provider);
      setSigningInProviderId(provider.id);
      try {
        const terminal = await createTerminal(
          USER_SCOPE_SELECTOR,
          { title: m.computers_name_sign_in({ name: provider.name }, { locale }) },
          { profile },
          null,
          undefined,
          computer.id
        );
        holdPendingTerminalCommand(computer.id, terminal.id, command);
        await openTerminalWindow?.({
          app: "terminal",
          instanceKey: terminal.id,
          route: {
            pathname: `/terminal/${encodeURIComponent(terminal.id)}`,
            search: {
              ...itemBindingSearch(USER_SCOPE_SELECTOR),
              computer: computer.id,
            },
          },
        });
      } catch (error) {
        const message =
          error instanceof TerminalApiError
            ? remoteRejectionMessage(error.code, error.message, error.details, locale)
            : error instanceof Error
              ? error.message
              : m.computers_couldnt_open_a_sign_in_terminal_on_name(
                  { name: computer.name },
                  { locale }
                );
        toast.error(message);
      } finally {
        setSigningInProviderId(null);
      }
    },
    [computer, openTerminalWindow, profile, locale]
  );

  return {
    providers,
    isLoading: canFetch && query.isLoading,
    error: canFetch ? query.error : null,
    refetch: () => {
      void query.refetch();
    },
    signingInProviderId,
    signInProvider,
  };
}
