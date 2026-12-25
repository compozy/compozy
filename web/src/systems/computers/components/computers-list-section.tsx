import * as m from "@compozy/i18n/messages/computers";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";
import { CloudOff, Laptop, Plus, RefreshCw, Sparkles, TriangleAlert } from "@compozy/ui/icons";

import {
  Alert,
  AlertDescription,
  AlertTitle,
  Button,
  Empty,
  foldSearchText,
  searchTextIncludes,
  PillGroup,
  SearchInput,
} from "@compozy/ui";

import { PlanUsageMeter } from "@/systems/account/components/plan-usage-meter";
import { SettingsGroup } from "@/systems/settings/components/settings-group";

import type { AccountStateFixture, ComputerFixture } from "../mocks/remote-computers-types";
import { ComputerRow } from "./computer-row";

type ComputerFilter = "all" | "connected" | "offline" | "disabled";

function filterComputers(
  computers: readonly ComputerFixture[],
  query: string,
  filter: ComputerFilter
): ComputerFixture[] {
  const normalized = foldSearchText(query.trim());
  return computers.filter(computer => {
    if (filter === "connected" && computer.status !== "connected") return false;
    if (filter === "offline" && computer.status !== "offline") return false;
    if (filter === "disabled" && computer.status !== "disabled") return false;
    if (!normalized) return true;
    return searchTextIncludes(
      `${computer.name} ${computer.sshTarget ?? ""} ${computer.routeInUse?.address ?? ""}`,
      normalized
    );
  });
}

export interface ComputersBannersProps {
  cloudUnreachable: boolean;
  uninstallWarning: string | null;
  onRetryCloud: () => void;
  onDismissUninstallWarning: () => void;
}

/** Top-of-page notices for Settings → Computers (`_uiux.md` U1): cloud unreachable + uninstall warning. */
export function ComputersBanners({
  cloudUnreachable,
  uninstallWarning,
  onRetryCloud,
  onDismissUninstallWarning,
}: ComputersBannersProps) {
  const locale = useLocale();

  return (
    <>
      {cloudUnreachable ? (
        <Alert
          className="gap-y-1 py-2.5"
          data-testid="computers-cloud-unreachable"
          variant="warning"
        >
          <CloudOff aria-hidden="true" />
          <AlertTitle className="flex flex-wrap items-center justify-between gap-2">
            <span>{m.computers_cant_reach_compozy_cloud({}, { locale })}</span>
            <Button onClick={onRetryCloud} size="xs" type="button" variant="secondary">
              <RefreshCw aria-hidden="true" />
              {m.computers_try_again({}, { locale })}
            </Button>
          </AlertTitle>
          <AlertDescription>
            {m.computers_local_work_is_unaffected_computers_reachable_over_lan({}, { locale })}
          </AlertDescription>
        </Alert>
      ) : null}

      {uninstallWarning ? (
        <Alert
          className="gap-y-1 py-2.5"
          data-testid="computers-uninstall-warning"
          variant="warning"
        >
          <TriangleAlert aria-hidden="true" />
          <AlertTitle className="flex flex-wrap items-center justify-between gap-2">
            <span>{m.computers_removed_locally_uninstall_didnt_finish({}, { locale })}</span>
            <Button onClick={onDismissUninstallWarning} size="xs" type="button" variant="ghost">
              {m.computers_dismiss({}, { locale })}
            </Button>
          </AlertTitle>
          <AlertDescription>{uninstallWarning}</AlertDescription>
        </Alert>
      ) : null}
    </>
  );
}

export interface ComputersListSectionProps {
  account: AccountStateFixture;
  computers: readonly ComputerFixture[];
  selectedComputerId?: string | null;
  onAddComputer: () => void;
  onUpgrade?: () => void;
  onOpenDetails: (computer: ComputerFixture, tab?: "status" | "providers" | "update") => void;
  onRemove: (computer: ComputerFixture) => void;
  onRemoveRoute: (computer: ComputerFixture, routeId: string) => void;
  onRename: (computer: ComputerFixture) => void;
  onToggleEnabled: (computer: ComputerFixture, nextEnabled: boolean) => void;
}

/** Block 2 of Settings → Computers: Free quota meter, 10+ filter bar, empty state, and `ComputerRow` list. */
export function ComputersListSection({
  account,
  computers,
  selectedComputerId = null,
  onAddComputer,
  onUpgrade,
  onOpenDetails,
  onRemove,
  onRemoveRoute,
  onRename,
  onToggleEnabled,
}: ComputersListSectionProps) {
  const locale = useLocale();

  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<ComputerFilter>("all");

  const showFilterBar = computers.length >= 10;
  const visibleComputers = showFilterBar ? filterComputers(computers, query, filter) : computers;
  const needsProCount = computers.filter(item => item.status === "needs_pro").length;
  const activeCount = computers.filter(
    item => item.status !== "needs_pro" && item.status !== "disabled"
  ).length;
  const showQuotaMeter =
    account.signedIn && ((account.plan === "free" && computers.length > 0) || needsProCount > 0);

  return (
    <SettingsGroup
      action={
        showQuotaMeter ? (
          <PlanUsageMeter
            action={
              onUpgrade ? (
                <Button onClick={onUpgrade} size="xs" type="button" variant="secondary">
                  <Sparkles aria-hidden="true" />
                  {m.computers_upgrade({}, { locale })}
                </Button>
              ) : undefined
            }
            compact
            label={m.computers_remote_computers({}, { locale })}
            limit={account.remoteComputersLimit}
            needsProCount={needsProCount}
            unitLabel={m.computers_remote_computers_9({}, { locale })}
            used={needsProCount > 0 ? Math.max(1, activeCount) : account.remoteComputersUsed}
          />
        ) : undefined
      }
      data-testid="computers-list"
      description={
        needsProCount > 0
          ? m.computers_pro_ended_1_computer_stays_active_on_free({}, { locale })
          : undefined
      }
      title={
        computers.length > 0
          ? m.computers_computers_length({ length: computers.length }, { locale })
          : m.computers_computers({}, { locale })
      }
    >
      {showFilterBar ? (
        <div
          className="flex flex-wrap items-center justify-between gap-2.5 border-b border-line-soft px-4 py-2.5"
          data-testid="computers-filter-bar"
        >
          <SearchInput
            aria-label={m.computers_filter_computers({}, { locale })}
            containerClassName="w-60 bg-canvas"
            kbd={null}
            onChange={setQuery}
            placeholder={m.computers_filter_computers({}, { locale })}
            value={query}
          />
          <PillGroup
            aria-label={m.computers_filter_by_status({}, { locale })}
            items={[
              {
                value: "all",
                label: m.computers_all_length({ length: computers.length }, { locale }),
              },
              {
                value: "connected",
                label: m.computers_connected_length(
                  { length: String(computers.filter(c => c.status === "connected").length) },
                  { locale }
                ),
              },
              {
                value: "offline",
                label: m.computers_offline_length(
                  { length: String(computers.filter(c => c.status === "offline").length) },
                  { locale }
                ),
              },
              {
                value: "disabled",
                label: m.computers_turned_off_length(
                  { length: String(computers.filter(c => c.status === "disabled").length) },
                  { locale }
                ),
              },
            ]}
            onChange={next => setFilter(next as ComputerFilter)}
            size="sm"
            value={filter}
          />
        </div>
      ) : null}

      {computers.length === 0 ? (
        <Empty
          action={
            <Button
              data-testid="computers-add-button"
              onClick={onAddComputer}
              size="sm"
              type="button"
            >
              <Plus aria-hidden="true" />
              {m.computers_add_computer({}, { locale })}
            </Button>
          }
          className="px-6 py-10"
          data-testid="computers-empty"
          description={m.computers_add_one_over_ssh_or_link_one_to({}, { locale })}
          fill={false}
          icon={Laptop}
          title={m.computers_no_other_computers_yet({}, { locale })}
        />
      ) : visibleComputers.length === 0 ? (
        <Empty
          action={
            <Button
              onClick={() => {
                setQuery("");
                setFilter("all");
              }}
              size="sm"
              type="button"
              variant="outline"
            >
              {m.computers_clear_filter({}, { locale })}
            </Button>
          }
          className="px-6 py-8"
          description={m.computers_no_computers_match_value(
            { value: String(query.trim()) },
            { locale }
          )}
          fill={false}
          icon={Laptop}
          size="compact"
          title={m.computers_nothing_matches({}, { locale })}
        />
      ) : (
        visibleComputers.map(computer => (
          <ComputerRow
            computer={computer}
            key={computer.id}
            onOpenDetails={onOpenDetails}
            onRemove={onRemove}
            onRemoveRoute={onRemoveRoute}
            onRename={onRename}
            onToggleEnabled={onToggleEnabled}
            onUpgrade={onUpgrade}
            selected={selectedComputerId === computer.id}
          />
        ))
      )}
    </SettingsGroup>
  );
}
