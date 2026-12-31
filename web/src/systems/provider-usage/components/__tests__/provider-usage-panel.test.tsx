// Suite: Provider usage components
// Invariant: The menu bar item, panel, rows, reset windows and row detail render only what the
// envelope backs — quota that is left with text values, no bar for unknown or unsupported data,
// money in native units, countdowns from absolute times on one shared ticker, actions the host can
// honor, preferences shared by every surface, and a CompozyOS-unavailable notice that withdraws the
// actions but keeps cached rows.
// Boundary IN: domain components fed view models built from `_dx.md` fixtures.
// Boundary OUT: request wiring (hooks suite), popover/overlay placement (os desktop-menubar).
import { LocaleProvider } from "@compozy/i18n/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { fireEvent, act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import type { ReactElement, ReactNode } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { createDeferred } from "@/test/event-recorder";

import { ProviderUsageApiError } from "../../adapters/provider-usage-error";
import type { ProviderProxyConnection } from "../../hooks/use-provider-proxy";
import { PROVIDER_USAGE_CLOCK_INTERVAL_MS } from "../../hooks/use-usage-clock";
import { withProxyCheck } from "../../lib/proxy-state";
import { buildProviderUsageViewModel } from "../../lib/view-model";
import {
  PROVIDER_USAGE_FIXTURE_NOW as NOW,
  balanceTarget,
  claudeAliasTarget,
  claudeOkTarget,
  codexOkTarget,
  defaultUsageEnvelope,
  edgeCaseTarget,
  statusTargets,
  usageEnvelope,
  usageTarget,
  usageTray,
  usageWindow,
} from "../../mocks/fixtures";
import {
  checkingUsageEnvelope,
  claudePoolTarget,
  hiddenUsageEnvelope,
  mixedUsageEnvelope,
  offlinePool,
  offlineUsageEnvelope,
  poolAccount,
  pooledTarget,
  pooledUsageEnvelope,
  unreadPool,
} from "../../mocks/proxy-fixtures";
import {
  DEFAULT_PROVIDER_USAGE_PREFERENCES,
  providerUsagePreferencesStore,
} from "../../stores/provider-usage-preferences-store";
import type { ProviderUsageTarget } from "../../types";
import { ProviderUsagePanel, type ProviderUsagePanelProps } from "../provider-usage-panel";
import { ProviderUsageTrayItem } from "../provider-usage-tray-item";

const MINUTE = 60_000;
const HOUR = 60 * MINUTE;
const iso = (offsetMs: number) => new Date(NOW + offsetMs).toISOString();

function viewModelOf(targets: ProviderUsageTarget[]) {
  return buildProviderUsageViewModel(usageEnvelope(targets, {}, NOW));
}

function trayViewModel(target: ProviderUsageTarget, used_percent: number) {
  const windows = target.windows.map(window =>
    window.id === "weekly" ? { ...window, used_percent } : window
  );
  return buildProviderUsageViewModel(
    usageEnvelope([{ ...target, windows }], { tray: usageTray({ used_percent }, NOW) }, NOW)
  );
}

/** Renders with a query client of its own, which each `rerender` keeps. */
function renderWithClient(ui: ReactElement) {
  const client = new QueryClient();
  return render(ui, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  });
}

function renderPanel(props: Partial<ProviderUsagePanelProps> = {}) {
  const onRefresh = vi.fn();
  const onAction = vi.fn();
  const panel = (next: Partial<ProviderUsagePanelProps> = {}) => (
    <ProviderUsagePanel
      title="Usage"
      viewModel={buildProviderUsageViewModel(defaultUsageEnvelope(NOW))}
      isMacHost
      onRefresh={onRefresh}
      onAction={onAction}
      {...props}
      {...next}
    />
  );
  const utils = renderWithClient(panel());
  return {
    ...utils,
    onAction,
    onRefresh,
    update: (next: Partial<ProviderUsagePanelProps>) => utils.rerender(panel(next)),
  };
}

function row(providerId: string): HTMLElement {
  const element = document.querySelector<HTMLElement>(
    `[data-slot=provider-usage-row][data-provider="${providerId}"]`
  );
  if (!element) throw new Error(`no row for ${providerId}`);
  return element;
}

/** The button that opens a row; a row without numbers has none. */
function trigger(providerId: string): HTMLElement {
  const [button] = within(row(providerId)).getAllByRole("button");
  if (!button) throw new Error(`${providerId} does not open`);
  return button;
}

function rowOrder(): Array<string | null> {
  return [...document.querySelectorAll("[data-slot=provider-usage-row]")].map(element =>
    element.getAttribute("data-provider")
  );
}

/** The row of one account of the proxy: its provider has more than one. */
function account(id: string): HTMLElement {
  const element = document.querySelector<HTMLElement>(`[data-row="${id}"]`);
  if (!element) throw new Error(`no row for ${id}`);
  return element;
}

function accountTrigger(id: string): HTMLElement {
  const [button] = within(account(id)).getAllByRole("button");
  if (!button) throw new Error(`${id} does not open`);
  return button;
}

/** The words of an element, without decoration such as the title inside the SVG of a logo. */
function shownText(element: HTMLElement): string {
  const copy = element.cloneNode(true) as HTMLElement;
  for (const decoration of copy.querySelectorAll('[aria-hidden="true"]')) decoration.remove();
  return copy.textContent ?? "";
}

function proxyConnection(
  overrides: Partial<ProviderProxyConnection> = {}
): ProviderProxyConnection {
  return {
    pageUrl: "http://127.0.0.1:8317/management.html",
    check: vi.fn(),
    checking: false,
    reread: vi.fn(),
    accountTest: null,
    ...overrides,
  };
}

const setup = () => userEvent.setup();

describe("Provider usage components", () => {
  beforeEach(() => {
    // Only the date: jsdom drives its animation frames with an interval, and menus and focus wait
    // for a frame.
    vi.useFakeTimers({ toFake: ["Date"] });
    vi.setSystemTime(NOW);
    providerUsagePreferencesStore.trigger.changed({
      profile: "default",
      patch: DEFAULT_PROVIDER_USAGE_PREFERENCES,
    });
  });
  afterEach(() => {
    vi.useRealTimers();
  });

  describe("ProviderUsageTrayItem", () => {
    it("Should name the sign-in, its limit, what is left and the reset (UT-050)", () => {
      render(
        <ProviderUsageTrayItem
          panelOpen={false}
          viewModel={trayViewModel(codexOkTarget(NOW), 72)}
        />
      );
      const button = screen.getByRole("button", {
        name: "Usage, Codex, Weekly 28% left, resets in 2d 4h",
      });
      expect(button).toHaveAttribute("aria-haspopup", "dialog");
      expect(button).toHaveTextContent("28%");
    });

    it("Should hold the item's shape, unmeasured, while the first read is pending", () => {
      render(<ProviderUsageTrayItem loading panelOpen={false} viewModel={null} />);
      const button = screen.getByRole("button", { name: "Usage, reading" });
      expect(button).toHaveAttribute("data-loading", "true");
      expect(button.querySelector("[data-slot=skeleton]")).not.toBeNull();
      expect(button).not.toHaveTextContent(/\d/);
    });

    it("Should warn when the limit is almost at its end and never go below zero", () => {
      const item = (used: number) => (
        <ProviderUsageTrayItem
          panelOpen={false}
          viewModel={trayViewModel(codexOkTarget(NOW), used)}
        />
      );
      const { rerender } = render(item(72));
      const warning = () => screen.getByRole("button").querySelector(".text-warning");
      expect(warning()).toBeNull();
      rerender(item(96));
      expect(
        screen.getByRole("button", { name: /Weekly 4% left, resets in 2d 4h$/ })
      ).toBeInTheDocument();
      expect(warning()).not.toBeNull();
      rerender(item(112));
      expect(
        screen.getByRole("button", { name: /Weekly 0% left, resets in 2d 4h$/ })
      ).toBeInTheDocument();
    });

    it("Should render the glyph without a number when no window is known (UT-051)", () => {
      render(
        <ProviderUsageTrayItem panelOpen={false} viewModel={viewModelOf([balanceTarget(NOW)])} />
      );
      expect(screen.getByRole("button", { name: "Usage, no numbers" })).not.toHaveTextContent(/\d/);
    });

    it("Should say in words that the numbers are old or CompozyOS does not answer", () => {
      const { stale } = statusTargets(NOW);
      const { rerender } = render(
        <ProviderUsageTrayItem panelOpen={false} viewModel={trayViewModel(stale, 72)} />
      );
      expect(
        screen.getByRole("button", {
          name: /^Usage, Codex, Weekly 28% left, resets in 2d 4h, Last reading failed, Read at \d\d:\d\d$/,
        })
      ).toHaveAttribute("data-stale", "true");
      rerender(
        <ProviderUsageTrayItem
          daemonUnavailable
          panelOpen={false}
          viewModel={trayViewModel(codexOkTarget(NOW), 72)}
        />
      );
      expect(
        screen.getByRole("button", {
          name: "Usage, CompozyOS unavailable, Codex, Weekly 28% left, resets in 2d 4h",
        })
      ).toHaveAttribute("data-stale", "true");
    });

    it("Should explain the lowest limit of each provider on focus, away from an open popover", async () => {
      const user = setup();
      const viewModel = viewModelOf([claudeOkTarget(NOW), balanceTarget(NOW)]);
      const { rerender } = render(
        <ProviderUsageTrayItem panelOpen={false} viewModel={viewModel} />
      );
      await user.tab();
      const title = await screen.findByText("Lowest limit of each provider");
      const lines = within(title.parentElement ?? document.body).getAllByRole("listitem");
      expect(lines).toHaveLength(2);
      expect(lines[0]).toHaveTextContent(/Claude.*Opus.*12%.*Resets in 3d 2h$/);
      expect(lines[1]).toHaveTextContent(/OpenRouter.*\$8\.10 left/);
      rerender(<ProviderUsageTrayItem panelOpen viewModel={viewModel} />);
      await waitFor(() => expect(screen.queryByText("Lowest limit of each provider")).toBeNull());
    });

    it.each([
      [
        "en",
        0,
        /^Usage, Codex, Weekly 28% left, resets in 2d 4h, Last reading failed, Read at \d\d:\d\d$/,
        /Resets in 2d 4hLast reading failed · Read at \d\d:\d\d$/,
      ],
      [
        "pt-BR",
        3 * 24 * HOUR,
        /^Uso, Codex, Semanal 28% restantes, redefine em 2\sd 4\sh, A última leitura falhou, Lido em .+ às \d\d:\d\d$/,
        /Redefine em 2\sd 4\shA última leitura falhou · Lido em .+ às \d\d:\d\d$/,
      ],
    ] as const)(
      "Should give the reset and the time of an old reading in the name and the card (%s)",
      async (locale, age, name, line) => {
        const user = setup();
        const target = { ...statusTargets(NOW).stale, measured_at: iso(-age) };
        render(
          <LocaleProvider locale={locale}>
            <ProviderUsageTrayItem panelOpen={false} viewModel={trayViewModel(target, 72)} />
          </LocaleProvider>
        );
        expect(screen.getByRole("button")).toHaveAccessibleName(name);
        await user.tab();
        expect(await screen.findByRole("listitem")).toHaveTextContent(line);
      }
    );

    it("Should count the accounts of the proxy, and name the provider behind the warning", () => {
      render(
        <ProviderUsageTrayItem
          panelOpen={false}
          viewModel={buildProviderUsageViewModel(pooledUsageEnvelope({}, NOW))}
        />
      );
      const button = screen.getByRole("button", {
        name: "Usage, 3 of 6 accounts available, Codex, None available · first returns in 1h 13m",
      });
      expect(button).toHaveTextContent("3/6");
      expect(button.querySelector("[data-slot=provider-usage-tray-warning]")).not.toBeNull();
    });

    it("Should say that the proxy is offline, or that its accounts are not visible", () => {
      const { rerender } = render(
        <ProviderUsageTrayItem
          panelOpen={false}
          viewModel={buildProviderUsageViewModel(offlineUsageEnvelope(NOW))}
        />
      );
      const offline = screen.getByRole("button", {
        name: "Usage, proxy offline, 3 of 6 accounts available",
      });
      expect(offline).toHaveAttribute("data-stale", "true");
      rerender(
        <ProviderUsageTrayItem
          panelOpen={false}
          viewModel={buildProviderUsageViewModel(hiddenUsageEnvelope("no-key", NOW))}
        />
      );
      expect(
        screen.getByRole("button", { name: "Usage, accounts are not visible" })
      ).not.toHaveTextContent(/\d/);
    });

    it("Should say that the proxy is checked, without the warning of an offline one", async () => {
      const user = setup();
      providerUsagePreferencesStore.trigger.changed({
        profile: "default",
        patch: { pinnedId: "acc_mira", namesHidden: true },
      });
      const viewModel = buildProviderUsageViewModel(checkingUsageEnvelope(NOW));
      const item = (locale: "en" | "pt-BR") => (
        <LocaleProvider locale={locale}>
          <ProviderUsageTrayItem panelOpen={false} viewModel={viewModel} />
        </LocaleProvider>
      );
      const { rerender } = render(item("en"));
      const button = screen.getByRole("button", {
        name: /^Usage, checking the proxy, Claude 1, Weekly 39% left, resets in 3d, Read at \d\d:\d\d$/,
      });
      expect(button.querySelector("[data-slot=provider-usage-tray-warning]")).toBeNull();
      await user.tab();
      expect(await screen.findByText("Checking the proxy")).toBeInTheDocument();
      expect(screen.queryByText("The proxy does not answer")).toBeNull();
      rerender(item("pt-BR"));
      expect(screen.getByRole("button")).toHaveAccessibleName(/^Uso, verificando o proxy, /);
    });

    it("Should explain the pinned account, then the accounts of each provider, on focus", async () => {
      const user = setup();
      providerUsagePreferencesStore.trigger.changed({
        profile: "default",
        patch: { pinnedId: "acc_mira", namesHidden: true },
      });
      render(
        <ProviderUsageTrayItem
          panelOpen={false}
          viewModel={buildProviderUsageViewModel(mixedUsageEnvelope(NOW))}
        />
      );
      // The item never shows a login that the operator hid.
      expect(screen.getByRole("button")).toHaveAccessibleName(/^Usage, Claude 1, Weekly 39% left/);
      await user.tab();
      const title = await screen.findByText("Accounts available");
      const card = title.closest<HTMLElement>("[data-slot=provider-usage-tray-card]");
      if (!card) throw new Error("no card");
      expect(card).toHaveTextContent(/Claude 1.*39%.*Weekly.*Resets in 3d/);
      expect(card).toHaveTextContent("Accounts available3 of 6");
      const lines = within(card).getAllByRole("listitem");
      expect(lines.map(shownText)).toEqual(["Claude3 of 4", "CodexBack in 1h 13m"]);
      expect(
        lines[0]?.querySelectorAll("[data-slot=provider-usage-account-mark].bg-success")
      ).toHaveLength(3);
    });
  });

  describe("ProviderUsagePanel with the provider proxy (UT-025)", () => {
    const mixed = buildProviderUsageViewModel(mixedUsageEnvelope(NOW));
    const offline = buildProviderUsageViewModel(offlineUsageEnvelope(NOW));

    it("Should list each account under its provider, with the direct sign-ins last", () => {
      renderPanel({ viewModel: mixed });
      expect(
        screen.getAllByRole("heading", { level: 3 }).map(heading => heading.textContent)
      ).toEqual([
        "Claude·3 of 4 available",
        "Codex·None available · first returns in 1h 13m",
        "Claude·Direct sign-in",
        "OpenRouter·Direct sign-in",
      ]);
      expect(screen.getByRole("tab", { name: /^Claude/ })).toHaveTextContent("7");
      expect(accountTrigger("acc_mira")).toHaveAccessibleName(
        "mira@studio.example, Claude, Max 20x, Weekly 39% left, resets in 3d"
      );
      expect(within(account("acc_noor")).getByText("<1%")).toBeInTheDocument();
      expect(within(account("acc_theo")).getByText("Back in 41m")).toBeInTheDocument();
      expect(within(account("acc_june")).getByText("No weekly window")).toBeInTheDocument();
      // The state of an account without numbers is the only thing its row says.
      expect(accountTrigger("acc_omar")).toHaveAccessibleName(
        "omar@studio.example, Claude, Sign in again in the proxy"
      );
      expect(within(account("acc_omar")).queryByText("No reading")).toBeNull();
      expect(screen.getByRole("status")).toHaveTextContent("2 need attention");
    });

    it("Should open an account with its limits, money and last reading", async () => {
      const user = setup();
      const { onAction } = renderPanel({ viewModel: mixed });
      await user.click(accountTrigger("acc_mira"));
      const detail = within(account("acc_mira"));
      expect(within(detail.getByRole("list")).getAllByRole("listitem")).toHaveLength(3);
      const facts = detail
        .getAllByRole("term")
        .map(term => `${term.textContent}: ${term.nextElementSibling?.textContent}`);
      expect(facts).toEqual([
        "Extra usage: $12.40 of $50.00",
        expect.stringMatching(/^Last reading: \d{2}:\d{2}$/),
      ]);
      await user.click(detail.getByRole("button", { name: "Refresh, mira@studio.example" }));
      expect(onAction).toHaveBeenCalledWith("claude", "refresh");

      await user.click(accountTrigger("acc_omar"));
      expect(
        within(account("acc_omar")).getByText(
          "The proxy lost the sign-in of this account. Sign in again there to use it."
        )
      ).toBeInTheDocument();
      expect(within(account("acc_omar")).getByText("Never")).toBeInTheDocument();
    });

    it("Should keep the last numbers of an offline proxy, and the direct actions", async () => {
      const user = setup();
      const connection = proxyConnection();
      const { onAction, update } = renderPanel({ connection, viewModel: offline });
      expect(screen.getByRole("alert")).toHaveTextContent(
        /^The proxy does not answerNew sessions cannot start with its providers\. These numbers are from \d{2}:\d{2}\.Check again$/
      );
      expect(screen.getByRole("status")).toHaveTextContent("Offline · last known data");
      expect(screen.queryByRole("button", { name: "Refresh" })).toBeNull();
      expect(account("acc_mira")).toHaveAttribute("data-stale", "true");
      expect(account("claude-work")).not.toHaveAttribute("data-stale");

      await user.click(accountTrigger("acc_mira"));
      expect(within(account("acc_mira")).queryByRole("button", { name: /^Refresh/ })).toBeNull();
      await user.click(accountTrigger("claude-work"));
      await user.click(
        within(account("claude-work")).getByRole("button", { name: /^Refresh, team@/ })
      );
      expect(onAction).toHaveBeenCalledWith("claude-work", "refresh");

      await user.click(screen.getByRole("button", { name: "Check again" }));
      expect(connection.check).toHaveBeenCalledTimes(1);
      // Without the daemon there is no news of the proxy.
      update({ daemonUnavailable: true });
      expect(screen.getByRole("alert")).toHaveTextContent("CompozyOS unavailable");
    });

    it("Should show a check apart from an offline proxy, and keep the numbers", async () => {
      const user = setup();
      const connection = proxyConnection();
      const checking = buildProviderUsageViewModel(checkingUsageEnvelope(NOW));
      const { update } = renderPanel({ connection, viewModel: checking });
      const notice = () => screen.getByText("Checking the proxy").closest("[role=status]");
      expect(notice()).toHaveTextContent(
        /^Checking the proxyThese numbers are from \d{2}:\d{2}\.Check again$/
      );
      expect(screen.queryByRole("alert")).toBeNull();
      expect(screen.queryByText("Offline · last known data")).toBeNull();
      expect(screen.queryByRole("button", { name: "Refresh" })).toBeNull();
      expect(account("acc_mira")).toHaveTextContent("39%");
      await user.click(screen.getByRole("button", { name: "Check again" }));
      expect(connection.check).toHaveBeenCalledTimes(1);

      // The check that the operator started keeps the button in its place, and it cannot run twice.
      update({
        connection: { ...connection, checking: true },
        viewModel: withProxyCheck(offline, true),
      });
      expect(notice()).not.toBeNull();
      expect(screen.getByRole("button", { name: "Check again" })).toBeDisabled();

      update({
        connection,
        viewModel: offline,
      });
      expect(screen.getByRole("alert")).toHaveTextContent(/^The proxy does not answer/);
    });

    it("Should claim no time for an offline proxy that was never read", () => {
      renderPanel({ viewModel: viewModelOf([unreadPool(claudePoolTarget(NOW), "offline")]) });
      expect(screen.getByRole("alert")).toHaveTextContent(
        /New sessions cannot start with its providers\.$/
      );
      expect(screen.queryByRole("tablist")).toBeNull();
      expect(screen.queryByText("Offline · last known data")).toBeNull();
    });

    it("Should ask for the management key and keep the direct sign-ins", async () => {
      const user = setup();
      const onOpenProxySettings = vi.fn();
      const onAddManagementKey = vi.fn();
      renderPanel({
        connection: proxyConnection(),
        onAddManagementKey,
        onOpenProxySettings,
        viewModel: buildProviderUsageViewModel(hiddenUsageEnvelope("no-key", NOW)),
      });
      expect(screen.getByText("Accounts are not visible")).toBeInTheDocument();
      expect(
        screen.getByText(
          "Sessions already use the proxy. CompozyOS needs its management key to show accounts and limits."
        )
      ).toBeInTheDocument();
      expect(rowOrder()).toEqual(["claude-work", "openrouter"]);
      expect(screen.queryByRole("tablist")).toBeNull();
      expect(screen.queryByRole("button", { name: "Search accounts" })).toBeNull();
      expect(screen.getByRole("status")).toHaveTextContent("Proxy connected");
      await user.click(screen.getByRole("button", { name: "Add management key" }));
      expect(onAddManagementKey).toHaveBeenCalledTimes(1);
      expect(onOpenProxySettings).not.toHaveBeenCalled();
      await user.click(screen.getByRole("button", { name: "Usage options" }));
      expect(
        await screen.findByRole("menuitemcheckbox", { name: "Hide account names" })
      ).toHaveAttribute("aria-disabled", "true");
      await user.click(screen.getByRole("menuitem", { name: "Provider proxy settings" }));
      expect(onOpenProxySettings).toHaveBeenCalledTimes(1);
    });

    it("Should give a remote client the reasons without the steps of the local operator", () => {
      const remote = {
        connection: proxyConnection({ check: null, pageUrl: null }),
        onOpenProxySettings: vi.fn(),
        onAddManagementKey: vi.fn(),
        remoteClient: true,
      };
      const { update } = renderPanel({ ...remote, viewModel: offline });
      expect(screen.getByRole("alert")).toHaveTextContent("The proxy does not answer");
      expect(screen.queryByRole("button", { name: "Check again" })).toBeNull();
      expect(screen.queryByRole("link", { name: "Open proxy" })).toBeNull();
      update({ viewModel: buildProviderUsageViewModel(hiddenUsageEnvelope("no-key", NOW)) });
      expect(screen.getByText("Accounts are not visible")).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: "Add management key" })).toBeNull();
    });

    it("Should give the daemon's reason when the key is there but the accounts are not", () => {
      renderPanel({
        connection: proxyConnection(),
        onOpenProxySettings: vi.fn(),
        viewModel: buildProviderUsageViewModel(hiddenUsageEnvelope("key-refused", NOW)),
      });
      expect(screen.getByText(/^The provider proxy refused the management key\./)).toBeVisible();
      expect(screen.getByRole("button", { name: "Provider proxy settings" })).toBeInTheDocument();
      expect(screen.queryByText("Proxy connected")).toBeNull();
    });

    it.each([
      [
        "no-key",
        "Sessions already use the proxy. CompozyOS needs its management key to show accounts and limits.",
        "As sessões já usam o proxy. O CompozyOS precisa da chave de gerenciamento dele para mostrar contas e limites.",
      ],
      [
        "key-refused",
        "The provider proxy refused the management key. CompozyOS will not try again until you change it.",
        "O proxy dos provedores recusou a chave de gerenciamento. O CompozyOS só tentará novamente quando você mudar a chave.",
      ],
      [
        "client-key-refused",
        "The provider proxy refused the client key.",
        "O proxy dos provedores recusou a chave do cliente.",
      ],
      [
        "update-required",
        "This CLIProxyAPI version has no v8 management API.",
        "Esta versão do CLIProxyAPI não tem a API de gerenciamento v8.",
      ],
    ] as const)(
      "Should say why the accounts are hidden without the settings of the proxy (%s)",
      (kind, english, portuguese) => {
        const panel = (locale: "en" | "pt-BR") => (
          <LocaleProvider locale={locale}>
            <ProviderUsagePanel
              isMacHost
              remoteClient
              title="Usage"
              viewModel={buildProviderUsageViewModel(hiddenUsageEnvelope(kind, NOW))}
            />
          </LocaleProvider>
        );
        const { rerender } = render(panel("en"));
        expect(screen.getByText(english)).toBeInTheDocument();
        rerender(panel("pt-BR"));
        expect(screen.getByText(portuguese)).toBeInTheDocument();
      }
    );

    it("Should link to the page of the proxy only when this client can open it", () => {
      const { update } = renderPanel({ connection: proxyConnection(), viewModel: mixed });
      const link = screen.getByRole("link", { name: "Open proxy" });
      expect(link).toHaveAttribute("href", "http://127.0.0.1:8317/management.html");
      expect(link).toHaveAttribute("target", "_blank");
      update({ connection: proxyConnection({ pageUrl: null }) });
      expect(screen.queryByRole("link", { name: "Open proxy" })).toBeNull();
      update({ viewModel: viewModelOf([codexOkTarget(NOW)]) });
      expect(screen.queryByRole("link", { name: "Open proxy" })).toBeNull();
    });

    it("Should keep 50 accounts in one list that a search can narrow", async () => {
      const user = setup();
      renderPanel({
        viewModel: viewModelOf([
          offlinePool(
            pooledTarget({
              provider_id: "claude",
              provider_name: "Claude",
              pool: {
                state: "open",
                accounts_total: 50,
                accounts_available: 50,
                reopens_at: null,
              },
              accounts: Array.from({ length: 50 }, (_, index) =>
                poolAccount({ id: `acc_${index}`, label: `person-${index}@studio.example` })
              ),
            })
          ),
        ]),
      });
      expect(rowOrder()).toHaveLength(50);
      await user.click(screen.getByRole("button", { name: "Search accounts" }));
      await user.type(screen.getByRole("textbox", { name: "Search accounts" }), "person-37");
      expect(rowOrder()).toHaveLength(1);
      expect(screen.getByRole("heading", { level: 3 })).toHaveTextContent("50 of 50 available");
    });

    describe("Test now", () => {
      const TEST_THEO = "Test now, theo@studio.example";
      const testable = (run = vi.fn(async (_accountId: string) => {})) => ({
        run,
        connection: proxyConnection({ accountTest: { run, unavailable: null } }),
      });
      const testButtons = () => screen.queryAllByRole("button", { name: /^Test now/ });

      it("Should test an account that waits for quota, and say while it runs and when it passed", async () => {
        const user = setup();
        const answer = createDeferred<void>();
        const { run, connection } = testable(vi.fn(() => answer.promise));
        const { update } = renderPanel({ connection, viewModel: mixed });
        await user.click(accountTrigger("acc_theo"));
        const theo = within(account("acc_theo"));
        await user.click(theo.getByRole("button", { name: TEST_THEO }));
        await waitFor(() =>
          expect(theo.getByRole("status")).toHaveTextContent("Testing the account")
        );
        expect(run).toHaveBeenCalledWith("acc_theo");
        expect(theo.getByRole("button", { name: TEST_THEO })).toBeDisabled();

        await act(async () => answer.resolve());
        expect(await theo.findByText(/^The test passed\./)).toBeInTheDocument();
        expect(testButtons()).toEqual([]);
        // The first reading after the test can still say that the account waits.
        update({ viewModel: viewModelOf([claudePoolTarget(NOW)]) });
        expect(theo.getByRole("status")).toHaveTextContent(/^The test passed\./);
        expect(testButtons()).toEqual([]);
        // The result stays when the account can work again.
        const pool = claudePoolTarget(NOW);
        const returned = pool.accounts?.map(entry =>
          entry.id === "acc_theo"
            ? { ...entry, state: "available" as const, available_at: null }
            : entry
        );
        update({ viewModel: viewModelOf([{ ...pool, accounts: returned }]) });
        expect(within(account("acc_theo")).getByRole("status")).toHaveTextContent(
          "The test passed. Sessions can use this account again."
        );
        // At its limit again, the account has no result and can be tested again.
        update({ viewModel: viewModelOf([claudePoolTarget(NOW)]) });
        expect(within(account("acc_theo")).getByRole("status")).toBeEmptyDOMElement();
        expect(testButtons()).toHaveLength(1);
      });

      it("Should give the reason of a refused test in the operator's language, and test again", async () => {
        const user = setup();
        const run = vi
          .fn<(accountId: string) => Promise<void>>()
          .mockRejectedValueOnce(
            new ProviderUsageApiError("Cannot recheck the provider proxy account.", 500)
          )
          .mockRejectedValueOnce(
            new ProviderUsageApiError(
              "The provider proxy at http://127.0.0.1:8317 does not answer.",
              400,
              "provider_proxy_unreachable"
            )
          );
        const { connection } = testable(run);
        const panel = (locale: "en" | "pt-BR") => (
          <LocaleProvider locale={locale}>
            <ProviderUsagePanel connection={connection} isMacHost title="Usage" viewModel={mixed} />
          </LocaleProvider>
        );
        const { rerender } = renderWithClient(panel("en"));
        await user.click(accountTrigger("acc_theo"));
        const theo = within(account("acc_theo"));
        await user.click(theo.getByRole("button", { name: TEST_THEO }));
        await waitFor(() =>
          expect(theo.getByRole("status")).toHaveTextContent(
            "The test failed. The account stays at its limit."
          )
        );
        await user.click(theo.getByRole("button", { name: TEST_THEO }));
        await waitFor(() => expect(theo.getByRole("status")).toHaveTextContent(/does not answer/));
        rerender(panel("pt-BR"));
        expect(theo.getByRole("status")).toHaveTextContent("O proxy dos provedores não responde.");
        expect(
          theo.getByRole("button", { name: "Testar agora, theo@studio.example" })
        ).toBeEnabled();
      });

      it("Should not offer a test for an account that works, is off or needs sign-in", async () => {
        const user = setup();
        renderPanel({ connection: testable().connection, viewModel: mixed });
        for (const id of ["acc_mira", "acc_omar", "acc_lena"]) {
          await user.click(accountTrigger(id));
          expect(accountTrigger(id)).toHaveAttribute("aria-expanded", "true");
          expect(testButtons()).toEqual([]);
        }
      });

      it.each([
        ["verify_endpoint_unavailable", "This CLIProxyAPI version cannot test accounts."],
        ["management_key_missing", "Add the management key to test this account."],
        ["management_key_refused", /^The provider proxy refused the management key/],
      ] as const)("Should say why the server cannot test: %s", async (unavailable, words) => {
        const user = setup();
        const connection = proxyConnection({ accountTest: { run: vi.fn(), unavailable } });
        renderPanel({ connection, viewModel: mixed });
        await user.click(accountTrigger("acc_theo"));
        expect(within(account("acc_theo")).getByText(words)).toBeInTheDocument();
        expect(testButtons()).toEqual([]);
      });

      it("Should not offer a test to a remote client or while the proxy or CompozyOS is silent", async () => {
        const user = setup();
        const { connection } = testable();
        const { update } = renderPanel({ connection: proxyConnection(), viewModel: mixed });
        await user.click(accountTrigger("acc_theo"));
        expect(testButtons()).toEqual([]);
        update({ connection });
        expect(testButtons()).toHaveLength(1);
        update({ connection, viewModel: offline });
        expect(testButtons()).toEqual([]);
        update({ connection, daemonUnavailable: true });
        expect(testButtons()).toEqual([]);
      });
    });

    it("Should speak the operator's language about the proxy", () => {
      render(
        <LocaleProvider locale="pt-BR">
          <ProviderUsagePanel
            connection={proxyConnection()}
            isMacHost
            title="Uso"
            viewModel={offline}
          />
        </LocaleProvider>
      );
      expect(screen.getByRole("alert")).toHaveTextContent(/^O proxy não responde/);
      expect(screen.getByRole("button", { name: "Verificar de novo" })).toBeInTheDocument();
      expect(screen.getByRole("status")).toHaveTextContent("Offline · últimos dados conhecidos");
      expect(screen.getAllByText("Login direto")).toHaveLength(2);
    });
  });

  describe("ProviderUsagePanel", () => {
    it("Should group sign-ins in daemon order with what is left, its reset and the read time", () => {
      renderPanel();
      expect(rowOrder()).toEqual(["claude", "codex"]);
      // The caption names the limit that is worse than the one of the period.
      expect(trigger("claude")).toHaveAccessibleName(
        "alex@studio.example, Claude, Max 20x, Weekly 39% left, resets in 3d 2h, Opus at 12%"
      );
      expect(trigger("codex")).toHaveAccessibleName(
        "alex@studio.example, Codex, Pro, Weekly 28% left, resets in 2d 4h"
      );
      expect(screen.getByRole("heading", { name: /^Claude/ })).toHaveTextContent(
        "Claude·1 of 1 available"
      );
      expect(within(row("codex")).getByRole("progressbar", { name: "Weekly" })).toHaveAttribute(
        "aria-valuetext",
        "28% left"
      );
      expect(screen.getByRole("status")).toHaveTextContent(/^Updated \d{2}:\d{2}$/);
    });

    it("Should give the reason of a sign-in without numbers in the row, which does not open (UT-037)", () => {
      const status = statusTargets(NOW);
      renderPanel({
        viewModel: viewModelOf([codexOkTarget(NOW), status.signedOut, status.rateLimited]),
      });
      expect(trigger("codex")).toHaveAttribute("aria-expanded", "false");
      expect(
        within(row("cursor")).getByText("Signed out. Sign in with cursor-agent to read usage")
      ).toBeInTheDocument();
      expect(
        within(row("claude")).getByText("The provider limits these readings. Next one in 4m")
      ).toBeInTheDocument();
      for (const provider of ["cursor", "claude"]) {
        expect(within(row(provider)).queryByRole("button")).toBeNull();
        expect(within(row(provider)).queryByRole("progressbar")).toBeNull();
      }
      // A provider that cannot be read claims no count.
      expect(screen.getByRole("heading", { name: "Cursor" })).toBeInTheDocument();
    });

    it("Should fold unsupported rows into one closed trailing group, text only (UT-056)", async () => {
      const user = setup();
      const status = statusTargets(NOW);
      const { onAction } = renderPanel({
        viewModel: viewModelOf([status.unsupported, codexOkTarget(NOW), status.noPlan]),
      });

      expect(rowOrder()).toEqual(["codex"]);
      const toggle = screen.getByRole("button", { name: "2 providers without usage data" });
      expect(toggle).toHaveAttribute("aria-expanded", "false");
      expect(screen.queryByText("Usage not available for this provider")).toBeNull();

      await user.click(toggle);
      const quiet = screen.getByRole("list", { name: "2 providers without usage data" });
      const names = within(quiet)
        .getAllByRole("listitem")
        .map(item => item.getAttribute("data-provider"));
      expect(names).toEqual(["pi", "zai"]);
      expect(within(quiet).getByText("Usage not available for this provider")).toBeInTheDocument();
      expect(within(quiet).queryByRole("progressbar")).toBeNull();
      await user.click(within(quiet).getByRole("button", { name: "Open settings, Z.ai" }));
      expect(onAction).toHaveBeenCalledWith("zai", "configure");

      // The group belongs to the whole list, not to one provider.
      await user.click(screen.getByRole("tab", { name: /Codex/ }));
      expect(screen.queryByRole("button", { name: /without usage data/ })).toBeNull();
    });

    it("Should list a profile without any reading as the quiet group alone", () => {
      renderPanel({ viewModel: viewModelOf([statusTargets(NOW).unsupported]) });
      expect(screen.getByRole("button", { name: "1 provider without usage data" })).toBeVisible();
      expect(screen.queryByRole("tablist")).toBeNull();
      expect(screen.queryByRole("button", { name: "Search accounts" })).toBeNull();
    });

    it("Should draw a second login with its family logo but keep its own ID (UT-013)", () => {
      renderPanel({ viewModel: viewModelOf([claudeOkTarget(NOW), claudeAliasTarget(NOW)]) });
      const alias = row("claude-work");
      expect(alias.querySelector("[data-slot=kind-icon]")).toHaveAttribute("data-kind", "claude");
      expect(within(alias).getByText("Claude Work · Pro")).toBeInTheDocument();
      expect(screen.getByRole("heading", { name: /^Claude/ })).toHaveTextContent(
        "2 of 2 available"
      );
    });

    // Disabled rows never reach the panel; an alias lands in the quiet group when its family cannot
    // collect for it, such as a Codex alias whose login lives in the system keyring.
    it("Should draw the family logo for an unsupported alias in the quiet group (UT-014)", async () => {
      const user = setup();
      const { disabled } = statusTargets(NOW);
      const alias = {
        ...disabled,
        status: "unsupported" as const,
        error: {
          code: "auth_store_unsupported",
          message:
            'Codex keeps its login in the system keyring; usage needs cli_auth_credentials_store = "file"',
          action: "configure" as const,
          retry_after: null,
        },
        provider_id: "codex-work",
        provider_name: "Codex (work)",
        collector_id: "codex",
      };
      const { onAction } = renderPanel({ viewModel: viewModelOf([codexOkTarget(NOW), alias]) });

      await user.click(screen.getByRole("button", { name: /without usage data/ }));
      const item = screen
        .getByRole("list", { name: /without usage data/ })
        .querySelector<HTMLElement>("[data-provider=codex-work]");
      if (!item) throw new Error("no quiet row for codex-work");
      expect(item.querySelector("[data-slot=kind-icon]")).toHaveAttribute("data-kind", "codex");
      await user.click(within(item).getByRole("button"));
      expect(onAction).toHaveBeenCalledWith("codex-work", "configure");
    });

    it("Should keep a row open while new revisions arrive, and only one row (UT-055)", async () => {
      const user = setup();
      const { update } = renderPanel();
      await user.click(trigger("codex"));
      const limits = () => within(row("codex")).getByRole("list");
      expect(within(limits()).getByText("28%")).toBeInTheDocument();

      const next = codexOkTarget(NOW);
      next.windows = next.windows.map(window =>
        window.id === "weekly" ? { ...window, used_percent: 75 } : window
      );
      update({
        viewModel: buildProviderUsageViewModel(
          usageEnvelope([claudeOkTarget(NOW), next], { revision: 15 }, NOW)
        ),
      });
      expect(within(limits()).getByText("25%")).toBeInTheDocument();

      await user.click(trigger("claude"));
      expect(trigger("claude")).toHaveAttribute("aria-expanded", "true");
      expect(trigger("codex")).toHaveAttribute("aria-expanded", "false");
    });

    it("Should label every limit and fact, and keep money in its units (UT-057)", async () => {
      const user = setup();
      renderPanel();
      await user.click(trigger("claude"));
      const detail = within(row("claude"));
      const limits = within(detail.getByRole("list"));
      expect(limits.getAllByRole("progressbar")).toHaveLength(3);
      expect(limits.getByRole("progressbar", { name: "Opus" })).toHaveAttribute(
        "aria-valuetext",
        "12% left"
      );
      expect(limits.getByText("5 hours")).toBeInTheDocument();
      expect(detail.getByText("$12.40 of $50.00")).toBeInTheDocument();
      expect(detail.getByText("Claude Code OAuth")).toBeInTheDocument();
      expect(detail.getByText("Max 20x", { selector: "dd *" })).toBeInTheDocument();
      expect(detail.getByText("alex@studio.example", { selector: "dd *" })).toBeInTheDocument();

      await user.click(trigger("codex"));
      expect(within(row("codex")).getByText("120 credits left")).toBeInTheDocument();
    });

    it.each([
      ["en", /· off$/],
      ["pt-BR", /· desativado$/],
    ] as const)("Should say in %s that a spend cap is off", async (locale, state) => {
      const user = setup();
      const target = claudeOkTarget(NOW);
      const spend_caps = target.spend_caps.map(cap => ({ ...cap, enabled: false }));
      render(
        <LocaleProvider locale={locale}>
          <ProviderUsagePanel
            title="Usage"
            viewModel={viewModelOf([{ ...target, spend_caps }])}
            isMacHost
          />
        </LocaleProvider>
      );
      await user.click(trigger("claude"));
      expect(screen.getByText(state)).toBeInTheDocument();
    });

    it("Should read the panel in the operator's language", () => {
      render(
        <LocaleProvider locale="pt-BR">
          <ProviderUsagePanel
            title="Uso"
            viewModel={buildProviderUsageViewModel(defaultUsageEnvelope(NOW))}
            isMacHost
          />
        </LocaleProvider>
      );
      expect(trigger("claude")).toHaveAccessibleName(
        "alex@studio.example, Claude, Max 20x, Semanal 39% restantes, redefine em 3 d 2 h, Opus em 12%"
      );
      expect(screen.getByRole("group", { name: "Período do limite" })).toHaveTextContent(
        "Semanal5 horas"
      );
      expect(screen.getByRole("status")).toHaveTextContent(/^Atualizado às \d{2}:\d{2}$/);
    });

    it("Should read the provider error once and keep its action reachable by keyboard", async () => {
      const user = setup();
      const message = "The provider is temporarily unavailable";
      const target = usageTarget({
        provider_id: "agy",
        provider_name: "Antigravity",
        status: "error",
        error: { code: "provider_unavailable", message, action: "retry", retry_after: null },
      });
      const { onAction } = renderPanel({ viewModel: viewModelOf([target]) });
      expect(screen.getAllByText(message)).toHaveLength(1);
      screen.getByRole("button", { name: "Show reset windows" }).focus();
      await user.tab();
      expect(screen.getByRole("button", { name: "Try again, Antigravity" })).toHaveFocus();
      await user.keyboard("{Enter}");
      expect(onAction).toHaveBeenCalledWith("agy", "retry");
    });

    it("Should draw no bar for unknown percent and never call a missing cap unlimited (UT-058, UT-059)", async () => {
      const user = setup();
      renderPanel({ viewModel: viewModelOf([edgeCaseTarget(NOW)]) });
      await user.click(trigger("openrouter"));
      const detail = within(row("openrouter"));
      const limits = within(detail.getByRole("list"));
      const daily = limits.getByText("Daily").closest("li");
      expect(daily).toHaveTextContent("Unknown");
      expect(daily?.querySelector("[data-slot=progress]")).toBeNull();
      expect(detail.getByText("$8.10 spent")).toBeInTheDocument();
      expect(screen.queryByText(/unlimited/i)).toBeNull();
      // Two currencies, two lines, no total.
      expect(detail.getByText("$8.10 left")).toBeInTheDocument();
      expect(detail.getByText("CN¥30.00 left")).toBeInTheDocument();
      // Reset text verbatim, no countdown; a limit above 100 % has nothing left.
      const plan = limits.getByText("Plan").closest("li");
      expect(plan).toHaveTextContent("0%");
      expect(plan).toHaveTextContent("Resets with your next billing cycle");
      expect(limits.getByText("Resetting…")).toBeInTheDocument();
      expect(limits.getByText(/^Oct 28 at/)).toBeInTheDocument();
    });

    it("Should show the provider's own reset words in the closed row and in its name", () => {
      const words = (reset_text: string) =>
        viewModelOf([
          usageTarget({
            provider_id: "claude",
            provider_name: "Claude",
            windows: [
              usageWindow({
                id: "weekly",
                label: "Weekly",
                kind: "weekly",
                used_percent: 61,
                reset_text,
              }),
            ],
          }),
        ]);
      const { update } = renderPanel({ viewModel: words("tomorrow") });
      expect(within(trigger("claude")).getByText("tomorrow")).toBeInTheDocument();
      expect(trigger("claude")).toHaveAccessibleName("Claude, Weekly 39% left, tomorrow");
      update({ viewModel: words("") });
      expect(within(trigger("claude")).getByText("No reset time")).toBeInTheDocument();
      expect(trigger("claude")).toHaveAccessibleName("Claude, Weekly 39% left");
    });

    it("Should show a balance without a bar and offer no pin for it", async () => {
      const user = setup();
      renderPanel({ viewModel: viewModelOf([balanceTarget(NOW)]) });
      expect(trigger("openrouter")).toHaveAccessibleName("OpenRouter, $8.10 left");
      expect(within(row("openrouter")).queryByRole("progressbar")).toBeNull();
      await user.click(trigger("openrouter"));
      expect(screen.queryByRole("button", { name: "Pin to menu bar" })).toBeNull();
    });

    it("Should say what is left of raw counts", async () => {
      const user = setup();
      const target = usageTarget({
        provider_id: "cursor",
        provider_name: "Cursor",
        windows: [
          usageWindow({
            id: "monthly",
            label: "Monthly",
            kind: "monthly",
            used_percent: 24,
            used: { value: "120", unit: "requests" },
            limit: { value: "500", unit: "requests" },
          }),
        ],
      });
      renderPanel({ viewModel: viewModelOf([target]) });
      // The provider has no weekly limit: its row names the one it shows.
      expect(within(row("cursor")).getByText("Monthly")).toBeInTheDocument();
      await user.click(trigger("cursor"));
      expect(screen.getByText("380 requests of 500 requests left")).toBeInTheDocument();
    });

    it("Should update countdowns on the shared ticker without fetching (UT-060)", () => {
      vi.useFakeTimers({ toFake: ["Date", "setInterval", "clearInterval"] });
      vi.setSystemTime(NOW);
      const fetchSpy = vi.spyOn(globalThis, "fetch");
      const soon = usageTarget({
        provider_id: "codex",
        provider_name: "Codex",
        measured_at: iso(0),
        windows: [
          usageWindow({
            id: "session",
            label: "Session",
            kind: "session",
            used_percent: 10,
            resets_at: iso(2 * MINUTE),
          }),
        ],
      });
      const { unmount } = renderPanel({ viewModel: viewModelOf([soon]) });
      expect(trigger("codex")).toHaveAccessibleName("Codex, Session 90% left, resets in 2m");
      act(() => {
        vi.advanceTimersByTime(PROVIDER_USAGE_CLOCK_INTERVAL_MS);
      });
      expect(trigger("codex")).toHaveAccessibleName("Codex, Session 90% left, resets in 1m");
      act(() => {
        vi.advanceTimersByTime(4 * PROVIDER_USAGE_CLOCK_INTERVAL_MS);
      });
      expect(trigger("codex")).toHaveAccessibleName("Codex, Session 90% left, Resetting…");
      expect(fetchSpy).not.toHaveBeenCalled();
      // A frame left on the fake interval would stop every later frame of this file.
      unmount();
      vi.advanceTimersByTime(MINUTE);
    });

    it("Should keep an old reading, say that the last one failed, and offer a refresh", async () => {
      const user = setup();
      const { onAction } = renderPanel({ viewModel: viewModelOf([statusTargets(NOW).stale]) });
      expect(row("codex")).toHaveAttribute("data-stale", "true");
      expect(within(row("codex")).getByText("28%")).toBeInTheDocument();
      expect(within(row("codex")).getByText("Last reading failed")).toBeInTheDocument();
      expect(screen.getByRole("status")).toHaveTextContent("1 needs attention");
      await user.click(trigger("codex"));
      expect(within(row("codex")).getByText("Couldn't reach chatgpt.com")).toBeInTheDocument();
      await user.click(within(row("codex")).getByRole("button", { name: /^Refresh, alex@/ }));
      expect(onAction).toHaveBeenCalledWith("codex", "refresh");
    });

    it("Should keep cached rows under a notice and withdraw actions when CompozyOS is gone (UT-062)", async () => {
      const user = setup();
      renderPanel({
        daemonUnavailable: true,
        viewModel: viewModelOf([codexOkTarget(NOW), statusTargets(NOW).error]),
      });
      expect(screen.getByRole("alert")).toHaveTextContent(
        "CompozyOS unavailableShowing the last usage this window received."
      );
      expect(within(row("cursor")).getByText("Couldn't load usage")).toBeInTheDocument();
      expect(within(row("codex")).getByText("28%")).toBeInTheDocument();
      await user.click(trigger("codex"));
      expect(screen.queryByRole("button", { name: /^Refresh/ })).toBeNull();
      expect(screen.queryByRole("button", { name: /^Try again/ })).toBeNull();
    });

    it("Should offer one direct action per status, and Allow only on a macOS host (UT-063)", async () => {
      const user = setup();
      const status = statusTargets(NOW);
      const viewModel = viewModelOf([status.needsConsent, status.error]);
      const { onAction, onRefresh, update } = renderPanel({ viewModel });
      await user.click(screen.getByRole("button", { name: "Allow, Claude" }));
      expect(onAction).toHaveBeenCalledWith("claude", "allow_keychain");
      await user.click(screen.getByRole("button", { name: "Try again, Cursor" }));
      expect(onAction).toHaveBeenCalledWith("cursor", "retry");
      expect(screen.getByRole("status")).toHaveTextContent("2 need attention");
      await user.click(screen.getByRole("button", { name: "Refresh" }));
      expect(onRefresh).toHaveBeenCalledTimes(1);

      update({ pendingProviderIds: new Set(["cursor"]) });
      const busy = screen.getByRole("button", { name: "Try again, Cursor" });
      expect(busy).toBeDisabled();
      expect(busy).toHaveAttribute("aria-busy", "true");

      update({ isMacHost: false });
      expect(
        within(row("claude")).getByText("Needs access to its login in Keychain")
      ).toBeInTheDocument();
      expect(screen.queryByRole("button", { name: /^Allow/ })).toBeNull();
    });

    it("Should show how many readings are left while an explicit refresh runs", () => {
      const reading = { ...codexOkTarget(NOW), refreshing: true };
      const { update } = renderPanel({
        refreshing: true,
        viewModel: viewModelOf([claudeOkTarget(NOW), reading]),
      });
      const button = screen.getByRole("button", { name: "Refresh" });
      expect(button).toHaveAttribute("aria-busy", "true");
      expect(button).toBeDisabled();
      expect(screen.getByRole("status")).toHaveTextContent("1 left");
      update({ refreshing: false });
      // A background reading is not the operator's: the foot keeps the time.
      expect(screen.getByRole("status")).toHaveTextContent(/^Updated/);
    });

    it("Should hold the rows' place on the first read", () => {
      renderPanel({ viewModel: null, loading: true });
      // One named loading area in the rows' own shape, claiming nothing about the providers.
      const region = screen.getByRole("status");
      expect(region).toHaveAttribute("aria-busy", "true");
      expect(region).toHaveTextContent("Loading provider usage");
      expect(screen.getByRole("button", { name: "Refresh" })).toBeDisabled();
      expect(screen.queryByText("No providers to show")).toBeNull();
      expect(screen.queryByText("Provider usage is turned off")).toBeNull();
    });

    it.each([
      ["turned off", { enabled: false }, "Provider usage is turned off"],
      ["without a provider", {}, "No providers to show"],
    ])(
      "Should leave one way to the settings while usage is %s",
      async (_state, overrides, title) => {
        const user = setup();
        const onOpenSettings = vi.fn();
        renderPanel({
          onOpenSettings,
          viewModel: buildProviderUsageViewModel(usageEnvelope([], overrides, NOW)),
        });
        expect(screen.queryByRole("status")).toBeNull();
        expect(screen.getByText(title)).toBeInTheDocument();
        expect(screen.getAllByRole("button")).toHaveLength(1);
        await user.click(screen.getByRole("button", { name: "Open settings" }));
        expect(onOpenSettings).toHaveBeenCalledTimes(1);
      }
    );

    it("Should give the cause of a failed first read and read again on request", async () => {
      const user = setup();
      const onRetry = vi.fn();
      renderPanel({ viewModel: null, errorMessage: "unknown profile", onRetry });
      expect(screen.getByText("Couldn't load provider usage")).toBeInTheDocument();
      expect(screen.getByText("unknown profile")).toBeInTheDocument();
      expect(screen.getAllByRole("button")).toHaveLength(1);
      await user.click(screen.getByRole("button", { name: "Try again" }));
      expect(onRetry).toHaveBeenCalledTimes(1);
    });

    it.each([
      ["en", "Couldn't load provider usage", "CompozyOS unavailable", "Try again"],
      [
        "pt-BR",
        "Não foi possível carregar o uso dos provedores",
        "CompozyOS indisponível",
        "Tentar de novo",
      ],
    ] as const)(
      "Should say that CompozyOS does not answer when nothing is cached (%s)",
      (locale, title, reason, retry) => {
        renderWithClient(
          <LocaleProvider locale={locale}>
            <ProviderUsagePanel
              daemonUnavailable
              errorMessage={null}
              isMacHost
              onRetry={vi.fn()}
              title="Usage"
              viewModel={null}
            />
          </LocaleProvider>
        );
        expect(screen.getByText(title)).toBeInTheDocument();
        expect(screen.getByText(reason)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: retry })).toBeInTheDocument();
      }
    );
  });

  describe("Filters and preferences", () => {
    it("Should keep one provider per tab and reach the rows by search", async () => {
      const user = setup();
      renderPanel({
        viewModel: viewModelOf([claudeOkTarget(NOW), codexOkTarget(NOW), claudeAliasTarget(NOW)]),
      });
      await user.click(screen.getByRole("tab", { name: /Codex/ }));
      expect(rowOrder()).toEqual(["codex"]);
      await user.click(screen.getByRole("tab", { name: /^All/ }));
      await user.click(screen.getByRole("button", { name: "Search accounts" }));
      const field = screen.getByRole("textbox", { name: "Search accounts" });
      expect(field).toHaveFocus();
      await user.type(field, "team@");
      expect(rowOrder()).toEqual(["claude-work"]);
      await user.clear(field);
      await user.type(field, "zzz");
      expect(screen.getByText("No account matches “zzz”")).toBeInTheDocument();
      await user.keyboard("{Escape}");
      expect(rowOrder()).toHaveLength(3);
      await waitFor(() =>
        expect(screen.getByRole("button", { name: "Search accounts" })).toHaveFocus()
      );
    });

    it("Should keep an open search and give the reason when its last row leaves", async () => {
      const user = setup();
      const { unsupported } = statusTargets(NOW);
      const { update } = renderPanel({ viewModel: viewModelOf([codexOkTarget(NOW), unsupported]) });
      await user.click(screen.getByRole("button", { name: "Search accounts" }));
      await user.type(screen.getByRole("textbox", { name: "Search accounts" }), "codex");
      expect(screen.queryByRole("button", { name: "1 provider without usage data" })).toBeNull();

      const codex = { ...unsupported, provider_id: "codex", provider_name: "Codex" };
      update({ viewModel: viewModelOf([codex, unsupported]) });
      const field = screen.getByRole("textbox", { name: "Search accounts" });
      expect(field).toHaveValue("codex");
      expect(field).toHaveFocus();
      expect(
        screen.getByRole("button", { name: "2 providers without usage data" })
      ).toBeInTheDocument();

      await user.keyboard("{Escape}");
      expect(screen.queryByRole("textbox")).toBeNull();
      await waitFor(() => expect(screen.getByRole("button", { name: "Refresh" })).toHaveFocus());
      update({ viewModel: viewModelOf([codexOkTarget(NOW), claudeOkTarget(NOW)]) });
      expect(rowOrder()).toEqual(["codex", "claude"]);
    });

    it("Should change the period of every row", async () => {
      const user = setup();
      renderPanel();
      await user.click(screen.getByRole("button", { name: "5 hours" }));
      expect(trigger("codex")).toHaveAccessibleName(
        /5 hours 77% left, resets in 3h, Weekly at 28%$/
      );
      expect(trigger("claude")).toHaveAccessibleName(/5 hours 66% left/);
    });

    it("Should share the pin with the menu bar item and lead the group with it", async () => {
      const user = setup();
      const viewModel = viewModelOf([claudeOkTarget(NOW), claudeAliasTarget(NOW)]);
      render(<ProviderUsageTrayItem panelOpen={false} viewModel={viewModel} />);
      renderPanel({ viewModel });
      await user.click(trigger("claude-work"));
      await user.click(screen.getByRole("button", { name: "Pin to menu bar" }));
      expect(rowOrder()).toEqual(["claude-work", "claude"]);
      expect(trigger("claude-work")).toHaveAccessibleName(/, Pinned$/);
      expect(
        screen.getByRole("button", {
          name: "Usage, Claude Work, Weekly 70% left, resets in 1d 3h",
        })
      ).toBeInTheDocument();
      await user.click(screen.getByRole("button", { name: "Unpin" }));
      expect(rowOrder()).toEqual(["claude", "claude-work"]);
      expect(screen.getByRole("button", { name: "Usage, no numbers" })).toBeInTheDocument();
    });

    it("Should unpin a sign-in that cannot be read from the menu, not from its row", async () => {
      const user = setup();
      const { needsConsent } = statusTargets(NOW);
      providerUsagePreferencesStore.trigger.changed({
        profile: "default",
        patch: { pinnedId: needsConsent.provider_id },
      });
      const openMenu = async () => {
        await user.click(screen.getByRole("button", { name: "Usage options" }));
        await screen.findByRole("menuitemcheckbox", { name: "Hide account names" });
      };
      const { update } = renderPanel({
        viewModel: viewModelOf([{ ...claudeOkTarget(NOW), provider_id: needsConsent.provider_id }]),
      });
      await openMenu();
      // A row that opens has its own Unpin.
      expect(screen.queryByRole("menuitem", { name: /^Unpin/ })).toBeNull();
      await user.keyboard("{Escape}");
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());

      update({ viewModel: viewModelOf([needsConsent]) });
      const blocked = row(needsConsent.provider_id);
      expect(within(blocked).getByText("Pinned")).toBeInTheDocument();
      expect(within(blocked).getAllByRole("button")).toHaveLength(1);
      await openMenu();
      await user.click(screen.getByRole("menuitem", { name: "Unpin, Claude" }));
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
      expect(within(row(needsConsent.provider_id)).queryByText("Pinned")).toBeNull();
      expect(
        providerUsagePreferencesStore.getSnapshot().context.byProfile.default?.pinnedId
      ).toBeNull();
    });

    it("Should unpin an account that left with the management key, without its internal ID", async () => {
      const user = setup();
      const pinnedId = () =>
        providerUsagePreferencesStore.getSnapshot().context.byProfile.default?.pinnedId;
      providerUsagePreferencesStore.trigger.changed({
        profile: "default",
        patch: { pinnedId: "acc_mira" },
      });
      const { update } = renderPanel({ viewModel: null, loading: true });
      const openMenu = async () => {
        await user.click(screen.getByRole("button", { name: "Usage options" }));
        await screen.findByRole("menuitemcheckbox", { name: "Hide account names" });
      };
      await openMenu();
      // Nothing is known before the first reading, so the pin is not missing.
      expect(screen.queryByRole("menuitem", { name: /^Unpin/ })).toBeNull();
      await user.keyboard("{Escape}");
      await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());

      update({
        loading: false,
        viewModel: buildProviderUsageViewModel(hiddenUsageEnvelope("key-refused", NOW)),
      });
      expect(pinnedId()).toBe("acc_mira");
      await openMenu();
      await user.click(screen.getByRole("menuitem", { name: "Unpin" }));
      expect(pinnedId()).toBeNull();
    });

    it("Should hide every login and sort by the next reset from the menu", async () => {
      const user = setup();
      const viewModel = viewModelOf([claudeOkTarget(NOW), claudeAliasTarget(NOW)]);
      const onOpenSettings = vi.fn();
      const { container } = renderPanel({ onOpenSettings, viewModel });
      await user.click(trigger("claude"));
      const choose = async (role: "menuitem" | "menuitemcheckbox", name: string) => {
        await user.click(screen.getByRole("button", { name: "Usage options" }));
        await user.click(await screen.findByRole(role, { name }));
        if (role === "menuitemcheckbox") await user.keyboard("{Escape}");
        await waitFor(() => expect(screen.queryByRole("menu")).toBeNull());
      };
      await choose("menuitemcheckbox", "Hide account names");
      expect(trigger("claude")).toHaveAccessibleName(/^Claude 1, Max 20x/);
      expect(container.innerHTML).not.toContain("@studio.example");
      await choose("menuitemcheckbox", "Sort by next reset");
      expect(rowOrder()).toEqual(["claude-work", "claude"]);
      await choose("menuitem", "Usage settings");
      expect(onOpenSettings).toHaveBeenCalledTimes(1);
    });

    it("Should answer the search and refresh keys only where the panel owns them", async () => {
      const user = setup();
      const { onRefresh, update } = renderPanel();
      await user.keyboard("{Meta>}r{/Meta}{Meta>}f{/Meta}");
      expect(onRefresh).not.toHaveBeenCalled();
      expect(screen.queryByRole("textbox")).toBeNull();
      update({ shortcuts: true });
      await user.keyboard("{Meta>}r{/Meta}");
      expect(onRefresh).toHaveBeenCalledTimes(1);
      await user.keyboard("{Control>}f{/Control}");
      const field = screen.getByRole("textbox", { name: "Search accounts" });
      expect(field).toHaveFocus();
      await user.type(field, "codex");
      await user.click(trigger("codex"));
      expect(field).not.toHaveFocus();
      await user.keyboard("{Control>}f{/Control}");
      expect(field).toHaveFocus();
      expect(field).toHaveValue("codex");
    });

    it("Should take the keys by position only where the layout prints no Latin letter", () => {
      const { onRefresh } = renderPanel({ shortcuts: true });
      const press = (key: string, code: string) =>
        fireEvent.keyDown(document.body, { key, code, ctrlKey: true });
      // Dvorak prints "u" and "p" on the keys that are F and R on QWERTY.
      expect(press("u", "KeyF")).toBe(true);
      expect(press("p", "KeyR")).toBe(true);
      expect(onRefresh).not.toHaveBeenCalled();
      expect(screen.queryByRole("textbox")).toBeNull();
      // A Russian layout.
      expect(press("к", "KeyR")).toBe(false);
      expect(onRefresh).toHaveBeenCalledTimes(1);
      expect(press("а", "KeyF")).toBe(false);
      expect(screen.getByRole("textbox", { name: "Search accounts" })).toHaveFocus();
    });

    it("Should return to an open search without rows and leave the find key alone after it closes", async () => {
      const user = setup();
      const { unsupported } = statusTargets(NOW);
      const { update } = renderPanel({
        shortcuts: true,
        viewModel: viewModelOf([codexOkTarget(NOW), unsupported]),
      });
      await user.keyboard("{Control>}f{/Control}");
      await user.type(screen.getByRole("textbox", { name: "Search accounts" }), "codex");
      const codex = { ...unsupported, provider_id: "codex", provider_name: "Codex" };
      update({ viewModel: viewModelOf([codex, unsupported]) });
      const field = screen.getByRole("textbox", { name: "Search accounts" });

      for (const modifier of [{ metaKey: true }, { ctrlKey: true }]) {
        await user.click(screen.getByRole("button", { name: "2 providers without usage data" }));
        expect(field).not.toHaveFocus();
        // `fireEvent` returns false when the panel took the key from the browser.
        expect(fireEvent.keyDown(document.body, { key: "f", ...modifier })).toBe(false);
        expect(field).toHaveFocus();
        expect(field).toHaveValue("codex");
      }

      await user.keyboard("{Escape}");
      expect(screen.queryByRole("textbox")).toBeNull();
      expect(fireEvent.keyDown(document.body, { key: "f", metaKey: true })).toBe(true);
      expect(fireEvent.keyDown(document.body, { key: "f", ctrlKey: true })).toBe(true);
      expect(screen.queryByRole("textbox")).toBeNull();
    });
  });

  describe("Reset windows", () => {
    it("Should date every reset in words, draw none that is unknown, and open the row of a name", async () => {
      const user = setup();
      const noReset = usageTarget({
        provider_id: "cursor",
        provider_name: "Cursor",
        windows: [usageWindow({ id: "weekly", label: "Weekly", kind: "weekly", used_percent: 20 })],
      });
      renderPanel({
        viewModel: viewModelOf([codexOkTarget(NOW), noReset, balanceTarget(NOW)]),
      });
      await user.click(screen.getByRole("button", { name: "Show reset windows" }));
      const windows = within(screen.getByRole("list", { name: "Reset windows" }));
      const item = (name: string) => {
        const entry = windows.getByRole("button", { name }).closest("li");
        if (!entry) throw new Error(`no reset windows for ${name}`);
        return entry;
      };
      const codex = item("alex@studio.example");
      expect(codex).toHaveTextContent(/Weekly28%Oct 2\d at \d{2}:\d{2}/);
      expect(codex.querySelectorAll('[data-window="current"]')).toHaveLength(1);
      expect(item("Cursor")).toHaveTextContent("No reset time");
      expect(item("Cursor").querySelector("[data-window]")).toBeNull();
      expect(item("OpenRouter")).toHaveTextContent("No reading");

      await user.click(windows.getByRole("button", { name: "alex@studio.example" }));
      expect(trigger("codex")).toHaveAttribute("aria-expanded", "true");
      expect(trigger("codex")).toHaveFocus();
    });

    it("Should page through the periods and return to today", async () => {
      const user = setup();
      renderPanel();
      await user.click(screen.getByRole("button", { name: "Show reset windows" }));
      const today = screen.getByRole("button", { name: "Today" });
      expect(today).toBeDisabled();
      expect(screen.getByRole("button", { name: "Previous week" })).toBeDisabled();
      await user.click(screen.getByRole("button", { name: "Next week" }));
      expect(today).toBeEnabled();
      await user.click(today);
      expect(today).toBeDisabled();
      await user.click(screen.getByRole("button", { name: "5 hours" }));
      expect(screen.getByRole("button", { name: "Next 5 hours" })).toBeInTheDocument();
    });

    it("Should return to the list when the last row with numbers leaves", async () => {
      const user = setup();
      const { unsupported } = statusTargets(NOW);
      const { update } = renderPanel({ viewModel: viewModelOf([codexOkTarget(NOW), unsupported]) });
      // jsdom reads no stylesheet, so the class that hides the list stands for its visibility.
      const hiddenList = () =>
        screen.getByRole("button", { name: "1 provider without usage data" }).closest(".hidden");
      await user.click(screen.getByRole("button", { name: "Show reset windows" }));
      expect(hiddenList()).not.toBeNull();

      update({ viewModel: viewModelOf([unsupported]) });
      expect(hiddenList()).toBeNull();
      expect(screen.queryByRole("list", { name: "Reset windows" })).toBeNull();
    });

    it("Should say that no provider reports a window of the period", async () => {
      const user = setup();
      const monthly = usageTarget({
        provider_id: "cursor",
        provider_name: "Cursor",
        windows: [
          usageWindow({
            id: "monthly",
            label: "Monthly",
            kind: "monthly",
            used_percent: 20,
            resets_at: iso(8 * 24 * HOUR),
          }),
        ],
      });
      renderPanel({ viewModel: viewModelOf([monthly]) });
      await user.click(screen.getByRole("button", { name: "Show reset windows" }));
      expect(screen.getByText("No provider reports a reset window")).toBeInTheDocument();
      expect(screen.getByText("No weekly window")).toBeInTheDocument();
      expect(document.querySelector("[data-window]")).toBeNull();
    });
  });
});
