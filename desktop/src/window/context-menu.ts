import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_menu";
import type { ContextMenuParams, MenuItemConstructorOptions, WebContents } from "electron";

export interface SpellcheckSettings {
  readonly enabled: boolean;
  readonly languages: readonly string[];
}

type SpellcheckSession = Pick<
  WebContents["session"],
  | "isSpellCheckerEnabled"
  | "setSpellCheckerEnabled"
  | "getSpellCheckerLanguages"
  | "setSpellCheckerLanguages"
  | "availableSpellCheckerLanguages"
  | "addWordToSpellCheckerDictionary"
>;

type Context = Pick<
  ContextMenuParams,
  | "isEditable"
  | "selectionText"
  | "linkURL"
  | "editFlags"
  | "misspelledWord"
  | "dictionarySuggestions"
>;

export function productContextMenu(
  params: Context,
  contents: { session: SpellcheckSession; replaceMisspelling(word: string): void },
  copyLink: (url: string) => void,
  settingsChanged: (settings: SpellcheckSettings) => void,
  platform: NodeJS.Platform
): MenuItemConstructorOptions[] {
  const items: MenuItemConstructorOptions[] = [];
  const session = contents.session;
  const changed = () =>
    settingsChanged({
      enabled: session.isSpellCheckerEnabled(),
      languages: session.getSpellCheckerLanguages(),
    });
  if (params.isEditable && session.isSpellCheckerEnabled() && params.misspelledWord) {
    for (const suggestion of params.dictionarySuggestions) {
      items.push({ label: suggestion, click: () => contents.replaceMisspelling(suggestion) });
    }
    if (params.dictionarySuggestions.length === 0) {
      items.push({
        label: m.desktop_menu_no_suggestions({}, { locale: getLocale() }),
        enabled: false,
      });
    }
    items.push({
      label: m.desktop_menu_add_word({}, { locale: getLocale() }),
      click: () => {
        session.addWordToSpellCheckerDictionary(params.misspelledWord);
      },
    });
    items.push({ type: "separator" });
  }
  if (params.isEditable) {
    items.push(
      {
        role: "undo",
        label: m.desktop_menu_undo({}, { locale: getLocale() }),
        enabled: params.editFlags.canUndo,
      },
      {
        role: "redo",
        label: m.desktop_menu_redo({}, { locale: getLocale() }),
        enabled: params.editFlags.canRedo,
      },
      { type: "separator" },
      {
        role: "cut",
        label: m.desktop_menu_cut({}, { locale: getLocale() }),
        enabled: params.editFlags.canCut,
      },
      {
        role: "copy",
        label: m.desktop_menu_copy({}, { locale: getLocale() }),
        enabled: params.editFlags.canCopy,
      },
      {
        role: "paste",
        label: m.desktop_menu_paste({}, { locale: getLocale() }),
        enabled: params.editFlags.canPaste,
      },
      {
        role: "selectAll",
        label: m.desktop_menu_select_all({}, { locale: getLocale() }),
        enabled: params.editFlags.canSelectAll,
      }
    );
  } else if (params.selectionText) {
    items.push({
      role: "copy",
      label: m.desktop_menu_copy({}, { locale: getLocale() }),
      enabled: params.editFlags.canCopy,
    });
  }
  if (params.linkURL) {
    if (items.length) items.push({ type: "separator" });
    items.push({
      label: m.desktop_menu_copy_link({}, { locale: getLocale() }),
      click: () => copyLink(params.linkURL),
    });
  }
  if (params.isEditable) {
    items.push({ type: "separator" });
    const enabled = session.isSpellCheckerEnabled();
    const languages = session.getSpellCheckerLanguages();
    const selected = languages.length ? languages : ["en-US"];
    const spelling: MenuItemConstructorOptions[] = [
      {
        label: m.desktop_menu_check_spelling({}, { locale: getLocale() }),
        type: "checkbox",
        checked: enabled,
        click: item => {
          session.setSpellCheckerEnabled(item.checked);
          changed();
        },
      },
    ];
    if (platform === "darwin") {
      spelling.push({
        label: m.desktop_menu_mac_languages({}, { locale: getLocale() }),
        enabled: false,
      });
    } else {
      spelling.push({
        label: m.desktop_menu_languages({}, { locale: getLocale() }),
        submenu: session.availableSpellCheckerLanguages.map(language => ({
          label: language,
          type: "checkbox",
          checked: selected.includes(language),
          enabled: enabled && !(selected.length === 1 && selected.includes(language)),
          click: item => {
            const current = session.getSpellCheckerLanguages();
            const active = current.length ? current : ["en-US"];
            const next = item.checked
              ? [...new Set([...active, language])]
              : active.filter(value => value !== language);
            if (next.length === 0) return;
            session.setSpellCheckerLanguages(next);
            changed();
          },
        })),
      });
    }
    items.push({ label: m.desktop_menu_spelling({}, { locale: getLocale() }), submenu: spelling });
  }
  return items;
}
