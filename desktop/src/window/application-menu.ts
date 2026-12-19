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
        { role: "about", label: m.desktop_menu_about({ app: app.name }) },
        ...(installCommandLineTool
          ? [
              { type: "separator" } as const,
              { label: m.desktop_menu_install(), click: installCommandLineTool },
            ]
          : []),
        { type: "separator" },
        { role: "hide", label: m.desktop_menu_hide({ app: app.name }) },
        { role: "quit", label: m.desktop_menu_quit({ app: app.name }) },
      ],
    });
  }
  template.push({
    role: "editMenu",
    label: m.desktop_menu_edit(),
    submenu: [
      { role: "undo", label: m.desktop_menu_undo() },
      { role: "redo", label: m.desktop_menu_redo() },
      { type: "separator" },
      { role: "cut", label: m.desktop_menu_cut() },
      { role: "copy", label: m.desktop_menu_copy() },
      { role: "paste", label: m.desktop_menu_paste() },
      ...(process.platform === "darwin"
        ? [{ role: "pasteAndMatchStyle" as const, label: m.desktop_menu_paste_match() }]
        : []),
      { role: "delete", label: m.desktop_menu_delete() },
      { role: "selectAll", label: m.desktop_menu_select_all() },
      ...(process.platform === "darwin"
        ? [
            { type: "separator" as const },
            {
              label: m.desktop_menu_speech(),
              submenu: [
                { role: "startSpeaking" as const, label: m.desktop_menu_start_speaking() },
                { role: "stopSpeaking" as const, label: m.desktop_menu_stop_speaking() },
              ],
            },
          ]
        : []),
    ],
  });
  template.push({
    label: m.desktop_menu_view(),
    submenu: [
      {
        label: m.desktop_menu_zoom_in(),
        accelerator: "CommandOrControl+=",
        click: () => product()?.adjustZoom("in"),
      },
      {
        label: m.desktop_menu_zoom_out(),
        accelerator: "CommandOrControl+-",
        click: () => product()?.adjustZoom("out"),
      },
      {
        label: m.desktop_menu_actual_size(),
        accelerator: "CommandOrControl+0",
        click: () => product()?.adjustZoom("reset"),
      },
      { type: "separator" },
      { role: "reload", label: m.desktop_menu_reload() },
      { type: "separator" },
      {
        label: m.desktop_menu_devtools(),
        accelerator: "Control+Alt+I",
        click: () => product()?.toggleDevTools(),
      },
    ],
  });
  Menu.setApplicationMenu(Menu.buildFromTemplate(template));
}
