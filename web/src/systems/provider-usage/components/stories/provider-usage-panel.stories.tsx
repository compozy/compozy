import * as m from "@compozy/i18n/messages/web_core";
import { useLocale } from "@compozy/i18n/react";
import type { Meta, StoryObj } from "@storybook/react-vite";
import { useRef, type ComponentProps } from "react";
import { expect, fn, userEvent, waitFor, within } from "storybook/test";

import { Popover, PopoverContent, PopoverTitle } from "@compozy/ui";

import { PanelSurface } from "@/storybook/story-layout";

import { ProviderUsageApiError } from "../../adapters/provider-usage-error";
import type { ProviderProxyConnection } from "../../hooks/use-provider-proxy";
import { buildProviderUsageViewModel } from "../../lib/view-model";
import {
  balanceTarget,
  claudeAliasTarget,
  claudeOkTarget,
  checkingUsageEnvelope,
  codexOkTarget,
  edgeCaseTarget,
  hiddenUsageEnvelope,
  mixedUsageEnvelope,
  offlineUsageEnvelope,
  pooledUsageEnvelope,
  statusTargets,
  usageEnvelope,
  usageTarget,
  usageWindow,
} from "../../mocks";
import type { ProviderUsageTarget } from "../../types";
import { ProviderUsagePanel } from "../provider-usage-panel";

const NOW = Date.now();

function UsageTitle() {
  return m.web_core_usage({}, { locale: useLocale() });
}
const STATUS = statusTargets(NOW);

type PanelArgs = ComponentProps<typeof ProviderUsagePanel>;

/** The provider proxy behind the pooled stories. */
function proxyConnection(
  overrides: Partial<ProviderProxyConnection> = {}
): ProviderProxyConnection {
  return {
    pageUrl: "http://127.0.0.1:8317/management.html",
    check: fn(),
    checking: false,
    reread: fn(),
    accountTest: null,
    ...overrides,
  };
}

const MIXED: Partial<PanelArgs> = {
  viewModel: buildProviderUsageViewModel(mixedUsageEnvelope(NOW)),
  connection: proxyConnection(),
};
const PROXY_OFFLINE: Partial<PanelArgs> = {
  viewModel: buildProviderUsageViewModel(offlineUsageEnvelope(NOW)),
  connection: proxyConnection(),
};
const NO_MANAGEMENT_KEY: Partial<PanelArgs> = {
  viewModel: buildProviderUsageViewModel(hiddenUsageEnvelope("no-key", NOW)),
  connection: proxyConnection(),
};

const row = (canvasElement: HTMLElement, provider: string) =>
  canvasElement.ownerDocument.querySelector<HTMLElement>(
    `[data-slot=provider-usage-row][data-provider="${provider}"] button`
  );

/** Rows start closed; detail stories open one the way a person would. */
function openRow(provider: string): NonNullable<Story["play"]> {
  return async ({ canvasElement }) => {
    await waitFor(() => expect(row(canvasElement, provider)).not.toBeNull());
    const trigger = row(canvasElement, provider);
    if (trigger) await userEvent.click(trigger);
  };
}

/** The button of a control in the panel, by its name. */
function press(name: string): NonNullable<Story["play"]> {
  return async ({ canvasElement }) => {
    const body = within(canvasElement.ownerDocument.body);
    await userEvent.click(await body.findByRole("button", { name }));
  };
}

function rowsOf(targets: ProviderUsageTarget[]) {
  return buildProviderUsageViewModel(usageEnvelope(targets, {}, NOW));
}

/**
 * The S2 content: the panel in an open popover, anchored to a bare point at
 * the top-right corner. The tray trigger and its footprint belong to the OS
 * menubar stories (`OsMenuBar` › Usage popover open).
 */
function PopoverStage(args: PanelArgs) {
  const anchor = useRef<HTMLSpanElement>(null);
  return (
    <div className="flex min-h-160 w-full items-start justify-end bg-rail p-2">
      <span ref={anchor} aria-hidden="true" className="size-8.5" />
      <Popover open>
        <PopoverContent
          anchor={anchor}
          align="end"
          className="max-h-[min(42rem,calc(100dvh-4rem))] w-110 max-w-[calc(100vw-1rem)] gap-0 overflow-hidden p-0"
        >
          <ProviderUsagePanel
            {...args}
            className="flex-1"
            title={<PopoverTitle>{args.title}</PopoverTitle>}
          />
        </PopoverContent>
      </Popover>
    </div>
  );
}

const meta: Meta<typeof ProviderUsagePanel> = {
  component: ProviderUsagePanel,
  title: "systems/provider-usage/components/ProviderUsagePanel",
  render: args => <PopoverStage {...args} />,
  args: {
    title: <UsageTitle />,
    viewModel: rowsOf([
      claudeOkTarget(NOW),
      claudeAliasTarget(NOW),
      codexOkTarget(NOW),
      balanceTarget(NOW),
      STATUS.unsupported,
      STATUS.disabled,
    ]),
    isMacHost: true,
    onRefresh: fn(),
    onAction: fn(),
    onOpenUsage: fn(),
    onOpenSettings: fn(),
    onOpenProxySettings: fn(),
    onAddManagementKey: fn(),
  },
  parameters: { layout: "fullscreen" },
};

export default meta;
type Story = StoryObj<typeof meta>;

/** Every sign-in under its provider: what is left, its reset, a second login and a balance. */
export const Default: Story = {};

/**
 * US-006.EC-1: first read in flight. The tabs and rows hold their place, so the popover is the
 * size it will be.
 */
export const Loading: Story = { args: { viewModel: null, loading: true } };

/** US-005.AC-1: explicit refresh in flight; rows keep their data and the foot counts what is left. */
export const Refreshing: Story = {
  args: {
    refreshing: true,
    viewModel: rowsOf([{ ...claudeOkTarget(NOW), refreshing: true }, codexOkTarget(NOW)]),
  },
};

/** US-006.AC-1: last-good numbers without color, the reason, and Refresh in the open row. */
export const StaleRow: Story = {
  args: { viewModel: rowsOf([claudeOkTarget(NOW), STATUS.stale]) },
};

/** US-007.AC-1, EC-1, EC-2: provider-specific sign-in reasons, no bar, no button. */
export const SignedOut: Story = {
  args: {
    viewModel: rowsOf([STATUS.claudeAuthScope, STATUS.codexAuthExpired, STATUS.signedOut]),
  },
};

/** US-008.AC-1: Claude needs Keychain consent — **Allow** on a macOS host. */
export const NeedsConsent: Story = {
  args: { viewModel: rowsOf([STATUS.needsConsent, codexOkTarget(NOW)]) },
};

/** US-008.EC-1: the macOS prompt was denied — **Try again**. */
export const KeychainDenied: Story = {
  args: { viewModel: rowsOf([STATUS.keychainDenied, codexOkTarget(NOW)]) },
};

/** US-008.AC-5: the loaded login expired — the row says how to reload it. */
export const KeychainTokenExpired: Story = {
  args: { viewModel: rowsOf([STATUS.keychainTokenExpired, codexOkTarget(NOW)]) },
};

/** US-008.EC-3: off macOS the Keychain path does not exist — no **Allow**. */
export const NeedsConsentOffMac: Story = {
  args: { isMacHost: false, viewModel: rowsOf([STATUS.needsConsent, codexOkTarget(NOW)]) },
};

/** US-008.EC-4: a remote client sees where the approval happens. */
export const RemoteConsent: Story = {
  args: { remoteClient: true, viewModel: rowsOf([STATUS.needsConsent, codexOkTarget(NOW)]) },
};

/** US-006.EC-3: another login replaced the old one — the row reloads with no old numbers. */
export const LoginReplacedReloading: Story = {
  args: { viewModel: rowsOf([claudeOkTarget(NOW), STATUS.refreshing]) },
};

/** US-005.EC-2: provider 429 with the time of its next reading. */
export const RateLimited: Story = {
  args: { viewModel: rowsOf([STATUS.rateLimited, codexOkTarget(NOW)]) },
};

/** US-007.AC-3/EC-3: a failed read with its cause and **Try again**. */
export const ErrorRow: Story = {
  args: { viewModel: rowsOf([claudeOkTarget(NOW), STATUS.error]) },
};

/** US-002.EC-2, US-007.AC-4/EC-4: unsupported and disabled providers, in the open last group. */
export const Unsupported: Story = {
  args: {
    viewModel: rowsOf([codexOkTarget(NOW), STATUS.unsupported, STATUS.noPlan, STATUS.disabled]),
  },
  tags: ["play-fn"],
  play: press("3 providers without usage data"),
};

/**
 * US-003.EC-1–EC-4 and US-004: unknown percent, no cap reported, two
 * currencies, reset text only, "Resetting…", a limit with nothing left.
 */
export const EdgeCasesExpanded: Story = {
  args: { viewModel: rowsOf([edgeCaseTarget(NOW)]) },
  tags: ["play-fn"],
  play: openRow("openrouter"),
};

/** US-003.AC-1–AC-4: Claude open — three bars, extra usage, account, plan, source, last reading. */
export const DetailExpanded: Story = {
  args: { viewModel: rowsOf([claudeOkTarget(NOW), codexOkTarget(NOW)]) },
  tags: ["play-fn"],
  play: openRow("claude"),
};

/** English numeric runs retain their reading order while the layout mirrors. */
export const DetailExpandedRtl: Story = {
  args: DetailExpanded.args,
  tags: ["play-fn"],
  render: args => (
    <div dir="rtl" className="mx-auto flex h-dvh w-full max-w-md flex-col bg-canvas">
      <ProviderUsagePanel {...args} className="flex-1" />
    </div>
  ),
  play: async context => {
    await openRow("claude")(context);
    const canvas = within(context.canvasElement);
    const trigger = canvas.getByRole("button", { name: /Claude, Max 20x/ });
    await expect(getComputedStyle(trigger).direction).toBe("rtl");
    for (const value of [canvas.getByText("12%"), ...canvas.getAllByText("39%")]) {
      await expect(getComputedStyle(value).direction).toBe("ltr");
    }
    await expect(canvas.getByText("$12.40 of $50.00")).toBeVisible();
  },
};

/** US-010: every limit of the week on one axis. Solid is in use, dashed is next, the line is now. */
export const ResetWindows: Story = {
  tags: ["play-fn"],
  play: press("Show reset windows"),
};

/** US-009: the search has no result; the count of a provider is not the count of the result. */
export const SearchWithoutResult: Story = {
  tags: ["play-fn"],
  play: async context => {
    await press("Search accounts")(context);
    const body = within(context.canvasElement.ownerDocument.body);
    await userEvent.type(await body.findByRole("textbox", { name: "Search accounts" }), "zzz");
    await expect(await body.findByText("No account matches “zzz”")).toBeVisible();
  },
};

/** An unavailable provider reports one reason and keeps its recovery action visible. */
export const ProviderUnavailable: Story = {
  args: {
    viewModel: rowsOf([
      usageTarget({
        provider_id: "agy",
        provider_name: "Antigravity",
        status: "error",
        error: {
          code: "provider_unavailable",
          action: "retry",
          message: "The provider is temporarily unavailable",
          retry_after: null,
        },
      }),
    ]),
  },
};

/** US-005.EC-3: daemon unreachable — cached rows without color under a notice, no action. */
export const DaemonUnavailable: Story = { args: { daemonUnavailable: true } };

/**
 * US-002.EC-1: ten or more providers scroll under the fixed head, tabs and control line, and the
 * tabs scroll in their own line.
 */
export const ManyTargets: Story = {
  args: {
    viewModel: rowsOf([
      ...Array.from({ length: 12 }, (_, index) =>
        usageTarget({
          provider_id: `provider-${index}`,
          provider_name: `Provider ${index + 1}`,
          measured_at: new Date(NOW - 60_000).toISOString(),
          windows: [
            usageWindow({
              id: "monthly",
              label: "Monthly",
              used_percent: (index * 9) % 105,
              resets_at: new Date(NOW + (index + 1) * 3_600_000).toISOString(),
            }),
          ],
        })
      ),
      STATUS.signedOut,
      STATUS.codexAuthExpired,
      STATUS.claudeAuthScope,
    ]),
  },
};

/** US-002.EC-4: the popover clamps to a viewport narrower than its width. */
export const NarrowViewport: Story = {
  globals: { viewport: { value: "mobile1" } },
};

/** The feature was turned off while the panel was open. */
export const TurnedOff: Story = {
  args: {
    viewModel: buildProviderUsageViewModel(usageEnvelope([], { enabled: false }, NOW)),
  },
};

/** The profile has no provider that Usage can list. */
export const NoProviders: Story = { args: { viewModel: rowsOf([]) } };

/** The first read failed: its cause, and one way to read again. */
export const LoadFailed: Story = {
  args: { viewModel: null, errorMessage: "The usage reader did not start", onRetry: fn() },
};

/** The Usage app: the sign-ins and their reset windows side by side when the window has the room. */
export const UsageAppWindow: Story = {
  render: args => (
    <PanelSurface className="flex h-dvh flex-col p-0">
      <ProviderUsagePanel {...args} className="mx-auto w-full max-w-352 flex-1" />
    </PanelSurface>
  ),
  args: {
    title: (
      <h1 className="text-item-title font-medium text-fg-strong">
        <UsageTitle />
      </h1>
    ),
    wide: true,
    onOpenUsage: undefined,
  },
};

/** The Usage app before its first read arrives: the same rows' shape in the window. */
export const UsageAppWindowLoading: Story = {
  render: UsageAppWindow.render,
  args: { ...UsageAppWindow.args, viewModel: null, loading: true },
};

/** Every provider uses the proxy: one row for each account, in each state an account can have. */
export const PooledAccounts: Story = {
  args: {
    viewModel: buildProviderUsageViewModel(pooledUsageEnvelope({}, NOW)),
    connection: proxyConnection(),
  },
};

/** Accounts of the proxy, then the sign-ins that do not use it, each marked as direct. */
export const MixedSignIns: Story = { args: MIXED };

/** An account of the proxy open: its limits, extra usage and last reading. */
export const PooledAccountOpen: Story = {
  args: MIXED,
  tags: ["play-fn"],
  play: openRow("claude"),
};

/** Opens the account of the proxy that waits for quota. */
const openWaitingAccount: NonNullable<Story["play"]> = async ({ canvasElement }) => {
  const trigger = await waitFor(() => {
    const button = canvasElement.ownerDocument.querySelector<HTMLElement>(
      '[data-row="acc_theo"] button'
    );
    if (!button) throw new Error("the waiting account is not on screen");
    return button;
  });
  await userEvent.click(trigger);
};

let accountTestRefused = false;

/** Not a `fn()`: Storybook restores each mock before a story, which drops a one-time answer. */
async function refuseFirstAccountTest() {
  if (accountTestRefused) return;
  accountTestRefused = true;
  throw new ProviderUsageApiError("Cannot recheck the provider proxy account.", 500);
}

/** **Test now** for an account that waits for quota: the first test fails, and the next one passes. */
export const AccountTest: Story = {
  args: {
    ...MIXED,
    connection: proxyConnection({
      accountTest: { run: refuseFirstAccountTest, unavailable: null },
    }),
  },
  beforeEach: () => {
    accountTestRefused = false;
  },
  tags: ["play-fn"],
  play: openWaitingAccount,
};

/** The server has no test function, so the row says why in place of **Test now**. */
export const AccountTestUnavailable: Story = {
  args: {
    ...MIXED,
    connection: proxyConnection({
      accountTest: { run: fn(async () => {}), unavailable: "verify_endpoint_unavailable" },
    }),
  },
  tags: ["play-fn"],
  play: openWaitingAccount,
};

/** The reset windows of every account and direct sign-in on one axis. */
export const PooledResetWindows: Story = {
  args: MIXED,
  tags: ["play-fn"],
  play: press("Show reset windows"),
};

/** The proxy does not answer: its last accounts without color, and **Check again**. */
export const ProxyOffline: Story = { args: PROXY_OFFLINE };

/** A check is in flight: the last numbers stay, and nothing says that the proxy is offline. */
export const ProxyChecking: Story = {
  args: {
    viewModel: buildProviderUsageViewModel(checkingUsageEnvelope(NOW)),
    connection: proxyConnection({ checking: true }),
  },
};

/** Sessions use the proxy and there is no management key; the direct sign-ins stay. */
export const AccountsNotVisible: Story = { args: NO_MANAGEMENT_KEY };

/** The proxy refused the management key: the reason from the daemon and the way to change it. */
export const ManagementKeyRefused: Story = {
  args: {
    viewModel: buildProviderUsageViewModel(hiddenUsageEnvelope("key-refused", NOW)),
    connection: proxyConnection(),
  },
};

/** The Usage app with accounts of the proxy beside direct sign-ins. */
export const UsageAppWindowMixed: Story = {
  render: UsageAppWindow.render,
  args: { ...UsageAppWindow.args, ...MIXED },
};

/** The Usage app while the proxy does not answer. */
export const UsageAppWindowProxyOffline: Story = {
  render: UsageAppWindow.render,
  args: { ...UsageAppWindow.args, ...PROXY_OFFLINE },
};

/** The Usage app without the management key: one column, because there is nothing to compare. */
export const UsageAppWindowAccountsNotVisible: Story = {
  render: UsageAppWindow.render,
  args: { ...UsageAppWindow.args, ...NO_MANAGEMENT_KEY },
};
