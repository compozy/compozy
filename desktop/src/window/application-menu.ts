import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_menu";
import { app, Menu, type MenuItemConstructorOptions } from "electron";

import type { ProductWindow } from "./product-window";

export function installApplicationMenu(
  product: () => ProductWindow | null,
  installCommandLineTool?: () => void
): void {
  const template: MenuItemConstructorOptions[] = [];
  if (process.platform === "darwin") {
    template.push({
      label: app.name,
      submenu: [
        { role: "about", label: m.desktop_menu_about({ app: app.name }, { locale: getLocale() }) },
        ...(installCommandLineTool
          ? [
              { type: "separator" } as const,
              {
                label: m.desktop_menu_install({}, { locale: getLocale() }),
                click: installCommandLineTool,
              },
            ]
          : []),
        { type: "separator" },
        { role: "hide", label: m.desktop_menu_hide({ app: app.name }, { locale: getLocale() }) },
        { role: "quit", label: m.desktop_menu_quit({ app: app.name }, { locale: getLocale() }) },
      ],
    });
  }
  template.push({
    role: "editMenu",
    label: m.desktop_menu_edit({}, { locale: getLocale() }),
    submenu: [
      { role: "undo", label: m.desktop_menu_undo({}, { locale: getLocale() }) },
      { role: "redo", label: m.desktop_menu_redo({}, { locale: getLocale() }) },
      { type: "separator" },
      { role: "cut", label: m.desktop_menu_cut({}, { locale: getLocale() }) },
      { role: "copy", label: m.desktop_menu_copy({}, { locale: getLocale() }) },
      { role: "paste", label: m.desktop_menu_paste({}, { locale: getLocale() }) },
      ...(process.platform === "darwin"
        ? [
            {
              role: "pasteAndMatchStyle" as const,
              label: m.desktop_menu_paste_match({}, { locale: getLocale() }),
            },
          ]
        : []),
      { role: "delete", label: m.desktop_menu_delete({}, { locale: getLocale() }) },
      { role: "selectAll", label: m.desktop_menu_select_all({}, { locale: getLocale() }) },
      ...(process.platform === "darwin"
        ? [
            { type: "separator" as const },
            {
              label: m.desktop_menu_speech({}, { locale: getLocale() }),
              submenu: [
                {
                  role: "startSpeaking" as const,
                  label: m.desktop_menu_start_speaking({}, { locale: getLocale() }),
                },
                {
                  role: "stopSpeaking" as const,
                  label: m.desktop_menu_stop_speaking({}, { locale: getLocale() }),
                },
              ],
            },
          ]
        : []),
    ],
  });
  template.push({
    label: m.desktop_menu_view({}, { locale: getLocale() }),
    submenu: [
      {
        label: m.desktop_menu_zoom_in({}, { locale: getLocale() }),
        accelerator: "CommandOrControl+=",
        click: () => product()?.adjustZoom("in"),
      },
      {
        label: m.desktop_menu_zoom_out({}, { locale: getLocale() }),
        accelerator: "CommandOrControl+-",
        click: () => product()?.adjustZoom("out"),
      },
      {
        label: m.desktop_menu_actual_size({}, { locale: getLocale() }),
        accelerator: "CommandOrControl+0",
        click: () => product()?.adjustZoom("reset"),
      },
      { type: "separator" },
      { role: "reload", label: m.desktop_menu_reload({}, { locale: getLocale() }) },
      { type: "separator" },
      {
        label: m.desktop_menu_devtools({}, { locale: getLocale() }),
        accelerator: "Control+Alt+I",
        click: () => product()?.toggleDevTools(),
      },
    ],
  });
  Menu.setApplicationMenu(Menu.buildFromTemplate(template));
}
