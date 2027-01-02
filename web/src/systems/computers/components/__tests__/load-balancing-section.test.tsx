// Suite: Settings → Computers Load balancing section & host load projection (US-015, U1)
// Invariant: Load balancing stays hidden with fewer than 2 connected computers when off, shows
//            a collapsed summary, toggles load balancing, updates this-computer and per-computer
//            weights, omits this computer when local execution is off, and marks stale/null
//            resource samples as Unsampled. The subagent switch needs load balancing. Each row
//            shows its agents and automatic limit, and never an old value of a computer that
//            does not answer.
// Boundary IN: LoadBalancingSection and toHostLoadView.
// Boundary OUT: Daemon HTTP mutations (covered in use-local-computer-settings.test.tsx).

import { getLocalePreference, setLocalePreference } from "@compozy/i18n";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";

import { TooltipProvider } from "@compozy/ui";

import { toHostLoadView } from "../../lib/placement-view";
import { HOST_LIMITS, HOST_RESOURCES } from "../../mocks/load-balancing-fixtures";
import {
  COMPUTERS_FREE,
  COMPUTERS_PRO,
  LOCAL_COMPUTER,
} from "../../mocks/remote-computers-fixtures";
import { LoadBalancingSection } from "../load-balancing-section";

type SectionProps = Parameters<typeof LoadBalancingSection>[0];
type DefaultedProps =
  | "hostResources"
  | "automaticLimits"
  | "onChangeAutomaticLimit"
  | "distributeSubagents"
  | "onToggleDistributeSubagents";

function renderSection(
  props: Omit<SectionProps, DefaultedProps> & Partial<Pick<SectionProps, DefaultedProps>>
) {
  return render(
    <TooltipProvider>
      <LoadBalancingSection
        automaticLimits={new Map()}
        distributeSubagents={false}
        hostResources={new Map()}
        onChangeAutomaticLimit={vi.fn()}
        onToggleDistributeSubagents={vi.fn()}
        {...props}
      />
    </TooltipProvider>
  );
}

describe("LoadBalancingSection (US-015)", () => {
  it("localizes the weight labels but submits the same numeric preference for the same computer", () => {
    const previous = getLocalePreference();
    const onChangeComputerWeight = vi.fn();
    const view = renderSection({
      local: LOCAL_COMPUTER,
      computers: COMPUTERS_PRO,
      enabled: true,
      defaultOpen: true,
      onToggleEnabled: vi.fn(),
      onChangeLocalWeight: vi.fn(),
      onChangeComputerWeight,
    });
    try {
      act(() => {
        setLocalePreference("pt-BR");
      });
      expect(screen.getByTestId("computers-load-balancing-summary")).toHaveTextContent(
        "studio preferencial"
      );
      const field = screen.getByTestId("load-balancing-weight-cmp_7f3k2q9x");
      expect(field).toHaveTextContent("Apenas manual");
      fireEvent.change(field, { target: { value: "0" } });
      expect(onChangeComputerWeight).toHaveBeenCalledWith("cmp_7f3k2q9x", 0);
    } finally {
      view.unmount();
      setLocalePreference(previous);
    }
  });

  it("hides when fewer than 2 connected computers exist and load balancing is off", () => {
    const { container } = renderSection({
      local: LOCAL_COMPUTER,
      computers: [],
      enabled: false,
      onToggleEnabled: vi.fn(),
      onChangeLocalWeight: vi.fn(),
      onChangeComputerWeight: vi.fn(),
    });
    expect(container).toBeEmptyDOMElement();

    const { container: controllerOnly } = renderSection({
      local: { ...LOCAL_COMPUTER, localRunAgents: false },
      computers: COMPUTERS_FREE,
      enabled: false,
      onToggleEnabled: vi.fn(),
      onChangeLocalWeight: vi.fn(),
      onChangeComputerWeight: vi.fn(),
    });
    expect(controllerOnly).toBeEmptyDOMElement();
  });

  it("shows collapsed summary and allows toggling load balancing and weights for local + remote computers", () => {
    const onToggleEnabled = vi.fn();
    const onChangeLocalWeight = vi.fn();
    const onChangeComputerWeight = vi.fn();

    renderSection({
      local: LOCAL_COMPUTER,
      computers: COMPUTERS_PRO,
      enabled: true,
      defaultOpen: true,
      onToggleEnabled,
      onChangeLocalWeight,
      onChangeComputerWeight,
    });

    expect(screen.getByTestId("computers-load-balancing")).toBeInTheDocument();
    expect(screen.getByTestId("computers-load-balancing-summary")).toHaveTextContent(
      "studio prefer"
    );

    fireEvent.click(screen.getByRole("switch", { name: "Enable load balancing" }));
    expect(onToggleEnabled).toHaveBeenCalledWith(false);

    fireEvent.change(screen.getByTestId("load-balancing-weight-local"), {
      target: { value: "100" },
    });
    expect(onChangeLocalWeight).toHaveBeenCalledWith(100);

    fireEvent.change(screen.getByTestId("load-balancing-weight-cmp_7f3k2q9x"), {
      target: { value: "0" },
    });
    expect(onChangeComputerWeight).toHaveBeenCalledWith("cmp_7f3k2q9x", 0);
  });

  it("omits this computer weight row when local execution is off and disables selects while off", () => {
    renderSection({
      local: { ...LOCAL_COMPUTER, localRunAgents: false },
      computers: COMPUTERS_PRO,
      enabled: false,
      defaultOpen: true,
      onToggleEnabled: vi.fn(),
      onChangeLocalWeight: vi.fn(),
      onChangeComputerWeight: vi.fn(),
    });

    expect(screen.getByTestId("computers-load-balancing-summary")).toHaveTextContent("Off");
    expect(screen.queryByTestId("load-balancing-weight-local")).not.toBeInTheDocument();
    expect(screen.getByTestId("load-balancing-weight-cmp_1c9d0a2b")).toBeDisabled();
  });

  it("UT-033: the subagent switch is absent while load balancing is off and reports its next value", () => {
    const onToggleDistributeSubagents = vi.fn();
    const props = {
      local: LOCAL_COMPUTER,
      computers: COMPUTERS_PRO,
      defaultOpen: true,
      onToggleEnabled: vi.fn(),
      onToggleDistributeSubagents,
      onChangeLocalWeight: vi.fn(),
      onChangeComputerWeight: vi.fn(),
    };
    const name = "Use other computers for subagents";

    // A stored value does not show the switch while load balancing is off.
    const off = renderSection({ ...props, enabled: false, distributeSubagents: true });
    expect(screen.getByRole("switch", { name: "Enable load balancing" })).toBeInTheDocument();
    expect(screen.queryByRole("switch", { name })).not.toBeInTheDocument();
    off.unmount();

    const on = renderSection({ ...props, enabled: true, distributeSubagents: false });
    expect(screen.getByRole("switch", { name })).not.toBeChecked();
    fireEvent.click(screen.getByRole("switch", { name }));
    expect(onToggleDistributeSubagents).toHaveBeenLastCalledWith(true);
    on.unmount();

    renderSection({ ...props, enabled: true, distributeSubagents: true });
    expect(screen.getByRole("switch", { name })).toBeChecked();
    fireEvent.click(screen.getByRole("switch", { name }));
    expect(onToggleDistributeSubagents).toHaveBeenLastCalledWith(false);
  });

  it("UT-026: the load balancing section shows calculated, set, lowered and read-only limits", async () => {
    const user = userEvent.setup();
    const onChangeAutomaticLimit = vi.fn();
    renderSection({
      local: LOCAL_COMPUTER,
      computers: COMPUTERS_PRO,
      hostResources: HOST_RESOURCES,
      automaticLimits: HOST_LIMITS,
      enabled: true,
      defaultOpen: true,
      onToggleEnabled: vi.fn(),
      onChangeLocalWeight: vi.fn(),
      onChangeComputerWeight: vi.fn(),
      onChangeAutomaticLimit,
    });

    // Calculated: the field is empty and its placeholder is the calculated number.
    expect(screen.getByTestId("load-balancing-agents-local")).toHaveTextContent("3 of 8 agents");
    const localField = screen.getByRole("textbox", { name: "Automatic limit · MacBook Pro" });
    expect(localField).toHaveValue("");
    expect(localField).toHaveAttribute("placeholder", "8");

    // Set: the field shows the number.
    const studioField = screen.getByRole("textbox", { name: "Automatic limit · studio" });
    expect(studioField).toHaveValue("6");

    // Lowered and read-only: text, no field, and the setting that lowers the limit.
    const devboxLimit = within(screen.getByTestId("load-balancing-limit-cmp_7f3k2q9x"));
    expect(devboxLimit.queryByRole("textbox")).not.toBeInTheDocument();
    expect(devboxLimit.getByText("12 (calculated)")).toBeInTheDocument();
    expect(
      devboxLimit.getByText("limits.max_concurrent_agents lowers it to 5.")
    ).toBeInTheDocument();

    // Battery, disk and an older version are text. The count of the older version is not known.
    expect(screen.getByTestId("load-balancing-row-cmp_7f3k2q9x")).toHaveTextContent(
      "On battery · Low disk space"
    );
    expect(screen.getByTestId("load-balancing-row-cmp_9r5k3n7q")).toHaveTextContent(
      "Update required"
    );
    expect(screen.getByRole("img", { name: "Agents on mini-build: not known" })).toHaveTextContent(
      "–"
    );

    // Offline: the last contact, and no last values.
    const offline = screen.getByTestId("load-balancing-row-cmp_4b2m9x1p");
    expect(offline).toHaveTextContent("Offline · last contact");
    expect(offline).not.toHaveTextContent("agents");
    expect(within(offline).queryByRole("textbox")).not.toBeInTheDocument();

    // An invalid number stays in the field and is not saved.
    await user.type(localField, "101");
    await user.tab();
    expect(screen.getByRole("alert")).toHaveTextContent("Enter a whole number from 0 to 100.");
    expect(localField).toHaveAttribute("aria-invalid", "true");
    expect(onChangeAutomaticLimit).not.toHaveBeenCalled();

    await user.clear(localField);
    await user.type(localField, "4{Enter}");
    expect(onChangeAutomaticLimit).toHaveBeenLastCalledWith("local", 4);

    // An empty field goes back to the calculated limit.
    await user.clear(studioField);
    await user.tab();
    expect(onChangeAutomaticLimit).toHaveBeenLastCalledWith("cmp_1c9d0a2b", 0);
  });

  it("projects fresh host resource samples and marks stale or incomplete samples as unsampled", () => {
    const now = Date.parse("2026-11-24T12:00:10Z");
    const fresh = toHostLoadView(
      {
        cpu_count: 8,
        agents: { occupied: 0, limit: 4, limit_source: "calculated" },
        on_battery: null,
        disk_available: null,
        cpu_util: 0.25,
        mem_total: 16_000_000_000,
        mem_available: 8_000_000_000,
        sampled_at: "2026-11-24T12:00:05Z",
      },
      now
    );
    expect(fresh).toMatchObject({
      cpuCount: 8,
      cpuUtil: 0.25,
      stale: false,
      sampledAgoLabel: "5s ago",
    });

    const stale = toHostLoadView(
      {
        cpu_count: 8,
        agents: { occupied: 0, limit: 4, limit_source: "calculated" },
        on_battery: null,
        disk_available: null,
        cpu_util: 0.25,
        mem_total: 16_000_000_000,
        mem_available: 8_000_000_000,
        sampled_at: "2026-11-24T11:59:50Z",
      },
      now
    );
    expect(stale?.stale).toBe(true);

    expect(
      toHostLoadView(
        {
          cpu_count: 8,
          agents: { occupied: 0, limit: 4, limit_source: "calculated" },
          on_battery: null,
          disk_available: null,
          cpu_util: null,
          mem_total: 16_000_000_000,
          mem_available: 8_000_000_000,
          sampled_at: "2026-11-24T12:00:05Z",
        },
        now
      )
    ).toBeNull();
  });
});
