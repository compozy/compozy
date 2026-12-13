import {
  act,
  fireEvent,
  render,
  renderHook,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { useState } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { IntensityMeter, TooltipProvider, UIProvider } from "@compozy/ui";

import { FAVORITES_STORAGE_KEY, RECENTS_LIMIT, RECENTS_STORAGE_KEY } from "../favorites";
import { runtimeModelKey } from "../model-key";
import { openCodeModelProvider } from "../runtime-list-model";
import { SelectorFooter } from "../selector-footer";
import { RuntimeSelector, type RuntimeSelectorProps } from "../runtime-selector";
import { RuntimeModelFilter } from "../runtime-model-filter";
import { runtimeModelFilterOptions } from "../runtime-model-filter-model";
import {
  hydrateRuntimeFavoritesFromStorage,
  runtimeFavoritesStore,
} from "../runtime-favorites-store";
import { useRuntimeFavorites } from "../use-runtime-favorites";
import {
  reasoningEffortPosition,
  REASONING_EFFORT_ORDER,
  resolveReasoningState,
  type RuntimeACPOption,
  type RuntimeModelOption,
  type RuntimeProviderOption,
  type RuntimeSelectorValue,
} from "../types";
import { normalizeRuntimeSelectorValue } from "../runtime-advanced-options-model";

// ---------------------------------------------------------------------------
// Fixtures + harness
// ---------------------------------------------------------------------------

const codexProvider: RuntimeProviderOption = {
  id: "codex",
  name: "Codex",
  runtime_provider: "codex",
};
const claudeProvider: RuntimeProviderOption = {
  id: "claude",
  name: "Claude",
  runtime_provider: "claude",
};
const agyProvider: RuntimeProviderOption = {
  id: "agy",
  name: "Google Antigravity",
  runtime_provider: "agy",
};

const advancedACPOptions: RuntimeACPOption[] = [
  {
    id: "context_window",
    label: "Context window",
    description: "Maximum context for the next run",
    kind: "select",
    current_value_id: "200k",
    values: [
      {
        value: "200k",
        label: "200k tokens",
        group_id: "standard",
        group_label: "Standard",
      },
      {
        value: "1m",
        label: "1M tokens",
        group_id: "large",
        group_label: "Large",
      },
    ],
  },
  {
    id: "thinking",
    label: "Thinking",
    description: "Allow the provider to spend more time reasoning",
    kind: "boolean",
    current_bool: false,
  },
  {
    id: "model",
    label: "Private model alias",
    kind: "select",
    values: [{ value: "transport-model", label: "Transport model" }],
  },
];

// Invariant: the selector renders only public ACP controls, preserves grouped
// values, and emits typed overrides that remain valid as the model changes.
// Owning layer: runtime selector component and controller.
// Canonical suite: RuntimeSelector component integration suite.

// Browser-local favorites/recents must not leak across cases (each seeds its own).
beforeEach(async () => {
  window.localStorage.clear();
  await hydrateRuntimeFavoritesFromStorage();
});

function model(id: string, overrides: Partial<RuntimeModelOption> = {}): RuntimeModelOption {
  return {
    id,
    provider: "codex",
    name: id,
    efforts: [],
    availability: "live",
    curated: true,
    ...overrides,
  };
}

interface HarnessOptions {
  value: RuntimeSelectorValue;
  providers?: RuntimeProviderOption[];
  models?: RuntimeModelOption[];
  props?: Partial<RuntimeSelectorProps>;
}

function renderSelector({
  value,
  providers = [codexProvider],
  models = [],
  props,
}: HarnessOptions) {
  const onChange = vi.fn<(next: RuntimeSelectorValue) => void>();
  function Harness() {
    const [current, setCurrent] = useState<RuntimeSelectorValue>(value);
    return (
      <UIProvider reducedMotion="never" skipAnimations>
        <TooltipProvider delay={0}>
          <RuntimeSelector
            {...props}
            value={current}
            onChange={next => {
              onChange(next);
              setCurrent(next);
            }}
            providers={providers}
            models={models}
            triggerTestId="rt-trigger"
          />
        </TooltipProvider>
      </UIProvider>
    );
  }
  const result = render(<Harness />);
  return { onChange, unmount: result.unmount };
}

async function openSelector(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByTestId("rt-trigger"));
  const popup = await screen.findByTestId("runtime-selector-popup");
  // Motion applies its final opacity on a frame even with skipAnimations.
  await waitFor(() => expect(popup).toBeVisible());
  return popup;
}

function row(id: string): HTMLElement {
  const el = document.querySelector<HTMLElement>(`[data-model="${id}"]`);
  if (!el) throw new Error(`Missing model row "${id}"`);
  return el;
}

function stubTrackGeometry(track: HTMLElement) {
  vi.spyOn(track, "getBoundingClientRect").mockReturnValue({
    x: 0,
    y: 0,
    top: 0,
    left: 0,
    right: 216,
    bottom: 24,
    width: 216,
    height: 24,
    toJSON: () => ({}),
  } as DOMRect);
}

function clickTrackAt(track: HTMLElement, clientX: number) {
  fireEvent.pointerDown(track, { button: 0, clientX, pointerId: 1 });
  fireEvent.pointerUp(track, { clientX, pointerId: 1 });
}

function optionOrder(): string[] {
  return screen
    .getAllByRole("option")
    .map(node => node.getAttribute("data-model") ?? "")
    .filter(Boolean);
}

describe("RuntimeSelector read-only contract", () => {
  it("Should keep the trigger focusable and aria-disabled while preventing the popup from opening", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "gpt-a", reasoning_effort: "" },
      models: [model("gpt-a")],
      props: { readOnly: true },
    });

    const trigger = screen.getByTestId("rt-trigger");
    expect(trigger).toHaveAttribute("aria-disabled", "true");
    expect(trigger).not.toBeDisabled();
    trigger.focus();
    expect(trigger).toHaveFocus();
    await user.click(trigger);
    expect(screen.queryByTestId("runtime-selector-popup")).toBeNull();
    expect(onChange).not.toHaveBeenCalled();
  });
});

// ---------------------------------------------------------------------------
// Single-button trigger
// ---------------------------------------------------------------------------

describe("RuntimeSelector single-button trigger", () => {
  it("Should reopen with the latest catalog while preserving the closed selection", async () => {
    const user = userEvent.setup();
    const onChange = vi.fn();
    const value: RuntimeSelectorValue = {
      provider: "codex",
      model: "gpt-a",
      reasoning_effort: "",
    };
    const selector = (models: RuntimeModelOption[]) => (
      <UIProvider reducedMotion="never" skipAnimations>
        <TooltipProvider delay={0}>
          <RuntimeSelector
            value={value}
            onChange={onChange}
            providers={[codexProvider]}
            models={models}
            triggerTestId="rt-trigger"
          />
        </TooltipProvider>
      </UIProvider>
    );
    const { rerender } = render(selector([model("gpt-a", { name: "Original model" })]));
    await openSelector(user);
    expect(row("gpt-a")).toHaveTextContent("Original model");
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByTestId("runtime-selector-popup")).toBeNull());

    rerender(
      selector([model("gpt-a", { name: "Updated model" }), model("gpt-b", { name: "New model" })])
    );
    expect(screen.getByTestId("rt-trigger")).toHaveTextContent("Updated model");
    expect(onChange).not.toHaveBeenCalled();

    await openSelector(user);
    expect(row("gpt-a")).toHaveTextContent("Updated model");
    expect(row("gpt-a").querySelector("[data-selected-check]")).not.toBeNull();
    await user.click(row("gpt-b"));
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ provider: "codex", model: "gpt-b" }),
      undefined
    );
  });

  it("Should render one click surface that toggles the popup open and closed", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "gpt-a", reasoning_effort: "" },
      models: [model("gpt-a", { name: "GPT A" })],
    });

    const trigger = screen.getByTestId("rt-trigger");
    expect(trigger.tagName).toBe("BUTTON");
    // The whole closed selector is ONE button — no nested segment buttons.
    expect(trigger.querySelector("button")).toBeNull();

    await user.click(trigger);
    expect(await screen.findByTestId("runtime-selector-popup")).toBeInTheDocument();
    expect(trigger).toHaveAttribute("data-open", "true");
    expect(row("gpt-a").querySelector("[data-selected-check]")).not.toBeNull();

    await user.click(trigger);
    await waitFor(() =>
      expect(screen.queryByTestId("runtime-selector-popup")).not.toBeInTheDocument()
    );
    expect(trigger).toHaveAttribute("data-open", "false");
  });

  it.each([
    ["Meta", "metaKey"],
    ["Control", "ctrlKey"],
  ] as const)(
    "Should consume %s+J on the focused trigger before an ancestor shortcut boundary",
    async (_modifierName, modifier) => {
      const ancestorShortcutBoundary = vi.fn();
      function Instance() {
        const [value, setValue] = useState<RuntimeSelectorValue>({
          provider: "codex",
          model: "",
          reasoning_effort: "",
        });
        return (
          <RuntimeSelector
            value={value}
            onChange={setValue}
            providers={[codexProvider]}
            models={[]}
            triggerTestId="rt-focused"
          />
        );
      }
      render(
        <UIProvider reducedMotion="never" skipAnimations>
          <div
            onKeyDown={event => {
              ancestorShortcutBoundary(event.key);
              event.stopPropagation();
            }}
          >
            <Instance />
          </div>
        </UIProvider>
      );

      const trigger = screen.getByTestId("rt-focused");
      trigger.focus();

      const unrelatedAccepted = fireEvent.keyDown(trigger, {
        key: "k",
        [modifier]: true,
      });
      expect(unrelatedAccepted).toBe(true);
      expect(ancestorShortcutBoundary).toHaveBeenCalledOnce();
      expect(screen.queryByTestId("runtime-selector-popup")).not.toBeInTheDocument();

      ancestorShortcutBoundary.mockClear();
      const runtimeAccepted = fireEvent.keyDown(trigger, {
        key: "j",
        [modifier]: true,
      });

      expect(runtimeAccepted).toBe(false);
      expect(ancestorShortcutBoundary).not.toHaveBeenCalled();
      await waitFor(() => expect(screen.getByTestId("runtime-selector-popup")).toBeVisible());
    }
  );

  it("Should show only the model name as visible text — provider name and effort label live in the popup", () => {
    renderSelector({
      value: { provider: "codex", model: "leveled", reasoning_effort: "high" },
      models: [model("leveled", { name: "Leveled", efforts: ["low", "medium", "high"] })],
    });

    const trigger = screen.getByTestId("rt-trigger");
    // The model name is the only surface text: no provider name, no effort label
    // (the provider mark's embedded brand text is icon-internal, not a label).
    expect(within(trigger).getByText("Leveled")).toBeInTheDocument();
    expect(within(trigger).queryByText("Codex")).toBeNull();
    expect(within(trigger).queryByText("High")).toBeNull();
    // The full identity still reaches assistive tech through the accessible name.
    expect(trigger).toHaveAccessibleName("Runtime: Codex / Leveled, reasoning High");
  });

  it("Should not advertise any keyboard shortcut on the trigger", () => {
    renderSelector({
      value: { provider: "codex", model: "gpt-a", reasoning_effort: "" },
      models: [model("gpt-a", { name: "GPT A" })],
    });

    const trigger = screen.getByTestId("rt-trigger");
    expect(trigger).not.toHaveAttribute("aria-keyshortcuts");
    expect(trigger.querySelector("kbd")).toBeNull();
  });
});

// ---------------------------------------------------------------------------
// Reset-on-switch
// ---------------------------------------------------------------------------

describe("RuntimeSelector reasoning reset-on-switch", () => {
  it("Should reset reasoning_effort to '' when the picked model cannot honor the current effort", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "with-high", reasoning_effort: "high" },
      models: [
        model("with-high", { name: "With High", efforts: ["low", "medium", "high"] }),
        model("no-high", { name: "No High", efforts: ["low", "medium"] }),
      ],
    });

    await openSelector(user);
    await user.click(row("no-high"));

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "no-high",
      reasoning_effort: "",
    });
  });

  it("Should reset a saved effort the advertised ceiling removed even when a matrix lists it", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "with-medium", reasoning_effort: "medium" },
      models: [
        model("with-medium", { name: "With Medium", efforts: ["low", "medium", "high"] }),
        model("narrowed", {
          name: "Narrowed",
          efforts: ["low", "high", "max"],
          configurations: [
            { reasoning_effort: "low" },
            { reasoning_effort: "medium" },
            { reasoning_effort: "high" },
          ],
        }),
      ],
    });

    await openSelector(user);
    await user.click(row("narrowed"));

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "narrowed",
      reasoning_effort: "",
    });
  });

  it("Should not fall back to a configuration coordinate outside the advertised ceiling", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "with-medium", reasoning_effort: "medium" },
      models: [
        model("with-medium", { name: "With Medium", efforts: ["low", "medium", "high"] }),
        model("disjoint", {
          name: "Disjoint",
          efforts: ["low"],
          configurations: [{ reasoning_effort: "medium" }],
        }),
      ],
    });

    await openSelector(user);
    await user.click(row("disjoint"));

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "disjoint",
      reasoning_effort: "",
    });
  });

  it("Should clear a saved effort when the model exposes no selectable levels", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "with-medium", reasoning_effort: "medium" },
      models: [
        model("with-medium", { name: "With Medium", efforts: ["low", "medium", "high"] }),
        model("matrix-only", {
          name: "Matrix Only",
          efforts: [],
          configurations: [{ reasoning_effort: "medium" }],
        }),
      ],
    });

    await openSelector(user);
    await user.click(row("matrix-only"));

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "matrix-only",
      reasoning_effort: "",
    });
  });

  it("Should normalize a saved effort away when only a matrix coordinate names it", () => {
    const target = model("matrix-only", {
      name: "Matrix Only",
      efforts: [],
      configurations: [{ reasoning_effort: "medium" }],
    });

    expect(
      normalizeRuntimeSelectorValue(
        { provider: "codex", model: "matrix-only", reasoning_effort: "medium" },
        target
      ).reasoning_effort
    ).toBe("");
  });

  it("Should keep the current reasoning_effort when the picked model still supports it", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "with-high", reasoning_effort: "high" },
      models: [
        model("with-high", { name: "With High", efforts: ["low", "medium", "high"] }),
        model("also-high", { name: "Also High", efforts: ["medium", "high", "xhigh"] }),
      ],
    });

    await openSelector(user);
    await user.click(row("also-high"));

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "also-high",
      reasoning_effort: "high",
    });
  });
});

// ---------------------------------------------------------------------------
// ACP advanced options
// ---------------------------------------------------------------------------

describe("RuntimeSelector ACP advanced options", () => {
  it("Should use the selected model catalog descriptors before a session is active", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "gpt", reasoning_effort: "" },
      models: [model("gpt", { acp_options: advancedACPOptions })],
    });

    await openSelector(user);
    await user.click(screen.getByTestId("runtime-selector-advanced-toggle"));
    await user.click(screen.getByTestId("runtime-selector-option-thinking"));

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "gpt",
      reasoning_effort: "",
      acp_options: [{ id: "thinking", bool_value: true }],
    });
  });

  it("Should remove only the chosen override when Provider default is selected", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: {
        provider: "codex",
        model: "gpt",
        reasoning_effort: "",
        acp_options: [
          { id: "context_window", value_id: "1m" },
          { id: "thinking", bool_value: true },
        ],
      },
      models: [model("gpt", { acp_options: advancedACPOptions })],
    });

    await openSelector(user);
    await user.click(screen.getByTestId("runtime-selector-advanced-toggle"));
    await user.selectOptions(screen.getByTestId("runtime-selector-option-context_window"), "");

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "gpt",
      reasoning_effort: "",
      acp_options: [{ id: "thinking", bool_value: true }],
    });
  });

  it("Should disclose public grouped controls and emit typed select and boolean overrides", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "gpt", reasoning_effort: "" },
      models: [model("gpt")],
      props: { acpOptions: advancedACPOptions },
    });

    await openSelector(user);
    expect(screen.queryByTestId("runtime-selector-advanced-panel")).toBeNull();
    expect(screen.queryByText("Private model alias")).toBeNull();

    await user.click(screen.getByTestId("runtime-selector-advanced-toggle"));
    const panel = screen.getByTestId("runtime-selector-advanced-panel");
    expect(panel).toBeInTheDocument();

    const context = screen.getByTestId("runtime-selector-option-context_window");
    expect(context).toHaveValue("200k");
    expect(context.querySelector('optgroup[label="Standard"]')).toBeInTheDocument();
    expect(context.querySelector('optgroup[label="Large"]')).toBeInTheDocument();

    await user.selectOptions(context, "1m");
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "gpt",
      reasoning_effort: "",
      acp_options: [{ id: "context_window", value_id: "1m" }],
    });

    await user.click(screen.getByTestId("runtime-selector-option-thinking"));
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "gpt",
      reasoning_effort: "",
      acp_options: [
        { id: "context_window", value_id: "1m" },
        { id: "thinking", bool_value: true },
      ],
    });
  });

  it("Should disable advertised controls when the provider owns runtime settings", async () => {
    const user = userEvent.setup();
    const providerManaged: RuntimeProviderOption = {
      ...codexProvider,
      runtime_strategy: "provider_managed",
    };
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "gpt", reasoning_effort: "" },
      providers: [providerManaged],
      models: [model("gpt", { efforts: ["low", "high"] })],
      props: { acpOptions: advancedACPOptions, onSpeedChange: vi.fn(), speed: "normal" },
    });

    // A provider owning its settings is normal, not a warning.
    expect(screen.queryByRole("img", { name: "Provider managed" })).not.toBeInTheDocument();
    await openSelector(user);
    await user.click(screen.getByTestId("runtime-selector-advanced-toggle"));

    expect(screen.getByText("Provider managed")).toBeInTheDocument();
    expect(screen.getByTestId("runtime-selector-option-context_window")).toBeDisabled();
    expect(screen.getByTestId("runtime-selector-option-thinking")).toHaveAttribute(
      "aria-disabled",
      "true"
    );
    expect(screen.getByTestId("runtime-selector-reasoning-track")).toHaveAttribute(
      "aria-disabled",
      "true"
    );
    expect(screen.getByTestId("runtime-selector-speed")).toBeDisabled();
    expect(onChange).not.toHaveBeenCalled();
  });

  it("Should reject stale ACP selections when a model change leaves them unadvertised", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: {
        provider: "codex",
        model: "with-context",
        reasoning_effort: "",
        acp_options: [{ id: "context_window", value_id: "private-transport-alias" }],
      },
      models: [model("with-context"), model("without-context")],
      props: { acpOptions: advancedACPOptions },
    });

    await openSelector(user);
    await user.click(row("without-context"));

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "without-context",
      reasoning_effort: "",
      acp_options: undefined,
    });
  });

  it("Should expose native Antigravity Hydrogen xhigh without borrowing it for Argon", async () => {
    const user = userEvent.setup();
    const thoughtLevel = (values: string[]): RuntimeACPOption[] => [
      {
        id: "thought_level",
        label: "Thinking",
        category: "thought_level",
        kind: "select",
        current_value_id: "medium",
        values: values.map(value => ({ value })),
      },
    ];
    const argon = model("gemini-4-argon", {
      provider: "agy",
      name: "Gemini 4 Argon",
      efforts: ["low", "medium", "high"],
      acp_options: thoughtLevel(["low", "medium", "high"]),
    });
    const hydrogen = model("gemini-4-hydrogen", {
      provider: "agy",
      name: "Gemini 4 Hydrogen",
      efforts: ["low", "medium", "high", "xhigh"],
      acp_options: thoughtLevel(["low", "medium", "high", "xhigh"]),
    });
    const { onChange } = renderSelector({
      value: { provider: "agy", model: "gemini-4-argon", reasoning_effort: "" },
      providers: [agyProvider],
      models: [argon, hydrogen],
    });

    await openSelector(user);
    const track = screen.getByTestId("runtime-selector-reasoning-track");
    expect(track).toHaveAttribute("aria-valuemax", "2");

    await user.click(row("gemini-4-hydrogen"));
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "agy",
      model: "gemini-4-hydrogen",
      reasoning_effort: "",
    });
    // Four advertised levels: the fourth stop is Hydrogen's xhigh, and the highest
    // offered level is not a universal `max`.
    expect(track).toHaveAttribute("aria-valuemax", "3");
    fireEvent.keyDown(track, { key: "End" });
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "agy",
      model: "gemini-4-hydrogen",
      reasoning_effort: "xhigh",
    });

    // The advertised thought_level descriptor stays the reasoning control; with no
    // other controls there is no duplicate advanced select.
    expect(screen.queryByTestId("runtime-selector-advanced-toggle")).toBeNull();
    expect(screen.queryByTestId("runtime-selector-option-thought_level")).toBeNull();

    await user.click(row("gemini-4-argon"));
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "agy",
      model: "gemini-4-argon",
      reasoning_effort: "",
    });
    expect(track).toHaveAttribute("aria-valuemax", "2");
    fireEvent.keyDown(track, { key: "End" });
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "agy",
      model: "gemini-4-argon",
      reasoning_effort: "high",
    });
  });
});

// ---------------------------------------------------------------------------
// Reasoning trigger segment + footer
// ---------------------------------------------------------------------------

describe("RuntimeSelector reasoning trigger + footer", () => {
  it("Should hide the trigger meter when the selected model exposes no efforts", () => {
    renderSelector({
      value: { provider: "codex", model: "plain", reasoning_effort: "" },
      models: [model("plain", { name: "Plain", supports_reasoning: false, efforts: [] })],
    });

    const trigger = screen.getByTestId("rt-trigger");
    expect(trigger.querySelector('[data-slot="intensity-meter"]')).toBeNull();
  });

  it("Should expose only the model's efforts as slider stops in canonical order — no None, no Default", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "leveled", reasoning_effort: "" },
      models: [
        model("leveled", {
          name: "Leveled",
          efforts: ["none", "high", "low", "xhigh", "medium"],
        }),
      ],
    });

    await openSelector(user);

    // `none` is filtered out and there is no "" (Default) stop: four real levels
    // → aria range 0..3, and the range edges are the lowest/highest real levels.
    const track = screen.getByTestId("runtime-selector-reasoning-track");
    expect(track).toHaveAttribute("aria-valuemin", "0");
    expect(track).toHaveAttribute("aria-valuemax", "3");
    fireEvent.keyDown(track, { key: "Home" });
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "leveled",
      reasoning_effort: "low",
    });
    fireEvent.keyDown(track, { key: "End" });
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "leveled",
      reasoning_effort: "xhigh",
    });
    const strip = screen.getByTestId("runtime-selector-reasoning");
    expect(within(strip).queryByText("Default")).not.toBeInTheDocument();
    expect(within(strip).queryByText("None")).not.toBeInTheDocument();
  });

  it("Should commit the level under the pointer when the track is clicked", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "leveled", reasoning_effort: "" },
      models: [model("leveled", { name: "Leveled", efforts: ["low", "medium", "high"] })],
    });

    await openSelector(user);
    const track = screen.getByTestId("runtime-selector-reasoning-track");
    // jsdom has no layout: give the track real geometry so the pointer x → stop
    // math resolves (16px round caps padded on both sides).
    stubTrackGeometry(track);

    // Press + release at the far right cap → the highest level commits.
    clickTrackAt(track, 208);

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "leveled",
      reasoning_effort: "high",
    });
  });
});

// ---------------------------------------------------------------------------
// Reasoning slider
// ---------------------------------------------------------------------------

describe("RuntimeSelector reasoning slider", () => {
  const sliderTrack = () => screen.getByTestId("runtime-selector-reasoning-track");

  it("Should preselect the model default while the wire value stays ''", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "leveled", reasoning_effort: "" },
      models: [
        model("leveled", {
          name: "Leveled",
          efforts: ["low", "medium", "high"],
          default_effort: "medium",
        }),
      ],
    });

    const trigger = screen.getByTestId("rt-trigger");
    const meter = trigger.querySelector('[data-slot="intensity-meter"]');
    expect(meter).not.toBeNull();
    expect(meter).toHaveAttribute("data-hollow", "false");
    expect(meter).toHaveAttribute("data-position", "4");
    expect(within(trigger).queryByText("Medium")).toBeNull();

    await openSelector(user);

    // The default reads as selected (filled range, current label in the thumb
    // tip) without ever emitting a change — "" still means provider default on
    // the wire.
    const track = sliderTrack();
    expect(track).toHaveAttribute("aria-valuenow", "1");
    expect(track).toHaveAttribute("aria-valuetext", "Medium (model default)");
    expect(screen.getByTestId("runtime-selector-reasoning-tip")).toHaveTextContent("Medium");
    expect(screen.getByTestId("runtime-selector-reasoning-slider")).toHaveAttribute(
      "data-unset",
      "false"
    );
    expect(onChange).not.toHaveBeenCalled();
  });

  it("Should expose exactly the model's advertised levels when a provider offers more", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "capped", reasoning_effort: "" },
      models: [model("capped", { name: "Capped", efforts: ["low", "high", "max"] })],
    });

    await openSelector(user);

    // The slider renders `efforts` untouched: three advertised levels → range
    // 0..2 with low/max at the edges, so no medium stop can appear.
    const track = sliderTrack();
    expect(track).toHaveAttribute("aria-valuemin", "0");
    expect(track).toHaveAttribute("aria-valuemax", "2");
    fireEvent.keyDown(track, { key: "Home" });
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "capped",
      reasoning_effort: "low",
    });
    fireEvent.keyDown(track, { key: "End" });
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "capped",
      reasoning_effort: "max",
    });
  });

  it("Should reflect an explicit wire value on the slider", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "leveled", reasoning_effort: "high" },
      models: [model("leveled", { name: "Leveled", efforts: ["low", "medium", "high"] })],
    });

    await openSelector(user);

    const track = sliderTrack();
    expect(track).toHaveAttribute("aria-valuenow", "2");
    expect(track).toHaveAttribute("aria-valuetext", "High");
  });

  it("Should step levels with arrow keys and jump with Home/End on the slider track", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "leveled", reasoning_effort: "" },
      models: [
        model("leveled", {
          name: "Leveled",
          efforts: ["low", "medium", "high"],
          default_effort: "medium",
        }),
      ],
    });

    await openSelector(user);

    // Stepping starts from the displayed default (medium).
    fireEvent.keyDown(sliderTrack(), { key: "ArrowRight" });
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "leveled",
      reasoning_effort: "high",
    });

    fireEvent.keyDown(sliderTrack(), { key: "ArrowLeft" });
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "leveled",
      reasoning_effort: "medium",
    });

    fireEvent.keyDown(sliderTrack(), { key: "Home" });
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "leveled",
      reasoning_effort: "low",
    });

    fireEvent.keyDown(sliderTrack(), { key: "End" });
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "leveled",
      reasoning_effort: "high",
    });
  });

  it("Should commit the displayed default explicitly when its track position is clicked", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "leveled", reasoning_effort: "" },
      models: [
        model("leveled", {
          name: "Leveled",
          efforts: ["low", "medium", "high"],
          default_effort: "medium",
        }),
      ],
    });

    await openSelector(user);
    const track = sliderTrack();
    stubTrackGeometry(track);

    // Clicking the already-displayed default (track center = medium) is an
    // explicit pick: the level goes on the wire instead of remaining "".
    clickTrackAt(track, 108);

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "leveled",
      reasoning_effort: "medium",
    });
  });

  it("Should rest unset when the model has no default and select the first level on an arrow key", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "leveled", reasoning_effort: "" },
      models: [model("leveled", { name: "Leveled", efforts: ["low", "medium", "high"] })],
    });

    const meter = screen.getByTestId("rt-trigger").querySelector('[data-slot="intensity-meter"]');
    expect(meter).not.toBeNull();
    expect(meter).toHaveAttribute("data-hollow", "true");
    expect(meter).toHaveAttribute("data-position", "0");

    await openSelector(user);

    expect(screen.getByTestId("runtime-selector-reasoning-slider")).toHaveAttribute(
      "data-unset",
      "true"
    );
    expect(sliderTrack()).toHaveAttribute("aria-valuetext", "Provider default");

    fireEvent.keyDown(sliderTrack(), { key: "ArrowRight" });
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "leveled",
      reasoning_effort: "low",
    });
  });
});

// ---------------------------------------------------------------------------
// Needs-auth provider
// ---------------------------------------------------------------------------

describe("RuntimeSelector needs-auth provider", () => {
  const authProvider: RuntimeProviderOption = {
    id: "codex",
    name: "Codex",
    runtime_provider: "codex",
    needs_auth: true,
  };
  const authModels = [
    model("gpt-a", {
      name: "GPT A",
      availability: "unavailable",
      disabled: true,
      disabled_reason: "Sign in",
    }),
    model("gpt-b", {
      name: "GPT B",
      availability: "unavailable",
      disabled: true,
      disabled_reason: "Sign in",
    }),
  ];

  it("Should expose a model-unavailable warning to assistive tech on the trigger", () => {
    renderSelector({
      value: { provider: "codex", model: "gone", reasoning_effort: "" },
      models: [
        model("gone", {
          name: "Gone",
          availability: "unavailable",
          disabled: true,
          disabled_reason: "Unavailable",
        }),
      ],
    });

    expect(screen.getByRole("img", { name: "Model unavailable" })).toBeInTheDocument();
  });

  it("Should not emit onChange when a disabled row is clicked", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: [authProvider],
      models: authModels,
    });

    expect(screen.getByRole("img", { name: "Provider needs sign in" })).toBeInTheDocument();
    await openSelector(user);
    expect(document.querySelector('[data-rail="codex"]')).toHaveAttribute("data-dim", "true");
    expect(row("gpt-a")).toHaveAttribute("data-disabled", "true");
    expect(row("gpt-a")).toHaveTextContent("Sign in");
    await user.click(row("gpt-a"));

    expect(onChange).not.toHaveBeenCalled();
  });
});

describe("RuntimeSelector provider tooltips", () => {
  it("Should show the provider name on hover and keyboard focus without a native title", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: [codexProvider, claudeProvider],
      models: [model("gpt-a")],
    });

    await openSelector(user);
    const providerChip = screen.getByRole("radio", { name: "Codex" });
    expect(providerChip).not.toHaveAttribute("title");

    await user.hover(providerChip);
    expect(
      await screen.findByText("Codex", { selector: '[data-slot="tooltip-content"]' })
    ).toBeInTheDocument();

    await user.unhover(providerChip);
    act(() => providerChip.focus());
    expect(
      await screen.findByText("Codex", { selector: '[data-slot="tooltip-content"]' })
    ).toBeInTheDocument();
  });

  it("Should preserve the needs-sign-in label in the provider tooltip", async () => {
    const user = userEvent.setup();
    const authProvider: RuntimeProviderOption = {
      ...codexProvider,
      needs_auth: true,
    };
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: [authProvider],
      models: [
        model("gpt-a", {
          availability: "unavailable",
          disabled: true,
          disabled_reason: "Sign in",
        }),
      ],
    });

    await openSelector(user);
    const providerChip = screen.getByRole("radio", { name: "Codex · needs sign in" });
    expect(providerChip).not.toHaveAttribute("title");
    await user.hover(providerChip);

    expect(
      await screen.findByText("Codex · needs sign in", {
        selector: '[data-slot="tooltip-content"]',
      })
    ).toBeInTheDocument();
  });

  it("Should not show a provider tooltip for disabled chips while searching", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: [codexProvider],
      models: [model("gpt-a")],
    });

    await openSelector(user);
    fireEvent.change(screen.getByTestId("runtime-selector-search"), {
      target: { value: "gpt" },
    });
    const providerChip = screen.getByRole("radio", { name: "Codex" });
    expect(providerChip).toBeDisabled();

    await user.hover(providerChip);
    expect(
      screen.queryByText("Codex", { selector: '[data-slot="tooltip-content"]' })
    ).not.toBeInTheDocument();
  });

  it("Should reveal the full model name and OpenCode provider label on hover without a tab stop", async () => {
    const user = userEvent.setup();
    const longName = "Acme Model With A Very Long Display Name";
    renderSelector({
      value: { provider: "opencode", model: "", reasoning_effort: "" },
      providers: [{ id: "opencode", name: "OpenCode" }],
      models: [model("openrouter/acme/model", { provider: "opencode", name: longName })],
    });

    await openSelector(user);
    const option = row("openrouter/acme/model");
    const name = within(option).getByText(longName);
    const providerLabel = within(option).getByText("openrouter");
    // The tooltip trigger is pointer-only: a focusable trigger inside the
    // listbox option would add a tab stop and break the combobox pattern.
    expect(name).not.toHaveAttribute("tabindex");
    expect(name).not.toHaveAttribute("role", "button");
    expect(option.querySelector('[tabindex="0"], [role="button"]')).toBeNull();

    await user.hover(name);
    expect(
      await screen.findByText(longName, { selector: '[data-slot="tooltip-content"]' })
    ).toBeInTheDocument();
    await user.unhover(name);

    await user.hover(providerLabel);
    expect(
      await screen.findByText("openrouter", { selector: '[data-slot="tooltip-content"]' })
    ).toBeInTheDocument();
  });

  it("Should show the provider name when a pinned model row glyph is hovered", async () => {
    const user = userEvent.setup();
    window.localStorage.setItem(
      FAVORITES_STORAGE_KEY,
      JSON.stringify([runtimeModelKey("codex", "gpt-a")])
    );
    await hydrateRuntimeFavoritesFromStorage();
    renderSelector({
      value: { provider: "", model: "", reasoning_effort: "" },
      models: [model("gpt-a", { name: "GPT A" })],
    });

    await openSelector(user);
    const providerGlyph = row("gpt-a").querySelector<HTMLElement>('[data-kind="codex"]');
    expect(providerGlyph).not.toBeNull();
    expect(providerGlyph).not.toHaveAttribute("title");

    await user.hover(providerGlyph!);
    expect(
      await screen.findByText("Codex", { selector: '[data-slot="tooltip-content"]' })
    ).toBeInTheDocument();
  });
});

describe("RuntimeSelector group availability", () => {
  it("Should label a group Unavailable when every model is unavailable", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [
        model("gone-a", {
          name: "Gone A",
          availability: "unavailable",
          disabled: true,
          disabled_reason: "Offline",
        }),
        model("gone-b", {
          name: "Gone B",
          availability: "unavailable",
          disabled: true,
          disabled_reason: "Offline",
        }),
      ],
    });

    await openSelector(user);

    const groupHead = screen
      .getByTestId("runtime-selector-list")
      .querySelector('[role="presentation"]');
    expect(groupHead).toHaveTextContent("Unavailable");
    expect(groupHead).not.toHaveTextContent("Live");
  });

  it("Should keep Stale ahead of Unavailable when any model is stale", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [
        model("stale-a", { name: "Stale A", availability: "stale" }),
        model("gone-b", {
          name: "Gone B",
          availability: "unavailable",
          disabled: true,
          disabled_reason: "Offline",
        }),
      ],
    });

    await openSelector(user);

    const groupHead = screen
      .getByTestId("runtime-selector-list")
      .querySelector('[role="presentation"]');
    expect(groupHead).toHaveTextContent("Stale");
    expect(groupHead).not.toHaveTextContent("Unavailable");
  });
});

// ---------------------------------------------------------------------------
// Custom model ID
// ---------------------------------------------------------------------------

describe("RuntimeSelector custom model id", () => {
  it("Should commit an unknown query as a custom model id when the custom button is clicked", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("known", { name: "Known" })],
    });

    await openSelector(user);
    fireEvent.change(screen.getByTestId("runtime-selector-search"), {
      target: { value: "custom-unknown-model" },
    });
    await user.click(await screen.findByTestId("runtime-selector-custom"));

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "custom-unknown-model",
      reasoning_effort: "",
    });
    expect(screen.getByTestId("runtime-selector-popup")).toBeInTheDocument();
    expect(screen.getByRole("combobox", { name: "Search models and providers" })).toHaveValue(
      "custom-unknown-model"
    );
  });

  it("Should commit an exact model id on Enter from the dedicated entry", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("known", { name: "Known" })],
    });

    await openSelector(user);
    await user.click(screen.getByTestId("runtime-selector-custom"));
    const exactInput = screen.getByRole("textbox", { name: "Use this exact model name" });
    await user.type(exactInput, "auto");
    fireEvent.keyDown(exactInput, { key: "Enter" });

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "auto",
      reasoning_effort: "",
    });
    await waitFor(() =>
      expect(
        screen.queryByRole("textbox", { name: "Use this exact model name" })
      ).not.toBeInTheDocument()
    );
    const catalogSearch = screen.getByRole("combobox", {
      name: "Search models and providers",
    });
    expect(catalogSearch).toHaveFocus();
    expect(screen.getByTestId("runtime-selector-popup")).toBeInTheDocument();
  });

  it("Should expose a visible exact-id field and commit its value", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("known", { name: "Known" })],
    });

    await openSelector(user);
    const custom = await screen.findByTestId("runtime-selector-custom");
    expect(custom).toHaveTextContent("Use an exact custom model ID…");
    await user.click(custom);
    const exactInput = screen.getByRole("textbox", { name: "Use this exact model name" });
    expect(exactInput).toHaveFocus();
    expect(screen.getByTestId("runtime-selector-custom")).toBeDisabled();

    await user.type(exactInput, "composer-2.5");
    await user.click(screen.getByRole("button", { name: 'Use "composer-2.5"' }));

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "composer-2.5",
      reasoning_effort: "",
    });
    await waitFor(() =>
      expect(
        screen.queryByRole("textbox", { name: "Use this exact model name" })
      ).not.toBeInTheDocument()
    );
    expect(screen.getByRole("combobox", { name: "Search models and providers" })).toHaveFocus();
    expect(screen.getByTestId("runtime-selector-popup")).toBeInTheDocument();
  });

  it("Should cancel exact entry and restore focus to the catalog search", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("known", { name: "Known" })],
    });

    await openSelector(user);
    await user.click(screen.getByTestId("runtime-selector-custom"));
    const exactInput = screen.getByRole("textbox", { name: "Use this exact model name" });
    await user.type(exactInput, "discard-me");
    await user.click(screen.getByRole("button", { name: "Return to model search" }));

    const catalogSearch = screen.getByRole("combobox", {
      name: "Search models and providers",
    });
    expect(catalogSearch).toHaveValue("");
    expect(catalogSearch).toHaveFocus();
    expect(screen.getByTestId("runtime-selector-popup")).toBeInTheDocument();
    expect(onChange).not.toHaveBeenCalled();
  });

  it("Should keep exact-id entry available while the catalog is loading", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [],
      props: { loading: true },
    });

    await openSelector(user);
    await user.click(screen.getByRole("button", { name: "Use an exact custom model ID…" }));

    expect(screen.getByRole("textbox", { name: "Use this exact model name" })).toHaveFocus();
    expect(screen.queryByTestId("runtime-selector-loading")).not.toBeInTheDocument();
  });

  it("Should not offer a custom commit when no explicit provider is active", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      // All rail active with no selected provider → there is no explicit target.
      value: { provider: "", model: "", reasoning_effort: "" },
      providers: [codexProvider, claudeProvider],
      models: [model("known", { name: "Known" })],
    });

    await openSelector(user);
    const search = screen.getByTestId("runtime-selector-search");
    fireEvent.change(search, { target: { value: "custom-unknown-model" } });

    // No provider target → the affordance is hidden and Enter emits nothing.
    await waitFor(() =>
      expect(screen.queryByTestId("runtime-selector-custom")).not.toBeInTheDocument()
    );
    fireEvent.keyDown(search, { key: "Enter" });
    expect(onChange).not.toHaveBeenCalled();
  });

  it("Should accept an exact provider and model when the host allows custom providers", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "", model: "", reasoning_effort: "" },
      providers: [],
      models: [],
      props: { allowCustomProvider: true, catalogStatus: "catalog unavailable" },
    });

    await openSelector(user);
    await user.click(screen.getByTestId("runtime-selector-custom"));
    const exactInput = screen.getByRole("textbox", { name: "Use this exact provider name" });
    await user.type(exactInput, "custom-acp/model-v2");
    fireEvent.keyDown(exactInput, { key: "Enter" });

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "custom-acp",
      model: "model-v2",
      reasoning_effort: "",
    });
  });

  it("Should offer a custom commit for the active provider even when the id is known under another provider", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: [codexProvider, claudeProvider],
      // "shared" exists ONLY under Claude — it must not block "shared" as a custom Codex id.
      models: [model("shared", { provider: "claude", name: "Shared on Claude" })],
    });

    await openSelector(user);
    fireEvent.change(screen.getByTestId("runtime-selector-search"), {
      target: { value: "shared" },
    });
    const custom = await screen.findByTestId("runtime-selector-custom");
    expect(custom).toHaveTextContent('Use "shared"');
    await user.click(custom);

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "shared",
      reasoning_effort: "",
    });
  });

  it("Should not offer a custom commit when the id exactly matches a model under the active provider", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: [codexProvider],
      models: [model("gpt-5.6", { name: "GPT 5.6" })],
    });

    await openSelector(user);
    fireEvent.change(screen.getByTestId("runtime-selector-search"), {
      target: { value: "gpt-5.6" },
    });

    // Exact (codex, gpt-5.6) match → the real row is offered, never a custom commit.
    await waitFor(() => expect(row("gpt-5.6")).toBeInTheDocument());
    const custom = screen.getByTestId("runtime-selector-custom");
    expect(custom).toHaveTextContent("Use an exact custom model ID…");
    expect(custom).not.toHaveTextContent('Use "gpt-5.6"');
  });

  it("Should emit the exact rail-selected provider for a custom id", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "", model: "", reasoning_effort: "" },
      providers: [codexProvider, claudeProvider],
      models: [model("codex-a", { provider: "codex", name: "Codex A" })],
    });

    await openSelector(user);
    // Pick the Claude provider rail — the custom target is now explicitly Claude.
    await user.click(document.querySelector('[data-rail="claude"]')!);
    fireEvent.change(screen.getByTestId("runtime-selector-search"), {
      target: { value: "custom-z" },
    });
    await user.click(await screen.findByTestId("runtime-selector-custom"));

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "claude",
      model: "custom-z",
      reasoning_effort: "",
    });
  });
});

// ---------------------------------------------------------------------------
// Browse vs search + ranking
// ---------------------------------------------------------------------------

describe("RuntimeSelector browse, search and ranking", () => {
  const rankingModels = [
    model("gpt-plain", { name: "GPT Plain" }),
    model("gpt-featured", { name: "GPT Featured", featured: true }),
    model("gpt-fav", { name: "GPT Fav" }),
    model("gpt-hidden", { name: "GPT Hidden", curated: false }),
  ];

  it("Should keep All curated and reveal the full catalog on search or a provider rail", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: rankingModels,
    });

    await openSelector(user);

    // Browse: curated visible, non-curated hidden.
    expect(document.querySelector('[data-model="gpt-plain"]')).toBeInTheDocument();
    expect(document.querySelector('[data-model="gpt-hidden"]')).not.toBeInTheDocument();

    // Search: non-curated match now appears.
    fireEvent.change(screen.getByTestId("runtime-selector-search"), { target: { value: "gpt" } });
    await waitFor(() =>
      expect(document.querySelector('[data-model="gpt-hidden"]')).toBeInTheDocument()
    );

    fireEvent.change(screen.getByTestId("runtime-selector-search"), { target: { value: "" } });
    await user.click(document.querySelector('[data-rail="codex"]')!);
    expect(document.querySelector('[data-model="gpt-hidden"]')).toBeInTheDocument();
  });

  it.each(["opencode", "codex"])(
    "Should offer every %s model without a search when no rows are curated",
    async provider => {
      const user = userEvent.setup();
      const ids = ["openrouter/Acme/coding-default", "openai/next-model"];
      const { onChange } = renderSelector({
        value: { provider: "claude", model: "claude-model", reasoning_effort: "" },
        providers: [{ id: provider, name: provider }, claudeProvider],
        models: [
          ...ids.map(id => model(id, { provider, curated: false })),
          model("claude-model", { provider: "claude" }),
        ],
      });

      await openSelector(user);
      expect(optionOrder()).toEqual(["claude-model"]);
      await user.click(document.querySelector(`[data-rail="${provider}"]`)!);

      expect(screen.getByTestId("runtime-selector-search")).toHaveValue("");
      expect(optionOrder()).toEqual(provider === "opencode" ? [...ids].reverse() : ids);
      await user.click(row(ids[0]!));
      expect(onChange).toHaveBeenLastCalledWith({
        provider,
        model: ids[0],
        reasoning_effort: "",
      });
    }
  );

  it("Should order rows favorites first, then featured, then daemon order", async () => {
    window.localStorage.setItem(
      FAVORITES_STORAGE_KEY,
      JSON.stringify([runtimeModelKey("codex", "gpt-fav")])
    );
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: rankingModels,
    });

    await openSelector(user);
    // Drop the pinned "Recent & favorites" block so the provider group is the only listbox content.
    await user.click(document.querySelector('[data-rail="codex"]')!);

    await waitFor(() =>
      expect(optionOrder()).toEqual(["gpt-fav", "gpt-featured", "gpt-plain", "gpt-hidden"])
    );
  });

  it.each(["opencode", "codex", "claude", "agy"])(
    "Should apply provider/name ordering only to OpenCode, preserving %s ranking",
    async provider => {
      const ids = ["openrouter/model", "openai/a-model", "openai/z-model", "anthropic/model"];
      window.localStorage.setItem(
        FAVORITES_STORAGE_KEY,
        JSON.stringify([runtimeModelKey(provider, ids[0]!)])
      );
      const user = userEvent.setup();
      renderSelector({
        value: { provider, model: "", reasoning_effort: "" },
        providers: [{ id: provider, name: provider }],
        // Seeded out of rank order so a lost favorite/featured hoist cannot pass.
        models: [
          model(ids[2]!, { provider, name: "Model Beta" }),
          model(ids[0]!, { provider, name: "Model Alpha" }),
          model(ids[3]!, { provider, name: "Model Omega" }),
          model(ids[1]!, { provider, name: "Model Zeta", featured: true }),
        ],
      });

      await openSelector(user);
      await user.click(document.querySelector(`[data-rail="${provider}"]`)!);
      const expected = provider === "opencode" ? [ids[3], ids[2], ids[1], ids[0]] : ids;
      expect(optionOrder()).toEqual(expected);
      fireEvent.change(screen.getByTestId("runtime-selector-search"), {
        target: { value: "model" },
      });
      expect(optionOrder()).toEqual(expected);
      const providerLabel = within(row(ids[0]!)).queryByText("openrouter");
      if (provider === "opencode") expect(providerLabel).toBeVisible();
      else expect(providerLabel).toBeNull();
    }
  );
});

// ---------------------------------------------------------------------------
// Favorites + recents persistence
// ---------------------------------------------------------------------------

describe("RuntimeSelector favorites and recents persistence", () => {
  function readList(key: string): string[] {
    const raw = window.localStorage.getItem(key);
    return raw ? (JSON.parse(raw) as string[]) : [];
  }

  it("Should persist a favorite toggle from the row star without selecting the row (pointer)", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("gpt-a", { name: "GPT A" })],
    });

    await openSelector(user);
    const option = row("gpt-a");
    expect(option.querySelector("button, [role='button'], [tabindex='0']")).toBeNull();
    const star = option.querySelector<HTMLElement>("[data-favorite-indicator]");
    expect(star).not.toBeNull();
    expect(star).toHaveAttribute("aria-hidden", "true");
    // The star is a pointer-only affordance inside the option; clicking it
    // toggles the favorite and must NOT commit the row as a selection.
    await user.click(row("gpt-a").querySelector<HTMLElement>("[data-favorite-indicator]")!);

    expect(readList(FAVORITES_STORAGE_KEY)).toContain(runtimeModelKey("codex", "gpt-a"));
    expect(row("gpt-a")).toHaveAttribute("data-favorite", "true");
    expect(onChange).not.toHaveBeenCalled();
  });

  it("Should ignore star clicks on a disabled row and Alt+F with no highlight", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [
        model("gpt-disabled", {
          name: "GPT Disabled",
          disabled: true,
          disabled_reason: "Unavailable",
        }),
      ],
    });

    await openSelector(user);
    await user.click(row("gpt-disabled").querySelector<HTMLElement>("[data-favorite-indicator]")!);
    expect(readList(FAVORITES_STORAGE_KEY)).toEqual([]);
    expect(onChange).not.toHaveBeenCalled();

    fireEvent.keyDown(screen.getByTestId("runtime-selector-search"), {
      code: "KeyF",
      altKey: true,
    });
    expect(readList(FAVORITES_STORAGE_KEY)).toEqual([]);
  });

  it("Should favorite the highlighted option with the Alt+F keyboard action", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("gpt-a", { name: "GPT A" })],
    });

    await openSelector(user);
    const search = screen.getByTestId("runtime-selector-search");
    fireEvent.keyDown(search, { key: "ArrowDown" });
    await waitFor(() => expect(row("gpt-a")).toHaveAttribute("data-highlighted", "true"));
    expect(row("gpt-a")).not.toHaveAttribute("aria-keyshortcuts");
    expect(search).toHaveAttribute("aria-keyshortcuts", "Alt+F");
    // Alt+F (layout-independent code) — NOT Cmd/Ctrl-D (browser bookmark conflict).
    fireEvent.keyDown(search, { code: "KeyF", altKey: true });

    expect(readList(FAVORITES_STORAGE_KEY)).toContain(runtimeModelKey("codex", "gpt-a"));
  });

  it("Should keep the active (provider,model) target and live aria-activedescendant across favorite reorder", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("gpt-one", { name: "GPT One" }), model("gpt-two", { name: "GPT Two" })],
    });

    // Search (no pinned block) so each row renders once; highlight the SECOND row.
    await openSelector(user);
    const search = screen.getByTestId("runtime-selector-search");
    await user.type(search, "gpt");
    fireEvent.keyDown(search, { key: "ArrowDown" });
    fireEvent.keyDown(search, { key: "ArrowDown" });
    await waitFor(() => expect(row("gpt-two")).toHaveAttribute("data-highlighted", "true"));
    expect(optionOrder()).toEqual(["gpt-one", "gpt-two"]);

    // Favorite the active row: favorites rank first, so gpt-two moves to the top.
    fireEvent.keyDown(search, { code: "KeyF", altKey: true });
    await waitFor(() => expect(optionOrder()).toEqual(["gpt-two", "gpt-one"]));

    // The active target followed its (provider,model) identity to the new position,
    // and aria-activedescendant still points at gpt-two — not whatever row now sits
    // at the old index.
    expect(row("gpt-two")).toHaveAttribute("data-highlighted", "true");
    expect(row("gpt-one")).toHaveAttribute("data-highlighted", "false");
    expect(search).toHaveAttribute("aria-activedescendant", row("gpt-two").id);
  });

  it("Should keep pinned and grouped occurrences independently highlightable", async () => {
    const key = runtimeModelKey("codex", "gpt-a");
    window.localStorage.setItem(FAVORITES_STORAGE_KEY, JSON.stringify([key]));
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("gpt-a", { name: "GPT A" })],
    });

    await openSelector(user);
    const occurrences = document.querySelectorAll<HTMLElement>('[data-model="gpt-a"]');
    expect(occurrences).toHaveLength(2);

    await user.hover(occurrences[1]);
    await waitFor(() => expect(occurrences[1]).toHaveAttribute("data-highlighted", "true"));
    expect(occurrences[0]).toHaveAttribute("data-highlighted", "false");
    const search = screen.getByTestId("runtime-selector-search");
    expect(search).toHaveAttribute("aria-activedescendant", occurrences[1].id);

    // Unfavoriting the grouped occurrence collapses the pinned duplicate.
    await user.click(occurrences[1].querySelector<HTMLElement>("[data-favorite-indicator]")!);
    await waitFor(() =>
      expect(document.querySelectorAll<HTMLElement>('[data-model="gpt-a"]')).toHaveLength(1)
    );
    const remaining = document.querySelector<HTMLElement>('[data-model="gpt-a"]');
    expect(remaining).toHaveAttribute("data-highlighted", "true");
    expect(search).toHaveAttribute("aria-activedescendant", remaining?.id);
  });

  it("Should announce Favorited/Unfavorited through a polite status while focus stays in search", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("gpt-a", { name: "GPT A" })],
    });

    await openSelector(user);
    const search = screen.getByTestId("runtime-selector-search");
    fireEvent.keyDown(search, { key: "ArrowDown" });
    await waitFor(() => expect(row("gpt-a")).toHaveAttribute("data-highlighted", "true"));

    const announcer = screen.getByTestId("runtime-selector-announcer");
    expect(announcer).toHaveAttribute("aria-live", "polite");

    fireEvent.keyDown(search, { code: "KeyF", altKey: true });
    await waitFor(() => expect(announcer).toHaveTextContent("Favorited GPT A from Codex"));
    fireEvent.keyDown(search, { code: "KeyF", altKey: true });
    await waitFor(() => expect(announcer).toHaveTextContent("Unfavorited GPT A from Codex"));
  });

  it("Should preserve preferences when a selector surface has an empty catalog", async () => {
    const ghost = runtimeModelKey("codex", "ghost");
    window.localStorage.setItem(FAVORITES_STORAGE_KEY, JSON.stringify([ghost]));
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [],
    });
    await waitFor(() => {
      expect(runtimeFavoritesStore.getSnapshot().context.favorites).toEqual([ghost]);
    });
    expect(readList(FAVORITES_STORAGE_KEY)).toEqual([ghost]);
  });

  it("Should persist picked models to recents deduped and most-recent-first", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("gpt-a", { name: "GPT A" }), model("gpt-b", { name: "GPT B" })],
    });

    await openSelector(user);
    await user.click(row("gpt-a"));
    await user.click(row("gpt-b"));
    await user.click(row("gpt-a"));

    expect(readList(RECENTS_STORAGE_KEY)).toEqual([
      runtimeModelKey("codex", "gpt-a"),
      runtimeModelKey("codex", "gpt-b"),
    ]);
  });

  it("Should cap recents at the configured limit when a new model is picked", async () => {
    // Seed six recents that ARE current tuples (their models exist), so the strict
    // reconcile keeps them and the cap is exercised on valid entries.
    const seededIds = ["r1", "r2", "r3", "r4", "r5", "r6"];
    window.localStorage.setItem(
      RECENTS_STORAGE_KEY,
      JSON.stringify(seededIds.map(id => runtimeModelKey("codex", id)))
    );
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [...seededIds, "r7"].map(id => model(id, { name: id.toUpperCase() })),
    });

    await openSelector(user);
    await user.click(row("r7"));

    const recents = readList(RECENTS_STORAGE_KEY);
    expect(recents).toHaveLength(RECENTS_LIMIT);
    expect(recents[0]).toBe(runtimeModelKey("codex", "r7"));
    expect(recents).not.toContain(runtimeModelKey("codex", "r6"));
  });

  it("Should hide catalog-foreign favorites without deleting shared preferences", async () => {
    const validKey = runtimeModelKey("codex", "gpt-a");
    window.localStorage.setItem(
      FAVORITES_STORAGE_KEY,
      JSON.stringify([
        validKey, // exact current tuple → kept
        "gpt-a", // bare model id (no provider) → dropped
        "garbage-foreign-string", // foreign string → dropped
        runtimeModelKey("codex", "ghost"), // structurally valid but absent from catalog → dropped
      ])
    );
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("gpt-a", { name: "GPT A" })],
    });

    await openSelector(user);

    expect(readList(FAVORITES_STORAGE_KEY)).toEqual([
      validKey,
      "gpt-a",
      "garbage-foreign-string",
      runtimeModelKey("codex", "ghost"),
    ]);
    expect(row("gpt-a")).toHaveAttribute("data-favorite", "true");
    expect(document.querySelector('[data-model="ghost"]')).not.toBeInTheDocument();
  });

  it("Should project recents through the local catalog without deleting another provider's entry", async () => {
    const validKey = runtimeModelKey("codex", "gpt-a");
    window.localStorage.setItem(
      RECENTS_STORAGE_KEY,
      JSON.stringify([
        validKey, // codex/gpt-a exists → kept
        "gpt-a", // bare id → dropped
        runtimeModelKey("claude", "gpt-a"), // claude/gpt-a not in catalog → dropped (distinct key)
      ])
    );
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: [codexProvider, claudeProvider],
      models: [model("gpt-a", { provider: "codex", name: "GPT A" })],
    });

    await openSelector(user);

    expect(readList(RECENTS_STORAGE_KEY)).toEqual([
      validKey,
      "gpt-a",
      runtimeModelKey("claude", "gpt-a"),
    ]);
    expect(document.querySelectorAll('[data-model="gpt-a"]')).toHaveLength(2);
  });

  it("Should normalize duplicate storage and reject mutations outside the loaded catalog", async () => {
    const validKey = runtimeModelKey("codex", "gpt-a");
    const invalidKey = runtimeModelKey("codex", "ghost");
    window.localStorage.setItem(FAVORITES_STORAGE_KEY, JSON.stringify([validKey, validKey]));
    window.localStorage.setItem(RECENTS_STORAGE_KEY, JSON.stringify([validKey, validKey]));
    const validKeys = new Set([validKey]);
    const { result } = renderHook(() => useRuntimeFavorites(validKeys));

    await waitFor(() => expect(readList(FAVORITES_STORAGE_KEY)).toEqual([validKey]));
    await waitFor(() => expect(readList(RECENTS_STORAGE_KEY)).toEqual([validKey]));

    act(() => {
      result.current.toggleFavorite(invalidKey);
      result.current.pushRecent(invalidKey);
    });
    expect(readList(FAVORITES_STORAGE_KEY)).toEqual([validKey]);
    expect(readList(RECENTS_STORAGE_KEY)).toEqual([validKey]);
  });

  it("Should not rewrite unchanged favorites when only the valid-key set identity changes", async () => {
    const validKey = runtimeModelKey("codex", "gpt-a");
    window.localStorage.setItem(FAVORITES_STORAGE_KEY, JSON.stringify([validKey]));
    const writeSpy = vi.spyOn(Storage.prototype, "setItem");
    let validKeys = new Set([validKey]);
    const { rerender } = renderHook(() => useRuntimeFavorites(validKeys));

    await waitFor(() => expect(readList(FAVORITES_STORAGE_KEY)).toEqual([validKey]));
    writeSpy.mockClear();
    validKeys = new Set([validKey]);
    rerender();

    expect(writeSpy).not.toHaveBeenCalled();
  });

  it("Should reconcile cross-tab favorite storage updates through the shared store", async () => {
    const validKey = runtimeModelKey("codex", "gpt-a");
    const validKeys = new Set([validKey]);
    const { result } = renderHook(() => useRuntimeFavorites(validKeys));

    window.localStorage.setItem(FAVORITES_STORAGE_KEY, JSON.stringify([validKey]));
    act(() => {
      window.dispatchEvent(new StorageEvent("storage", { key: FAVORITES_STORAGE_KEY }));
    });

    await waitFor(() => expect(result.current.isFavorite(validKey)).toBe(true));
  });

  it("Should install one cross-tab listener until the shared store loses its last consumer", () => {
    const validKeys = new Set([runtimeModelKey("codex", "gpt-a")]);
    const addEventListener = vi.spyOn(window, "addEventListener");
    const removeEventListener = vi.spyOn(window, "removeEventListener");
    const first = renderHook(() => useRuntimeFavorites(validKeys));
    const second = renderHook(() => useRuntimeFavorites(validKeys));

    expect(
      addEventListener.mock.calls.filter(([eventName]) => eventName === "storage")
    ).toHaveLength(1);

    first.unmount();
    expect(
      removeEventListener.mock.calls.filter(([eventName]) => eventName === "storage")
    ).toHaveLength(0);

    second.unmount();
    expect(
      removeEventListener.mock.calls.filter(([eventName]) => eventName === "storage")
    ).toHaveLength(1);
  });

  it("Should render the pinned 'Recent & favorites' block under the all rail and a 'Favorites' block under the fav rail", async () => {
    window.localStorage.setItem(
      FAVORITES_STORAGE_KEY,
      JSON.stringify([runtimeModelKey("codex", "gpt-a")])
    );
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("gpt-a", { name: "GPT A" }), model("gpt-b", { name: "GPT B" })],
    });

    await openSelector(user);
    const list = screen.getByTestId("runtime-selector-list");
    expect(within(list).getByText("Recent & favorites")).toBeInTheDocument();

    await user.click(document.querySelector('[data-rail="fav"]')!);
    expect(within(list).getByText("Favorites")).toBeInTheDocument();
    expect(within(list).queryByText("Recent & favorites")).not.toBeInTheDocument();
    expect(document.querySelector('[data-model="gpt-a"]')).toBeInTheDocument();
  });
});

// ---------------------------------------------------------------------------
// Keyboard navigation + segment focus
// ---------------------------------------------------------------------------

describe("RuntimeSelector keyboard navigation", () => {
  const navModels = [
    model("nav-a", { name: "Nav A" }),
    model("nav-b", {
      name: "Nav B",
      disabled: true,
      disabled_reason: "Unavailable",
      availability: "unavailable",
    }),
    model("nav-c", { name: "Nav C" }),
  ];

  it("Should move the highlight with ArrowDown/ArrowUp, skipping disabled rows and wrapping", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: navModels,
    });

    await openSelector(user);
    const search = screen.getByTestId("runtime-selector-search");

    fireEvent.keyDown(search, { key: "ArrowDown" });
    await waitFor(() => expect(row("nav-a")).toHaveAttribute("data-highlighted", "true"));

    fireEvent.keyDown(search, { key: "ArrowDown" });
    await waitFor(() => expect(row("nav-c")).toHaveAttribute("data-highlighted", "true"));
    expect(row("nav-b")).toHaveAttribute("data-highlighted", "false");

    fireEvent.keyDown(search, { key: "ArrowDown" });
    await waitFor(() => expect(row("nav-a")).toHaveAttribute("data-highlighted", "true"));

    fireEvent.keyDown(search, { key: "ArrowUp" });
    await waitFor(() => expect(row("nav-c")).toHaveAttribute("data-highlighted", "true"));
  });

  it("Should select the highlighted row on Enter", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: navModels,
    });

    await openSelector(user);
    const search = screen.getByTestId("runtime-selector-search");
    fireEvent.keyDown(search, { key: "ArrowDown" });
    await waitFor(() => expect(row("nav-a")).toHaveAttribute("data-highlighted", "true"));
    fireEvent.keyDown(search, { key: "Enter" });

    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "nav-a",
      reasoning_effort: "",
    });
  });

  it("Should focus search on open, close on Escape, and restore focus to the trigger", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: navModels,
    });

    await openSelector(user);
    await waitFor(() => expect(screen.getByTestId("runtime-selector-search")).toHaveFocus());
    await user.keyboard("{Escape}");

    await waitFor(() =>
      expect(screen.queryByTestId("runtime-selector-popup")).not.toBeInTheDocument()
    );
    await waitFor(() => expect(screen.getByTestId("rt-trigger")).toHaveFocus());
  });
});

describe("RuntimeSelector listbox semantics", () => {
  it("Should expose loading and empty content as status rather than listbox options", async () => {
    const user = userEvent.setup();
    const loading = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [],
      props: { loading: true },
    });

    await openSelector(user);
    expect(screen.getByTestId("runtime-selector-list")).toHaveAttribute("role", "status");
    expect(screen.queryByRole("listbox", { name: "Models" })).not.toBeInTheDocument();
    expect(screen.getByTestId("runtime-selector-loading")).toBeInTheDocument();
    loading.unmount();

    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [],
    });
    await openSelector(user);
    expect(screen.getByTestId("runtime-selector-list")).toHaveAttribute("role", "status");
    expect(screen.queryByRole("listbox", { name: "Models" })).not.toBeInTheDocument();
    expect(screen.getByTestId("runtime-selector-empty")).toBeInTheDocument();
  });
});

// ---------------------------------------------------------------------------
// Compound provider·model identity (two providers sharing a model id)
// ---------------------------------------------------------------------------

/** Every rendered row of one Codex model: a pinned occurrence first, then its group row. */
function occurrencesOf(id: string): HTMLElement[] {
  return [...document.querySelectorAll<HTMLElement>(`[data-provider="codex"][data-model="${id}"]`)];
}

function rowFor(provider: string, id: string): HTMLElement {
  const el = document.querySelector<HTMLElement>(
    `[data-provider="${provider}"][data-model="${id}"]`
  );
  if (!el) throw new Error(`Missing row ${provider}/${id}`);
  return el;
}

function readStoredList(key: string): string[] {
  const raw = window.localStorage.getItem(key);
  return raw ? (JSON.parse(raw) as string[]) : [];
}

describe("RuntimeSelector compound provider·model identity", () => {
  const twoProviders = [codexProvider, claudeProvider];
  const sharedModels = [
    model("shared-model", { provider: "codex", name: "Shared on Codex", efforts: ["low", "high"] }),
    model("shared-model", {
      provider: "claude",
      name: "Shared on Claude",
      efforts: ["medium", "high"],
    }),
  ];

  it("Should emit the exact provider of the clicked row for a shared model id", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: twoProviders,
      models: sharedModels,
    });

    // Selection keeps the popup open (pick model, then tune reasoning), so both
    // provider rows are clickable within one open session.
    await openSelector(user);

    expect(rowFor("codex", "shared-model")).toBeInTheDocument();
    expect(rowFor("claude", "shared-model")).toBeInTheDocument();
    expect(document.querySelectorAll('[data-model="shared-model"]')).toHaveLength(2);
    await user.click(rowFor("claude", "shared-model"));
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "claude",
      model: "shared-model",
      reasoning_effort: "",
    });

    await user.click(rowFor("codex", "shared-model"));
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "codex",
      model: "shared-model",
      reasoning_effort: "",
    });
  });

  it("Should favorite only the active provider's row for a shared model id", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: twoProviders,
      models: sharedModels,
    });

    await openSelector(user);
    // The Claude row's own star targets exactly that (provider, model) tuple.
    await user.click(
      rowFor("claude", "shared-model").querySelector<HTMLElement>("[data-favorite-indicator]")!
    );

    const favorites = readStoredList(FAVORITES_STORAGE_KEY);
    expect(favorites).toContain(runtimeModelKey("claude", "shared-model"));
    expect(favorites).not.toContain(runtimeModelKey("codex", "shared-model"));
    // Compound identity: only the Claude row flips; the Codex row stays un-favorited.
    expect(rowFor("claude", "shared-model")).toHaveAttribute("data-favorite", "true");
    expect(rowFor("codex", "shared-model")).toHaveAttribute("data-favorite", "false");
  });
});

// ---------------------------------------------------------------------------
// Provider rail — local filter only, cross-provider favorites
// ---------------------------------------------------------------------------

describe("RuntimeSelector provider rail filtering", () => {
  const twoProviders = [codexProvider, claudeProvider];
  const railModels = [
    model("codex-a", { provider: "codex", name: "Codex A" }),
    model("claude-a", { provider: "claude", name: "Claude A" }),
  ];

  it("Should filter the list to a provider without emitting a value change", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "codex-a", reasoning_effort: "" },
      providers: twoProviders,
      models: railModels,
    });

    await openSelector(user);
    await user.click(document.querySelector('[data-rail="claude"]')!);

    await waitFor(() => expect(rowFor("claude", "claude-a")).toBeInTheDocument());
    expect(
      document.querySelector('[data-provider="codex"][data-model="codex-a"]')
    ).not.toBeInTheDocument();
    // Rail is a list filter: the controlled value never changes.
    expect(onChange).not.toHaveBeenCalled();
  });

  it("Should surface favorites from every provider under the Favorites rail", async () => {
    window.localStorage.setItem(
      FAVORITES_STORAGE_KEY,
      JSON.stringify([runtimeModelKey("codex", "codex-a"), runtimeModelKey("claude", "claude-a")])
    );
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: twoProviders,
      models: railModels,
    });

    await openSelector(user);
    await user.click(document.querySelector('[data-rail="fav"]')!);

    await waitFor(() => {
      expect(rowFor("codex", "codex-a")).toBeInTheDocument();
      expect(rowFor("claude", "claude-a")).toBeInTheDocument();
    });
  });

  it("Should be a radiogroup (not tabs) and move the filter with roving arrow-key navigation", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: twoProviders,
      models: railModels,
      props: { onOpenProviderSettings: vi.fn() },
    });

    await openSelector(user);
    // Truthful semantics: a local mutually-exclusive filter is a radiogroup, never
    // a tablist (the rail does not swap a tabpanel — it filters the list in place).
    const radiogroup = document.querySelector<HTMLElement>('[role="radiogroup"]')!;

    const settings = screen.getByTestId("runtime-selector-settings");
    expect(radiogroup.contains(settings)).toBe(false);
    expect(settings).not.toHaveAttribute("role", "radio");
    expect(radiogroup).toBeInTheDocument();
    expect(document.querySelector('[role="tablist"]')).toBeNull();
    expect(document.querySelector('[data-rail="all"]')).toHaveAttribute("role", "radio");
    expect(document.querySelector('[data-rail="all"]')).toHaveAttribute("aria-checked", "true");
    // The checked radio (All) is the only one in the Tab sequence (roving tabindex).
    expect(document.querySelector('[data-rail="all"]')).toHaveAttribute("tabindex", "0");
    expect(document.querySelector('[data-rail="claude"]')).toHaveAttribute("tabindex", "-1");

    fireEvent.keyDown(radiogroup, { key: "ArrowDown" });
    await waitFor(() =>
      expect(document.querySelector('[data-rail="fav"]')).toHaveAttribute("data-active", "true")
    );
  });

  it("Should jump the rail filter to the last provider on End and back to All on Home", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: twoProviders,
      models: railModels,
    });

    await openSelector(user);
    const radiogroup = document.querySelector<HTMLElement>('[role="radiogroup"]')!;

    fireEvent.keyDown(radiogroup, { key: "End" });
    await waitFor(() =>
      expect(document.querySelector('[data-rail="claude"]')).toHaveAttribute("data-active", "true")
    );
    expect(document.activeElement).toBe(document.querySelector('[data-rail="claude"]'));

    fireEvent.keyDown(radiogroup, { key: "Home" });
    await waitFor(() =>
      expect(document.querySelector('[data-rail="all"]')).toHaveAttribute("data-active", "true")
    );
    expect(document.activeElement).toBe(document.querySelector('[data-rail="all"]'));
  });

  it("Should page an overflowing chip rail from its pointer-only edge affordances", async () => {
    const user = userEvent.setup();
    const manyProviders = [
      ...twoProviders,
      ...Array.from({ length: 8 }, (_, index) => ({
        id: `overflow-${index}`,
        name: `Overflow provider ${index}`,
      })),
    ];
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: manyProviders,
      models: railModels,
    });

    await openSelector(user);
    const radiogroup = document.querySelector<HTMLElement>('[role="radiogroup"]')!;
    // jsdom has no layout: give the track a scrollable box and a spyable scrollBy.
    Object.defineProperty(radiogroup, "scrollWidth", { configurable: true, value: 600 });
    Object.defineProperty(radiogroup, "clientWidth", { configurable: true, value: 200 });
    const scrollBy = vi.fn();
    Object.defineProperty(radiogroup, "scrollBy", { configurable: true, value: scrollBy });
    fireEvent.scroll(radiogroup);

    const end = await waitFor(() => {
      const edge = document.querySelector<HTMLElement>('[data-rail-scroll="end"]');
      expect(edge).not.toBeNull();
      return edge!;
    });
    // At scroll origin only the end edge hides content.
    expect(document.querySelector('[data-rail-scroll="start"]')).toHaveAttribute(
      "data-visible",
      "false"
    );
    expect(end).toHaveAttribute("aria-hidden", "true");
    expect(end).toHaveAttribute("tabindex", "-1");

    await user.click(end);
    expect(scrollBy).toHaveBeenCalledTimes(1);
    const scrollOptions = scrollBy.mock.calls[0]?.[0] as ScrollToOptions | undefined;
    expect(scrollOptions?.left).toBeGreaterThan(0);
    expect(onChange).not.toHaveBeenCalled();

    radiogroup.scrollLeft = 200;
    fireEvent.scroll(radiogroup);
    await waitFor(() =>
      expect(document.querySelector('[data-rail-scroll="start"]')).toHaveAttribute(
        "data-visible",
        "true"
      )
    );
  });

  it("Should suppress rail radios while searching (not keyboard-activatable)", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      providers: twoProviders,
      models: railModels,
    });

    await openSelector(user);
    fireEvent.change(screen.getByTestId("runtime-selector-search"), { target: { value: "codex" } });

    await waitFor(() => expect(document.querySelector('[data-rail="codex"]')).toBeDisabled());
    expect(document.querySelector('[data-rail="all"]')).toBeDisabled();
  });
});

// ---------------------------------------------------------------------------
// Row chips + reasoning footer modes
// ---------------------------------------------------------------------------

describe("RuntimeSelector single-line row", () => {
  it("Should show the OpenCode model provider after its name without changing its selected ID", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "opencode", model: "", reasoning_effort: "" },
      providers: [{ id: "opencode", name: "OpenCode" }],
      models: [model("openrouter/acme/model", { provider: "opencode", name: "Acme Model" })],
    });

    await openSelector(user);
    const option = row("openrouter/acme/model");
    expect(within(option).getByText("openrouter")).toBeVisible();
    expect(option).toHaveAccessibleName(/^Acme Model\s*openrouter\s*from OpenCode$/);
    await user.click(option);
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "opencode",
      model: "openrouter/acme/model",
      reasoning_effort: "",
    });
  });

  it("Should keep OpenCode models without a provider prefix visible and selectable without a provider label", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "opencode", model: "", reasoning_effort: "" },
      providers: [{ id: "opencode", name: "OpenCode" }],
      models: ["plain-model", "/missing-provider", "   /blank-provider"].map(id =>
        model(id, { provider: "opencode", name: "Model" })
      ),
    });

    await openSelector(user);
    for (const option of screen.getAllByRole("option")) {
      expect(option).toHaveAccessibleName(/^Model\s*from OpenCode$/);
      expect(option).not.toHaveAttribute("aria-disabled", "true");
    }
    expect(screen.getAllByRole("option")).toHaveLength(3);
    await user.click(row("plain-model"));
    expect(onChange).toHaveBeenLastCalledWith({
      provider: "opencode",
      model: "plain-model",
      reasoning_effort: "",
    });
  });

  it.each([
    { provider: "opencode", id: null },
    { provider: "opencode", id: undefined },
    { provider: "opencode", id: "" },
    { provider: "opencode", id: " /model" },
    { provider: "opencode", id: "unqualified-model" },
    { provider: null, id: "openai/model" },
    { provider: "", id: "openai/model" },
  ])("Should omit unavailable provider text without throwing for $provider/$id", value => {
    expect(openCodeModelProvider(value)).toBe("");
  });

  it("Should render no metadata chips — the name is the only visible row text", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [
        model("rich", {
          name: "Rich",
          context_window: 1_050_000,
          cost_input: 5,
          cost_output: 30,
          cost_cache_read: 0.5,
          cost_cache_write: 8,
          cost_reasoning: 40,
          supports_tools: true,
          efforts: ["low", "medium", "high"],
        }),
      ],
    });

    await openSelector(user);
    const richRow = row("rich");
    // Even a metadata-rich model renders a single line: no context window,
    // no cost rates, no tools chip, no levels count.
    expect(richRow).not.toHaveTextContent("1.05M");
    expect(richRow).not.toHaveTextContent("$");
    expect(richRow).not.toHaveTextContent("tools");
    expect(richRow).not.toHaveTextContent("levels");
  });

  it("Should mark reasoning-capable rows with the brain indicator", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [
        model("leveled", { name: "Leveled", efforts: ["low", "high"] }),
        model("supp", { name: "Supported", supports_reasoning: true, efforts: [] }),
        model("plain", { name: "Plain", supports_reasoning: false, efforts: [] }),
      ],
    });

    await openSelector(user);
    // Both selectable-levels and supports-without-levels models carry the
    // indicator; a non-reasoning model does not.
    expect(row("leveled").querySelector("[data-reasoning-indicator]")).not.toBeNull();
    expect(row("supp").querySelector("[data-reasoning-indicator]")).not.toBeNull();
    expect(row("plain").querySelector("[data-reasoning-indicator]")).toBeNull();
  });
});

describe("RuntimeSelector reasoning footer modes", () => {
  async function footerFor(models: RuntimeModelOption[], value: RuntimeSelectorValue) {
    const user = userEvent.setup();
    renderSelector({ value, models });
    await openSelector(user);
    return screen.getByTestId("runtime-selector-reasoning");
  }

  it("Should prompt to pick a model when nothing is selected (no 'this model' claim)", async () => {
    const footer = await footerFor([model("a")], {
      provider: "codex",
      model: "",
      reasoning_effort: "",
    });
    expect(footer).toHaveAttribute("data-reasoning-mode", "no-model");
    expect(footer).toHaveTextContent("Select a model");
  });

  it("Should show the 'provider decides' note for supported-without-levels models", async () => {
    const footer = await footerFor([model("supp", { supports_reasoning: true, efforts: [] })], {
      provider: "codex",
      model: "supp",
      reasoning_effort: "",
    });
    expect(footer).toHaveAttribute("data-reasoning-mode", "supported-nolevels");
    expect(footer).toHaveTextContent("Reasoning is on");
  });

  it("Should identify unconfirmed capability without claiming the provider decides", async () => {
    const footer = await footerFor(
      [model("unknown", { supports_reasoning: true, reasoning_known: false, efforts: [] })],
      {
        provider: "codex",
        model: "unknown",
        reasoning_effort: "",
      }
    );
    expect(footer).toHaveAttribute("data-reasoning-mode", "unknown");
    expect(footer).toHaveTextContent("haven't been confirmed");
    expect(footer).not.toHaveTextContent("provider decides");
  });

  it("Should show the 'no reasoning effort' note for models without reasoning", async () => {
    const footer = await footerFor([model("plain", { supports_reasoning: false, efforts: [] })], {
      provider: "codex",
      model: "plain",
      reasoning_effort: "",
    });
    expect(footer).toHaveAttribute("data-reasoning-mode", "none");
    expect(footer).toHaveTextContent("No reasoning effort");
  });
});

// ---------------------------------------------------------------------------
// ACP speed request (PR #267)
// ---------------------------------------------------------------------------

describe("RuntimeSelector speed request", () => {
  const leveledModels = [
    model("leveled", {
      name: "Leveled",
      efforts: ["low", "medium", "high"],
      configurations: [
        { reasoning_effort: "low", fast: true },
        { reasoning_effort: "medium", fast: true },
        { reasoning_effort: "high", fast: true },
      ],
    }),
  ];

  it("Should render no speed switch when the surface does not wire onSpeedChange", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "leveled", reasoning_effort: "" },
      models: leveledModels,
    });

    await openSelector(user);
    expect(screen.queryByTestId("runtime-selector-speed")).not.toBeInTheDocument();
    expect(screen.queryByRole("switch")).not.toBeInTheDocument();
  });

  it("Should expose the wired speed switch as a checked switch named Fast and toggle the request", async () => {
    const user = userEvent.setup();
    const onSpeedChange = vi.fn();
    renderSelector({
      value: { provider: "codex", model: "leveled", reasoning_effort: "" },
      models: leveledModels,
      props: { speed: "normal", onSpeedChange },
    });

    expect(
      screen.getByTestId("rt-trigger").querySelector('[data-slot="runtime-selector-fast"]')
    ).toBeNull();

    await openSelector(user);
    const speedSwitch = screen.getByTestId("runtime-selector-speed");
    expect(speedSwitch).toHaveRole("switch");
    expect(speedSwitch).toHaveAccessibleName("Fast");
    expect(speedSwitch).toHaveAttribute("aria-checked", "false");

    await user.click(speedSwitch);
    expect(onSpeedChange).toHaveBeenLastCalledWith("fast");
  });

  it("Should report fast as checked and emit normal on the next toggle", async () => {
    const user = userEvent.setup();
    const onSpeedChange = vi.fn();
    renderSelector({
      value: { provider: "codex", model: "leveled", reasoning_effort: "" },
      models: leveledModels,
      props: { speed: "fast", onSpeedChange },
    });

    const trigger = screen.getByTestId("rt-trigger");
    expect(trigger.querySelector('[data-slot="runtime-selector-fast"]')).not.toBeNull();
    expect(trigger).toHaveAccessibleName(
      "Runtime: Codex / Leveled, reasoning provider default, fast speed requested"
    );

    await openSelector(user);
    const speedSwitch = screen.getByTestId("runtime-selector-speed");
    expect(speedSwitch).toHaveAttribute("aria-checked", "true");

    await user.click(speedSwitch);
    expect(onSpeedChange).toHaveBeenLastCalledWith("normal");
  });

  it("Should disable Fast when the selected model has no public fast configuration", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "standard", reasoning_effort: "" },
      models: [
        model("standard", {
          efforts: ["low"],
          configurations: [{ reasoning_effort: "low", fast: false }],
        }),
      ],
      props: { speed: "normal", onSpeedChange: vi.fn() },
    });

    await openSelector(user);
    expect(screen.getByTestId("runtime-selector-speed")).toBeDisabled();
  });

  it("Should render the speed switch beside every reasoning footer mode when wired", async () => {
    const user = userEvent.setup();
    const withSwitch = renderSelector({
      value: { provider: "codex", model: "plain", reasoning_effort: "" },
      models: [model("plain", { name: "Plain", supports_reasoning: false, efforts: [] })],
      props: { speed: "normal", onSpeedChange: vi.fn() },
    });

    await openSelector(user);
    const footer = screen.getByTestId("runtime-selector-reasoning");
    expect(footer).toHaveAttribute("data-reasoning-mode", "none");
    expect(within(footer).getByTestId("runtime-selector-speed")).toBeInTheDocument();
    withSwitch.unmount();
  });

  it("Should keep the trigger bolt off when the surface is unwired", () => {
    // An unwired surface must never show speed state, even if a stale `speed`
    // prop leaks in without its handler.
    renderSelector({
      value: { provider: "codex", model: "leveled", reasoning_effort: "" },
      models: leveledModels,
      props: { speed: "fast" },
    });
    expect(
      screen.getByTestId("rt-trigger").querySelector('[data-slot="runtime-selector-fast"]')
    ).toBeNull();
  });
});

// ---------------------------------------------------------------------------
// Reasoning strip label identity — per-instance ARIA ids
// ---------------------------------------------------------------------------

describe("RuntimeSelector reasoning slider label identity", () => {
  it("Should give each mounted reasoning slider a unique, locally-wired label id", () => {
    const reasoning = resolveReasoningState(
      model("leveled", { efforts: ["low", "high"], reasoning_source: "catalog" })
    );
    render(
      <UIProvider reducedMotion="never" skipAnimations>
        <SelectorFooter reasoning={reasoning} value="" modelName="Leveled" onSelect={() => {}} />
        <SelectorFooter reasoning={reasoning} value="" modelName="Leveled" onSelect={() => {}} />
      </UIProvider>
    );

    const labelledby = screen
      .getAllByRole("slider")
      .map(slider => slider.getAttribute("aria-labelledby"));
    expect(labelledby).toHaveLength(2);
    // Distinct per-instance ids (no shared fixed id colliding across mounts).
    expect(labelledby[0]).toBeTruthy();
    expect(labelledby[0]).not.toBe(labelledby[1]);
    // Each slider points at a label that exists locally in the document.
    for (const id of labelledby) {
      expect(document.getElementById(id ?? "")).toBeInTheDocument();
    }
  });
});

// ---------------------------------------------------------------------------
// No global shortcut — the selector opens only through its trigger
// ---------------------------------------------------------------------------

describe("RuntimeSelector shortcut removal", () => {
  it("Should not open on ⌘J from the composer scope — the trigger is the only opener", () => {
    function Instance({ testId }: { testId: string }) {
      const [value, setValue] = useState<RuntimeSelectorValue>({
        provider: "codex",
        model: "",
        reasoning_effort: "",
      });
      return (
        <RuntimeSelector
          value={value}
          onChange={setValue}
          providers={[codexProvider]}
          models={[]}
          triggerTestId={testId}
        />
      );
    }
    render(
      <UIProvider reducedMotion="never" skipAnimations>
        <form>
          <input aria-label="Prompt" data-testid="composer-input" />
          <Instance testId="rt-a" />
        </form>
      </UIProvider>
    );

    const composerInput = screen.getByTestId("composer-input");
    composerInput.focus();
    fireEvent.keyDown(composerInput, { key: "j", metaKey: true });
    expect(screen.queryAllByTestId("runtime-selector-popup")).toHaveLength(0);
    expect(screen.getByTestId("rt-a")).toHaveAttribute("data-open", "false");
  });
});

// ---------------------------------------------------------------------------
// Home/End highlight + Provider Settings order
// ---------------------------------------------------------------------------

describe("RuntimeSelector list keyboard edges", () => {
  it("Should jump the highlight to the last row on End and the first row on Home", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("edge-a"), model("edge-b"), model("edge-c")],
    });

    await openSelector(user);
    const search = screen.getByTestId("runtime-selector-search");

    fireEvent.keyDown(search, { key: "End" });
    await waitFor(() => expect(row("edge-c")).toHaveAttribute("data-highlighted", "true"));

    fireEvent.keyDown(search, { key: "Home" });
    await waitFor(() => expect(row("edge-a")).toHaveAttribute("data-highlighted", "true"));
  });
});

describe("RuntimeSelector provider settings action order", () => {
  it("Should close the popup then invoke onOpenProviderSettings when the gear is clicked", async () => {
    const user = userEvent.setup();
    const onOpenProviderSettings = vi.fn();
    renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("gpt-a", { name: "GPT A" })],
      props: { onOpenProviderSettings },
    });

    await openSelector(user);
    await user.click(screen.getByTestId("runtime-selector-settings"));

    expect(onOpenProviderSettings).toHaveBeenCalledTimes(1);
    await waitFor(() =>
      expect(screen.queryByTestId("runtime-selector-popup")).not.toBeInTheDocument()
    );
  });
});

// ---------------------------------------------------------------------------
// Intensity meter
// ---------------------------------------------------------------------------

describe("IntensityMeter + reasoningEffortPosition", () => {
  it("Should map each canonical effort to its 1-based position", () => {
    expect(REASONING_EFFORT_ORDER.map(reasoningEffortPosition)).toEqual([1, 2, 3, 4, 5, 6, 7, 8]);
    expect(reasoningEffortPosition("")).toBe(0);
    expect(reasoningEffortPosition("nonsense")).toBe(0);
  });

  it("Should mark exactly the requested number of bars as filled for each canonical position", () => {
    for (let position = 0; position <= 7; position += 1) {
      const { container, unmount } = render(<IntensityMeter position={position} />);
      const meter = container.querySelector('[data-slot="intensity-meter"]');
      const bars = Array.from(meter?.children ?? []);
      expect(bars).toHaveLength(7);
      expect(meter).toHaveAttribute("data-position", String(position));
      expect(bars.filter(bar => bar.getAttribute("data-fill") === "on")).toHaveLength(position);
      unmount();
    }
  });

  it("Should mark every bar hollow with zero filled when hollow", () => {
    const { container } = render(<IntensityMeter position={5} hollow />);
    const meter = container.querySelector('[data-slot="intensity-meter"]');
    const bars = Array.from(meter?.children ?? []);
    expect(meter).toHaveAttribute("data-hollow", "true");
    expect(meter).toHaveAttribute("data-position", "0");
    expect(bars.filter(bar => bar.getAttribute("data-fill") === "on")).toHaveLength(0);
    expect(bars.every(bar => bar.getAttribute("data-fill") === "hollow")).toBe(true);
  });
});

describe("RuntimeSelector composer variant", () => {
  const composerValue: RuntimeSelectorValue = {
    provider: "codex",
    model: "gpt-a",
    reasoning_effort: "high",
  };
  const composerModels = [model("gpt-a", { efforts: ["low", "medium", "high"] })];

  it("Should open and close the popup exactly like the default variant", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: composerValue,
      models: composerModels,
      props: { variant: "composer" },
    });

    const trigger = screen.getByTestId("rt-trigger");

    expect(trigger).toHaveTextContent("gpt-a");
    expect(trigger).toHaveAccessibleName(/Codex \/ gpt-a, reasoning High/);
    expect(trigger).toHaveAttribute("aria-expanded", "false");

    await openSelector(user);
    expect(trigger).toHaveAttribute("aria-expanded", "true");

    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByTestId("runtime-selector-popup")).toBeNull());
    expect(trigger).toHaveFocus();
  });

  it("Should still commit a model selection through onChange", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "codex", model: "", reasoning_effort: "" },
      models: [model("gpt-a"), model("gpt-b")],
      props: { variant: "composer" },
    });

    await openSelector(user);
    await user.click(row("gpt-b"));
    expect(onChange).toHaveBeenCalledWith(expect.objectContaining({ model: "gpt-b" }));
  });
});

// Invariant: model list problems stay attributed behind the header warning mark (issue #827),
// nested inside the selector, while healthy models stay selectable.
// Owner: RuntimeSelector presentation; canonical suite: runtime-selector.test.tsx.
describe("model list issues", () => {
  const cursorProvider: RuntimeProviderOption = { id: "cursor", name: "Cursor" };
  const issueProps: Partial<RuntimeSelectorProps> = {
    onRefreshCatalog: vi.fn(),
    providerCatalogIssues: {
      cursor: "Sign in to update the model list.",
      claude: "Could not update the model list. Try refreshing again.",
    },
  };

  function renderWithIssues(props: Partial<RuntimeSelectorProps> = issueProps) {
    return renderSelector({
      value: { provider: "codex", model: "gpt-test", reasoning_effort: "" },
      providers: [codexProvider, claudeProvider, cursorProvider],
      models: [
        model("gpt-test"),
        model("claude-test", { provider: "claude" }),
        model("cursor-test", { provider: "cursor" }),
      ],
      props,
    });
  }

  function issuesMark(): HTMLElement {
    return screen.getByRole("button", { name: "Model list issues" });
  }

  it("Should render no mark and no inline guidance while the catalog is healthy", async () => {
    const user = userEvent.setup();
    renderWithIssues({ onRefreshCatalog: vi.fn() });

    await openSelector(user);
    expect(screen.queryByRole("button", { name: "Model list issues" })).toBeNull();
    expect(screen.getByTestId("runtime-selector-refresh")).toBeInTheDocument();
  });

  it("Should place the mark before refresh and list every issue behind it, never inline", async () => {
    const user = userEvent.setup();
    const { onChange } = renderWithIssues({
      ...issueProps,
      catalogStatus: "Model catalog may be out of date.",
    });

    const popup = await openSelector(user);
    expect(within(popup).queryByText(/Sign in to update the model list/)).toBeNull();
    expect(within(popup).queryByText(/Model catalog may be out of date/)).toBeNull();
    const mark = issuesMark();
    expect(mark.compareDocumentPosition(screen.getByTestId("runtime-selector-refresh"))).toBe(
      Node.DOCUMENT_POSITION_FOLLOWING
    );

    // A provider rail does not narrow the list: the mark reports the whole catalog.
    await user.click(within(popup).getByRole("radio", { name: "Codex" }));
    await user.click(mark);
    const issues = await screen.findByTestId("runtime-selector-catalog-issues-popup");
    expect(issues).toHaveAccessibleName("Model list issues");
    expect(
      within(issues)
        .getAllByRole("listitem")
        .map(item => item.textContent)
    ).toEqual([
      "Model catalog may be out of date.",
      "ClaudeCould not update the model list. Try refreshing again.",
      "CursorSign in to update the model list.",
    ]);

    await user.click(mark);
    await waitFor(() =>
      expect(screen.queryByTestId("runtime-selector-catalog-issues-popup")).toBeNull()
    );
    await user.click(row("gpt-test"));
    expect(onChange).toHaveBeenCalledWith(
      expect.objectContaining({ provider: "codex", model: "gpt-test" })
    );
  });

  it("Should ignore issues for providers the selector does not list", async () => {
    const user = userEvent.setup();
    renderWithIssues({ providerCatalogIssues: { gone: "Sign in to update the model list." } });

    await openSelector(user);
    expect(screen.queryByRole("button", { name: "Model list issues" })).toBeNull();
  });

  it("Should close only the issues popover on Escape and return focus to the mark", async () => {
    const user = userEvent.setup();
    renderWithIssues();

    await openSelector(user);
    await user.click(issuesMark());
    await screen.findByTestId("runtime-selector-catalog-issues-popup");

    await user.keyboard("{Escape}");
    await waitFor(() =>
      expect(screen.queryByTestId("runtime-selector-catalog-issues-popup")).toBeNull()
    );
    expect(screen.getByTestId("runtime-selector-popup")).toBeInTheDocument();
    await waitFor(() => expect(issuesMark()).toHaveFocus());

    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByTestId("runtime-selector-popup")).toBeNull());
    await waitFor(() => expect(screen.getByTestId("rt-trigger")).toHaveFocus());
  });

  it("Should close only the issues popover on a press elsewhere in the selector", async () => {
    const user = userEvent.setup();
    renderWithIssues();

    await openSelector(user);
    await user.click(issuesMark());
    await screen.findByTestId("runtime-selector-catalog-issues-popup");

    await user.click(screen.getByTestId("runtime-selector-search"));
    await waitFor(() =>
      expect(screen.queryByTestId("runtime-selector-catalog-issues-popup")).toBeNull()
    );
    expect(screen.getByTestId("runtime-selector-popup")).toBeInTheDocument();
    await user.keyboard("cursor");
    expect(screen.getByTestId("runtime-selector-search")).toHaveValue("cursor");
  });

  it("Should keep the selector open while the issues popover takes a press inside it", async () => {
    const user = userEvent.setup();
    renderWithIssues();

    await openSelector(user);
    await user.click(issuesMark());
    const issues = await screen.findByTestId("runtime-selector-catalog-issues-popup");

    await user.click(within(issues).getByText("Cursor"));
    expect(screen.getByTestId("runtime-selector-popup")).toBeInTheDocument();
    expect(screen.getByTestId("runtime-selector-catalog-issues-popup")).toBeInTheDocument();
  });
});

// ---------------------------------------------------------------------------
// Providers turned off in Settings (UT-027, UT-030, UT-040)
// ---------------------------------------------------------------------------

// Invariant: a selector lists only enabled providers, except the provider its current value pins,
// which stays listed and marked "Disabled" so the saved choice is never rewritten.
describe("RuntimeSelector disabled providers", () => {
  const disabledClaude: RuntimeProviderOption = { ...claudeProvider, disabled: true };

  function selector(providers: RuntimeProviderOption[], value: RuntimeSelectorValue) {
    return (
      <UIProvider reducedMotion="never" skipAnimations>
        <TooltipProvider delay={0}>
          <RuntimeSelector
            value={value}
            onChange={vi.fn()}
            providers={providers}
            models={[model("gpt-a")]}
            triggerTestId="rt-trigger"
          />
        </TooltipProvider>
      </UIProvider>
    );
  }

  it("Should drop a disabled provider from the rail (UT-027)", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "codex", model: "gpt-a", reasoning_effort: "" },
      providers: [codexProvider, disabledClaude],
      models: [model("gpt-a")],
    });

    const popup = await openSelector(user);
    expect(within(popup).getByRole("radio", { name: "Codex" })).toBeInTheDocument();
    expect(within(popup).queryByRole("radio", { name: /Claude/ })).toBeNull();
    expect(
      screen.getByTestId("rt-trigger").querySelector("[data-slot='runtime-selector-disabled']")
    ).toBeNull();
  });

  it("Should keep a pinned disabled provider, marked Disabled (UT-030)", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "claude", model: "claude-a", reasoning_effort: "" },
      providers: [codexProvider, disabledClaude],
      models: [model("gpt-a")],
    });

    const trigger = screen.getByTestId("rt-trigger");
    expect(within(trigger).getByText("Disabled")).toBeInTheDocument();
    expect(trigger).toHaveAccessibleName(/provider disabled/);
    const popup = await openSelector(user);
    expect(within(popup).getByRole("radio", { name: "Claude · disabled" })).toBeInTheDocument();
  });

  it("Should never offer a disabled provider's cached models in browse, favorites or search", async () => {
    const user = userEvent.setup();
    window.localStorage.setItem(
      FAVORITES_STORAGE_KEY,
      JSON.stringify([runtimeModelKey("claude", "claude-b")])
    );
    const claudeModel = model("claude-b", { provider: "claude", name: "Claude B" });
    renderSelector({
      value: { provider: "codex", model: "gpt-a", reasoning_effort: "" },
      providers: [codexProvider, disabledClaude],
      models: [model("gpt-a"), claudeModel],
    });

    await openSelector(user);
    const claudeRows = () => document.querySelectorAll("[data-provider='claude'][data-model]");
    expect(claudeRows()).toHaveLength(0);
    await user.keyboard("claude");
    expect(claudeRows()).toHaveLength(0);
  });

  it("Should keep only the pinned model of a retained disabled provider", async () => {
    const user = userEvent.setup();
    renderSelector({
      value: { provider: "claude", model: "claude-a", reasoning_effort: "" },
      providers: [codexProvider, disabledClaude],
      models: [
        model("gpt-a"),
        model("claude-a", { provider: "claude", name: "Claude A" }),
        model("claude-b", { provider: "claude", name: "Claude B" }),
      ],
    });

    await openSelector(user);
    await user.keyboard("claude");
    expect(rowFor("claude", "claude-a")).toBeInTheDocument();
    expect(document.querySelector("[data-provider='claude'][data-model='claude-b']")).toBeNull();
  });

  it("Should keep the pinned model of a disabled provider unselectable by pointer and keyboard", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "claude", model: "claude-a", reasoning_effort: "" },
      providers: [codexProvider, disabledClaude],
      models: [model("gpt-a"), model("claude-a", { provider: "claude", name: "Claude A" })],
    });

    await openSelector(user);
    fireEvent.change(screen.getByTestId("runtime-selector-search"), {
      target: { value: "Claude A" },
    });
    await user.click(rowFor("claude", "claude-a"));
    const search = screen.getByTestId("runtime-selector-search");
    fireEvent.keyDown(search, { key: "ArrowDown" });
    fireEvent.keyDown(search, { key: "Enter" });

    expect(onChange).not.toHaveBeenCalled();
    expect(within(screen.getByTestId("rt-trigger")).getByText("Disabled")).toBeInTheDocument();
  });

  it("Should not offer a custom model id for a pinned disabled provider", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "claude", model: "claude-a", reasoning_effort: "" },
      providers: [codexProvider, disabledClaude],
      models: [model("gpt-a")],
    });

    await openSelector(user);
    const search = screen.getByTestId("runtime-selector-search");
    fireEvent.change(search, { target: { value: "claude-unknown" } });
    fireEvent.keyDown(search, { key: "Enter" });

    expect(screen.queryByTestId("runtime-selector-custom")).toBeNull();
    expect(onChange).not.toHaveBeenCalled();
  });

  it("Should reject an exact provider entry that names a disabled provider", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "claude", model: "claude-a", reasoning_effort: "" },
      providers: [codexProvider, disabledClaude],
      models: [model("gpt-a")],
      props: { allowCustomProvider: true },
    });

    await openSelector(user);
    await user.click(screen.getByTestId("runtime-selector-custom"));
    const exactInput = screen.getByRole("textbox", { name: "Use this exact provider name" });
    await user.type(exactInput, "claude/claude-b");
    fireEvent.keyDown(exactInput, { key: "Enter" });

    expect(onChange).not.toHaveBeenCalled();
  });

  it("Should reject an exact entry naming a disabled provider that is not current", async () => {
    const user = userEvent.setup();
    const { onChange } = renderSelector({
      value: { provider: "", model: "", reasoning_effort: "" },
      providers: [codexProvider, disabledClaude],
      models: [model("gpt-a")],
      props: { allowCustomProvider: true },
    });

    await openSelector(user);
    await user.click(screen.getByTestId("runtime-selector-custom"));
    const exactInput = screen.getByRole("textbox", { name: "Use this exact provider name" });
    await user.type(exactInput, "claude/claude-b");
    fireEvent.keyDown(exactInput, { key: "Enter" });

    expect(onChange).not.toHaveBeenCalled();
  });

  it("Should drop a provider disabled while the selector stays mounted (UT-040)", async () => {
    const user = userEvent.setup();
    const value = { provider: "codex", model: "gpt-a", reasoning_effort: "" as const };
    const { rerender } = render(selector([codexProvider, claudeProvider], value));
    let popup = await openSelector(user);
    expect(within(popup).getByRole("radio", { name: "Claude" })).toBeInTheDocument();
    await user.keyboard("{Escape}");
    await waitFor(() => expect(screen.queryByTestId("runtime-selector-popup")).toBeNull());

    rerender(selector([codexProvider, disabledClaude], value));
    popup = await openSelector(user);
    expect(within(popup).queryByRole("radio", { name: /Claude/ })).toBeNull();
  });
});

// The session list's Model filter reuses the picker as a multi-select: values are
// `provider/model` for one model and `provider/*` for any model of a provider.
describe("RuntimeModelFilter multi-select", () => {
  const providers = [codexProvider, claudeProvider];
  const models = [
    model("codex-a", { provider: "codex", name: "Codex A" }),
    model("claude-a", { provider: "claude", name: "Claude A" }),
  ];

  function renderFilter(initial: string[], listed: RuntimeModelOption[] = models) {
    const onChange = vi.fn<(next: string[]) => void>();
    function Harness() {
      const [values, setValues] = useState<string[]>(initial);
      return (
        <UIProvider reducedMotion="never" skipAnimations>
          <TooltipProvider delay={0}>
            <RuntimeModelFilter
              models={listed}
              onChange={next => {
                onChange(next);
                setValues(next);
              }}
              providers={providers}
              values={values}
            />
          </TooltipProvider>
        </UIProvider>
      );
    }
    render(<Harness />);
    return { onChange };
  }

  it("Should add and remove models, and offer Any <provider> model on a provider chip", async () => {
    const user = userEvent.setup();
    const { onChange } = renderFilter(["codex/*"]);
    const filter = screen.getByTestId("runtime-model-filter");
    expect(filter).toHaveTextContent("1 selected");

    await user.click(rowFor("claude", "claude-a"));
    expect(onChange).toHaveBeenLastCalledWith(["codex/*", "claude/claude-a"]);
    expect(rowFor("claude", "claude-a")).toHaveAttribute("aria-selected", "true");

    await user.click(document.querySelector('[data-rail="claude"]')!);
    const any = await screen.findByTestId("runtime-model-filter-any");
    expect(any).toHaveTextContent("Any Claude model");
    expect(any).toHaveAttribute("aria-checked", "false");
    await user.click(any);
    expect(onChange).toHaveBeenLastCalledWith(["codex/*", "claude/claude-a", "claude/*"]);

    await user.click(rowFor("claude", "claude-a"));
    expect(onChange).toHaveBeenLastCalledWith(["codex/*", "claude/*"]);
    await user.click(within(filter).getByRole("button", { name: "Clear" }));
    expect(onChange).toHaveBeenLastCalledWith([]);
  });

  // The filter reads history: a model the computer cannot run now still names past sessions, so
  // a pointer picks it as Enter does. Several rows can be chosen, and the listbox says so.
  it("Should keep a model the computer cannot run selectable in a multi-select listbox", async () => {
    const user = userEvent.setup();
    const locked = model("codex-locked", {
      name: "Codex locked",
      disabled: true,
      disabled_reason: "Sign in",
    });
    const { onChange } = renderFilter([], [...models, locked]);

    expect(screen.getByRole("listbox", { name: "Models" })).toHaveAttribute(
      "aria-multiselectable",
      "true"
    );
    await user.click(rowFor("codex", "codex-locked"));
    expect(onChange).toHaveBeenLastCalledWith(["codex/codex-locked"]);
  });

  // A pick pins its row on top and shifts every index: the highlight stays on the row it was on,
  // so a second Enter removes the same model instead of picking its neighbor.
  it("Should keep the highlighted model when a pick pins it", async () => {
    const keyed = [
      model("alpha", { name: "Alpha" }),
      model("beta", { name: "Beta" }),
      model("gamma", { name: "Gamma" }),
    ];
    const { onChange } = renderFilter([], keyed);
    const search = screen.getByTestId("runtime-selector-search");

    fireEvent.keyDown(search, { key: "ArrowDown" });
    fireEvent.keyDown(search, { key: "ArrowDown" });
    await waitFor(() =>
      expect(rowFor("codex", "beta")).toHaveAttribute("data-highlighted", "true")
    );
    fireEvent.keyDown(search, { key: "Enter" });
    expect(onChange).toHaveBeenLastCalledWith(["codex/beta"]);
    // Beta now shows pinned on top and in its group; the group row keeps the highlight.
    await waitFor(() => expect(occurrencesOf("beta")).toHaveLength(2));
    const [pinned, grouped] = occurrencesOf("beta");
    expect(grouped).toHaveAttribute("data-highlighted", "true");
    expect(pinned).toHaveAttribute("data-highlighted", "false");
    fireEvent.keyDown(search, { key: "Enter" });
    expect(onChange).toHaveBeenLastCalledWith([]);
  });

  // A selected model shows twice, pinned on top and in its group: the arrows step through each
  // row once, so every group row stays reachable.
  it("Should step from a pinned selected row through every group row", async () => {
    const keyed = [
      model("alpha", { name: "Alpha" }),
      model("beta", { name: "Beta" }),
      model("gamma", { name: "Gamma" }),
    ];
    renderFilter(["codex/alpha"], keyed);
    const search = screen.getByTestId("runtime-selector-search");
    const [pinnedAlpha, groupAlpha] = occurrencesOf("alpha");
    const order = [pinnedAlpha!, groupAlpha!, rowFor("codex", "beta"), rowFor("codex", "gamma")];

    for (const expected of [...order, order[0]!]) {
      fireEvent.keyDown(search, { key: "ArrowDown" });
      await waitFor(() => expect(expected).toHaveAttribute("data-highlighted", "true"));
      for (const other of order) {
        if (other !== expected) expect(other).toHaveAttribute("data-highlighted", "false");
      }
    }
  });

  // From no highlight, ArrowUp reaches the last row, as ArrowDown reaches the first.
  it("Should highlight the last model on the first ArrowUp", async () => {
    const keyed = [
      model("alpha", { name: "Alpha" }),
      model("beta", { name: "Beta" }),
      model("gamma", { name: "Gamma" }),
    ];
    const { onChange } = renderFilter([], keyed);
    const search = screen.getByTestId("runtime-selector-search");

    fireEvent.keyDown(search, { key: "ArrowUp" });
    await waitFor(() =>
      expect(rowFor("codex", "gamma")).toHaveAttribute("data-highlighted", "true")
    );
    fireEvent.keyDown(search, { key: "Enter" });
    expect(onChange).toHaveBeenLastCalledWith(["codex/gamma"]);
  });

  it("Should label every value, a stored one the catalog no longer lists included", () => {
    const options = runtimeModelFilterOptions(providers, models, ["codex/retired", "gone/*"]);
    expect(options.map(option => [option.value, option.label])).toEqual([
      ["codex/*", "Any Codex model"],
      ["claude/*", "Any Claude model"],
      ["codex/codex-a", "Codex A"],
      ["claude/claude-a", "Claude A"],
      ["codex/retired", "retired"],
      ["gone/*", "Any gone model"],
    ]);
  });
});
