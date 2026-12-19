import * as m from "@compozy/i18n/messages/settings_layout";
import { useLocale } from "@compozy/i18n/react";
import type { ComponentType, Dispatch, SetStateAction } from "react";

import { HelpTip, PillGroup, Switch, cn } from "@compozy/ui";

import { SettingRow } from "../setting-row";
import {
  DiagramClickAndKeys,
  DiagramCrossfade,
  DiagramOneAtATime,
  DiagramInstant,
  DiagramKeysOnly,
  DiagramRefuse,
  DiagramSlide,
  DiagramSplitBesideFocus,
  DiagramTabInFocus,
} from "./window-manager-behavior-diagrams";
import type { WindowManagerConfig, WindowManagerDragModifier } from "@/systems/os";

type ConfigDraft = Dispatch<SetStateAction<WindowManagerConfig>>;

interface PickOption<TValue extends string> {
  value: TValue;
  label: string;
  diagram: ComponentType;
}

interface PickRow<TKey extends keyof WindowManagerConfig> {
  key: TKey;
  label: string;
  description: string;
  options: ReadonlyArray<PickOption<Extract<WindowManagerConfig[TKey], string>>>;
}

const NEW_WINDOW: PickRow<"newWindowPolicy"> = {
  key: "newWindowPolicy",
  get label() {
    return m.settings_layout_new_windows();
  },
  get description() {
    return m.settings_layout_where_a_window_lands_when_it_opens_without();
  },
  options: [
    {
      value: "tab",
      get label() {
        return m.settings_layout_new_tab();
      },
      diagram: DiagramTabInFocus,
    },
    {
      value: "beside_focus",
      get label() {
        return m.settings_layout_split_beside_focus();
      },
      diagram: DiagramSplitBesideFocus,
    },
  ],
};

const SMALL_VIEWPORT: PickRow<"smallViewportPolicy"> = {
  key: "smallViewportPolicy",
  get label() {
    return m.settings_layout_not_enough_room();
  },
  get description() {
    return m.settings_layout_when_the_screen_can_no_longer_hold_every();
  },
  options: [
    {
      value: "stack",
      get label() {
        return m.settings_layout_one_window_at_a_time();
      },
      diagram: DiagramOneAtATime,
    },
    {
      value: "reject",
      get label() {
        return m.settings_layout_refuse_the_layout();
      },
      diagram: DiagramRefuse,
    },
  ],
};

const FOCUS: PickRow<"focusPolicy"> = {
  key: "focusPolicy",
  get label() {
    return m.settings_layout_taking_focus();
  },
  get description() {
    return m.settings_layout_whether_a_click_can_move_focus_or_only();
  },
  options: [
    {
      value: "click_directional",
      get label() {
        return m.settings_layout_click_and_keys();
      },
      diagram: DiagramClickAndKeys,
    },
    {
      value: "directional",
      get label() {
        return m.settings_layout_keys_only();
      },
      diagram: DiagramKeysOnly,
    },
  ],
};

const TRANSITION: PickRow<"desktopTransition"> = {
  key: "desktopTransition",
  get label() {
    return m.settings_layout_switching_desktops();
  },
  get description() {
    return m.settings_layout_how_this_browser_moves_between_desktops();
  },
  options: [
    {
      value: "slide",
      get label() {
        return m.settings_layout_slide();
      },
      diagram: DiagramSlide,
    },
    {
      value: "crossfade",
      get label() {
        return m.settings_layout_crossfade();
      },
      diagram: DiagramCrossfade,
    },
    {
      value: "instant",
      get label() {
        return m.settings_layout_instant();
      },
      diagram: DiagramInstant,
    },
  ],
};

const MODIFIER_KEYS: ReadonlyArray<{
  value: WindowManagerDragModifier;
  symbol: string;
  name: string;
}> = [
  { value: "alt", symbol: "⌥", name: "Option" },
  { value: "control", symbol: "⌃", name: "Control" },
  { value: "meta", symbol: "⌘", name: "Command" },
  { value: "shift", symbol: "⇧", name: "Shift" },
  {
    value: "none",
    get symbol() {
      return m.settings_layout_none();
    },
    get name() {
      return m.settings_layout_none();
    },
  },
];

const TOGGLES = [
  {
    key: "focusWrap",
    get label() {
      return m.settings_layout_wrap_directional_focus();
    },
    get description() {
      return m.settings_layout_at_the_last_window_in_a_direction_continue();
    },
  },
  {
    key: "focusFollowsPointer",
    get label() {
      return m.settings_layout_focus_follows_the_pointer();
    },
    get description() {
      return m.settings_layout_a_window_takes_focus_as_soon_as_the();
    },
  },
] as const;

/**
 * The kept behavior enums, each drawn as the arrangement it produces, so the
 * choice is read rather than decoded — and the swap modifier is the keys
 * themselves. Retired keys (`_spec.md` §Config Lifecycle) have no control here.
 */
export function WindowManagerBehaviorPicks({
  draft,
  setDraft,
}: {
  draft: WindowManagerConfig;
  setDraft: ConfigDraft;
}) {
  const locale = useLocale();

  return (
    <>
      <DiagramPickRow draft={draft} row={NEW_WINDOW} setDraft={setDraft} />
      <DiagramPickRow draft={draft} row={SMALL_VIEWPORT} setDraft={setDraft} />
      <DiagramPickRow draft={draft} row={FOCUS} setDraft={setDraft} />
      <DiagramPickRow draft={draft} row={TRANSITION} setDraft={setDraft} />

      <ModifierRow
        help={m.settings_layout_hold_this_while_dropping_onto_another_window_to({}, { locale })}
        label={m.settings_layout_swap_two_windows({}, { locale })}
        value={draft.swapModifier}
        onChange={swapModifier => setDraft(current => ({ ...current, swapModifier }))}
      />

      {TOGGLES.map(toggle => (
        <SettingRow
          control={
            <Switch
              aria-label={toggle.label}
              checked={draft[toggle.key]}
              onCheckedChange={checked =>
                setDraft(current => ({ ...current, [toggle.key]: checked }))
              }
            />
          }
          data-testid={`window-manager-${toggle.key}`}
          help={toggle.description}
          key={toggle.key}
          label={toggle.label}
        />
      ))}
    </>
  );
}

function DiagramPickRow<TKey extends keyof WindowManagerConfig>({
  row,
  draft,
  setDraft,
}: {
  row: PickRow<TKey>;
  draft: WindowManagerConfig;
  setDraft: ConfigDraft;
}) {
  const locale = useLocale();

  const current = draft[row.key];

  return (
    <div className="flex flex-col gap-3 border-t border-line-soft px-4 py-3.5 first:border-t-0 min-[720px]:flex-row min-[720px]:items-center min-[720px]:justify-between min-[720px]:gap-6">
      <div className="min-w-0 flex-1">
        <div className="flex items-center gap-1.5">
          <p className="text-body font-medium text-fg">{row.label}</p>
          <HelpTip
            label={m.settings_layout_about_value(
              { value: String(row.label.toLowerCase()) },
              { locale }
            )}
          >
            {row.description}
          </HelpTip>
        </div>
      </div>
      <div
        aria-label={row.label}
        className="flex shrink-0 flex-wrap gap-1.5"
        data-testid={`window-manager-pick-${String(row.key)}`}
        role="radiogroup"
      >
        {row.options.map(option => {
          const Diagram = option.diagram;
          const selected = current === option.value;
          return (
            <button
              aria-checked={selected}
              className={cn(
                "flex w-26 flex-col items-start gap-1.5 rounded-lg px-2.5 pt-2 pb-2.5",
                "text-left text-form-label font-medium text-muted-foreground",
                "transition-colors duration-base ease-out",
                "focus-visible:outline-none focus-visible:shadow-focus-ring",
                selected
                  ? "bg-selected text-fg"
                  : "bg-card shadow-card hover:bg-surface-2 hover:text-fg"
              )}
              data-testid={`window-manager-pick-${String(row.key)}-${option.value}`}
              key={option.value}
              role="radio"
              type="button"
              onClick={() =>
                setDraft(
                  current => ({ ...current, [row.key]: option.value }) as WindowManagerConfig
                )
              }
            >
              <Diagram />
              <span className={cn("leading-tight", selected && "text-fg")}>{option.label}</span>
            </button>
          );
        })}
      </div>
    </div>
  );
}

function ModifierRow({
  label,
  help,
  value,
  onChange,
}: {
  label: string;
  help: string;
  value: WindowManagerDragModifier;
  onChange: (next: WindowManagerDragModifier) => void;
}) {
  return (
    <SettingRow
      control={
        <PillGroup
          aria-label={label}
          items={MODIFIER_KEYS.map(key => ({
            value: key.value,
            label:
              key.value === "none" ? (
                key.symbol
              ) : (
                <>
                  <span aria-hidden="true" className="font-keys">
                    {key.symbol}
                  </span>
                  <span className="sr-only">{key.name}</span>
                </>
              ),
          }))}
          value={value}
          onChange={onChange}
          size="sm"
        />
      }
      help={help}
      label={label}
    />
  );
}
