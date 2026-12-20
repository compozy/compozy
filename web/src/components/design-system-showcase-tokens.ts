import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/design_showcase";
type SwatchKind = "color" | "radius" | "duration" | "easing" | "tracking";

/**
 * A showcased token. There is deliberately no value here: the showcase reads each
 * token's computed value from the document, so it always shows what tokens.css /
 * tokens-light.css ship for the active theme instead of a copy that drifts.
 */
export interface TokenSwatch {
  token: string;
  role?: string;
  kind: SwatchKind;
}

export interface TokenGroup {
  id: string;
  label: string;
  caption: string;
  swatches: TokenSwatch[];
}

function colors(entries: Array<[token: string, role: string]>): TokenSwatch[] {
  return entries.map(([token, role]) => ({ token, role, kind: "color" }));
}

const groupsByLocale: Partial<Record<Locale, TokenGroup[]>> = {};

export function tokenGroups(locale: Locale) {
  return (groupsByLocale[locale] ??= buildTokenGroups(locale));
}

function buildTokenGroups(locale: Locale): TokenGroup[] {
  return [
    {
      id: "backgrounds",
      label: m.design_showcase_surface_ramp({}, { locale }),
      caption: m.design_showcase_neutral_chroma_free_greys_in_both_themes_darkest({}, { locale }),
      swatches: colors([
        ["--color-rail", m.design_showcase_chrome_rail_topbar({}, { locale })],
        ["--color-rail-hover", m.design_showcase_hovered_chrome_plate({}, { locale })],
        ["--color-rail-selected", m.design_showcase_selected_chrome_plate({}, { locale })],
        ["--color-desk", m.design_showcase_desk_behind_panes({}, { locale })],
        ["--color-canvas", m.design_showcase_pane_surface({}, { locale })],
        ["--color-canvas-soft", m.design_showcase_cards_kpi_tiles_composer({}, { locale })],
        ["--color-sunken", m.design_showcase_tab_strip_inset_lists({}, { locale })],
        ["--color-surface-2", m.design_showcase_hover_secondary_pill_pressed({}, { locale })],
        ["--color-selected", m.design_showcase_selected_row({}, { locale })],
        ["--color-code-bg", m.design_showcase_inline_code_wash({}, { locale })],
        ["--color-elevated", m.design_showcase_menus_popovers_dialogs({}, { locale })],
        ["--color-well", m.design_showcase_identity_well_mint_over_surface({}, { locale })],
        ["--color-disabled", m.design_showcase_disabled_fill({}, { locale })],
      ]),
    },
    {
      id: "hairlines",
      label: m.design_showcase_hairlines({}, { locale }),
      caption: m.design_showcase_opaque_greys_one_ladder_per_theme_soft_strong({}, { locale }),
      swatches: colors([
        ["--color-line", m.design_showcase_card_popover_edge_seams({}, { locale })],
        ["--color-line-soft", m.design_showcase_quiet_dividers_inside_a_card({}, { locale })],
        ["--color-line-strong", m.design_showcase_queued_ring_strong_divider({}, { locale })],
        ["--color-line-focus", m.design_showcase_input_focus_border({}, { locale })],
      ]),
    },
    {
      id: "text",
      label: m.design_showcase_text({}, { locale }),
      caption: m.design_showcase_neutral_text_ladder_every_step_that_carries_copy({}, { locale }),
      swatches: colors([
        ["--color-fg-strong", m.design_showcase_titles_active_labels({}, { locale })],
        ["--color-fg", m.design_showcase_body({}, { locale })],
        ["--color-fg-3", m.design_showcase_assistant_prose({}, { locale })],
        ["--color-fg-2", m.design_showcase_links_legend_copy({}, { locale })],
        ["--color-muted-foreground", m.design_showcase_secondary_copy({}, { locale })],
        ["--color-subtle", m.design_showcase_placeholders_meta({}, { locale })],
        ["--color-faint", m.design_showcase_mono_ids_separators({}, { locale })],
      ]),
    },
    {
      id: "primary",
      label: m.design_showcase_primary_action({}, { locale }),
      caption: m.design_showcase_the_single_primary_is_inverted_near_white_on({}, { locale }),
      swatches: colors([
        ["--color-primary", m.design_showcase_primary_pill_fill({}, { locale })],
        ["--color-primary-hover", m.design_showcase_primary_hover({}, { locale })],
        ["--color-primary-foreground", m.design_showcase_text_on_primary({}, { locale })],
      ]),
    },
    {
      id: "brand",
      label: m.design_showcase_brand({}, { locale }),
      caption: m.design_showcase_volt_marks_highlights_and_selection_amber_attn_marks(
        {},
        { locale }
      ),
      swatches: colors([
        ["--color-brand", m.design_showcase_highlight_fill_mark({}, { locale })],
        ["--color-brand-hover", m.design_showcase_highlight_pressed({}, { locale })],
        ["--color-brand-strong", m.design_showcase_brand_as_text({}, { locale })],
        ["--color-brand-ink", m.design_showcase_text_on_brand_fill({}, { locale })],
        ["--color-brand-tint", m.design_showcase_highlight_chip_tint({}, { locale })],
        ["--color-brand-tint-strong", m.design_showcase_active_find_highlight({}, { locale })],
        ["--color-brand-dim", m.design_showcase_highlight_ring({}, { locale })],
        ["--color-brand-glow", m.design_showcase_highlight_glow({}, { locale })],
        ["--color-attn", m.design_showcase_needs_you({}, { locale })],
        ["--color-attn-tint", m.design_showcase_needs_you_chip_tint({}, { locale })],
      ]),
    },
    {
      id: "signal",
      label: m.design_showcase_signal_palette({}, { locale }),
      caption: m.design_showcase_mint_marks_in_progress_and_done_amber_only({}, { locale }),
      swatches: colors([
        ["--color-success", m.design_showcase_in_progress_done({}, { locale })],
        ["--color-warning", m.design_showcase_real_warnings({}, { locale })],
        ["--color-destructive", m.design_showcase_error_destructive({}, { locale })],
        ["--color-info", m.design_showcase_informational({}, { locale })],
        ["--color-neutral", m.design_showcase_idle_cancelled({}, { locale })],
      ]),
    },
    {
      id: "tints",
      label: m.design_showcase_signal_tints({}, { locale }),
      caption: m.design_showcase_background_tints_for_chips_pills_and_kind_dots({}, { locale }),
      swatches: colors([
        ["--color-success-tint", m.design_showcase_success_chip_bg({}, { locale })],
        ["--color-warning-tint", m.design_showcase_warning_chip_bg({}, { locale })],
        ["--color-destructive-tint", m.design_showcase_destructive_chip_bg({}, { locale })],
        ["--color-info-tint", m.design_showcase_info_chip_bg({}, { locale })],
        ["--color-neutral-tint", m.design_showcase_neutral_chip_bg({}, { locale })],
      ]),
    },
    {
      id: "overlays",
      label: m.design_showcase_overlays({}, { locale }),
      caption: m.design_showcase_modal_scrim_and_ghost_hover_white_alpha_on({}, { locale }),
      swatches: [
        ...colors([
          ["--color-overlay-scrim", m.design_showcase_modal_dialog_backdrop({}, { locale })],
          ["--color-overlay-ghost-hover", m.design_showcase_ghost_hover({}, { locale })],
        ]),
        {
          token: "--overlay-blur",
          role: m.design_showcase_dialog_sheet_backdrop_blur_only({}, { locale }),
          kind: "radius",
        },
      ],
    },
    {
      id: "glaze",
      label: m.design_showcase_surface_glaze_ladder({}, { locale }),
      caption: m.design_showcase_translucent_ink_over_the_ramp_that_flips_per({}, { locale }),
      swatches: colors([
        ["--color-bar-fill", m.design_showcase_priority_progress_usage_bars({}, { locale })],
      ]),
    },
    {
      id: "avatars",
      label: m.design_showcase_owner_avatar_palette({}, { locale }),
      caption: m.design_showcase_owner_palette_resolved_via_owner_palette_ts_colorsfor(
        {},
        { locale }
      ),
      swatches: colors([
        ["--color-avatar-agent-0-bg", m.design_showcase_agent_slot_0_bg({}, { locale })],
        ["--color-avatar-agent-0-fg", m.design_showcase_agent_slot_0_fg({}, { locale })],
        ["--color-avatar-agent-1-bg", m.design_showcase_agent_slot_1_bg({}, { locale })],
        ["--color-avatar-agent-1-fg", m.design_showcase_agent_slot_1_fg({}, { locale })],
        ["--color-avatar-agent-2-bg", m.design_showcase_agent_slot_2_bg({}, { locale })],
        ["--color-avatar-agent-2-fg", m.design_showcase_agent_slot_2_fg({}, { locale })],
        ["--color-avatar-agent-3-bg", m.design_showcase_agent_slot_3_bg({}, { locale })],
        ["--color-avatar-agent-3-fg", m.design_showcase_agent_slot_3_fg({}, { locale })],
        ["--color-avatar-human-0-bg", m.design_showcase_human_slot_0_bg({}, { locale })],
        ["--color-avatar-human-0-fg", m.design_showcase_human_slot_0_fg({}, { locale })],
        ["--color-avatar-human-1-bg", m.design_showcase_human_slot_1_bg({}, { locale })],
        ["--color-avatar-human-1-fg", m.design_showcase_human_slot_1_fg({}, { locale })],
        ["--color-avatar-human-2-bg", m.design_showcase_human_slot_2_bg({}, { locale })],
        ["--color-avatar-human-2-fg", m.design_showcase_human_slot_2_fg({}, { locale })],
      ]),
    },
    {
      id: "radii",
      label: m.design_showcase_radii({}, { locale }),
      caption: m.design_showcase_actions_are_pills_cards_and_panels_take_lg({}, { locale }),
      swatches: [
        {
          token: "--radius-xs",
          role: m.design_showcase_tightest_chip({}, { locale }),
          kind: "radius",
        },
        {
          token: "--radius-sm",
          role: m.design_showcase_compact_chip_kbd({}, { locale }),
          kind: "radius",
        },
        {
          token: "--radius",
          role: m.design_showcase_default({}, { locale }),
          kind: "radius",
        },
        {
          token: "--radius-md",
          role: m.design_showcase_inputs_menu_rows({}, { locale }),
          kind: "radius",
        },
        {
          token: "--radius-lg",
          role: m.design_showcase_cards_panels({}, { locale }),
          kind: "radius",
        },
        {
          token: "--radius-xl",
          role: m.design_showcase_sheet_hero_card({}, { locale }),
          kind: "radius",
        },
        {
          token: "--radius-icon-well",
          role: m.design_showcase_identity_well({}, { locale }),
          kind: "radius",
        },
        {
          token: "--radius-pill",
          role: m.design_showcase_buttons_pills_search({}, { locale }),
          kind: "radius",
        },
      ],
    },
    {
      id: "motion",
      label: m.design_showcase_motion({}, { locale }),
      caption: m.design_showcase_fast_base_slow_tiers_reduced_motion_zeroes_everything(
        {},
        { locale }
      ),
      swatches: [
        {
          token: "--duration-fast",
          role: m.design_showcase_hover_feedback({}, { locale }),
          kind: "duration",
        },
        {
          token: "--duration-base",
          role: m.design_showcase_default({}, { locale }),
          kind: "duration",
        },
        {
          token: "--duration-slow",
          role: m.design_showcase_panel_modal({}, { locale }),
          kind: "duration",
        },
        {
          token: "--ease-out",
          role: m.design_showcase_default_easing({}, { locale }),
          kind: "easing",
        },
      ],
    },
    {
      id: "tracking",
      label: m.design_showcase_tracking({}, { locale }),
      caption: m.design_showcase_body_tracking_and_the_mono_tracking_used_by({}, { locale }),
      swatches: [
        {
          token: "--tracking-body",
          role: m.design_showcase_body_baseline({}, { locale }),
          kind: "tracking",
        },
        {
          token: "--tracking-mono",
          role: m.design_showcase_mono_eyebrow_tracking({}, { locale }),
          kind: "tracking",
        },
      ],
    },
  ];
}
