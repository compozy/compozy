import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_menu";
import { app, Menu, type MenuItemConstructorOptions } from "electron";

import type { ProductWindow } from "./product-window";

export function installApplicationMenu(
  product: () => ProductWindow | null,
  installCommandLineTool?: () => void
): void {
  const locale = getLocale();
  const template: MenuItemConstructorOptions[] = [];
  if (process.platform === "darwin") {
    template.push({
      label: app.name,
      submenu: [
        { role: "about", label: m.desktop_menu_about({ app: app.name }, { locale }) },
        ...(installCommandLineTool
          ? [
              { type: "separator" } as const,
              {
                label: m.desktop_menu_install({}, { locale }),
                click: installCommandLineTool,
              },
            ]
          : []),
        { type: "separator" },
        { role: "hide", label: m.desktop_menu_hide({ app: app.name }, { locale }) },
        { role: "quit", label: m.desktop_menu_quit({ app: app.name }, { locale }) },
      ],
    });
  }
  template.push({
    role: "editMenu",
    label: m.desktop_menu_edit({}, { locale }),
    submenu: [
      { role: "undo", label: m.desktop_menu_undo({}, { locale }) },
      { role: "redo", label: m.desktop_menu_redo({}, { locale }) },
      { type: "separator" },
      { role: "cut", label: m.desktop_menu_cut({}, { locale }) },
      { role: "copy", label: m.desktop_menu_copy({}, { locale }) },
      { role: "paste", label: m.desktop_menu_paste({}, { locale }) },
      ...(process.platform === "darwin"
        ? [
            {
              role: "pasteAndMatchStyle" as const,
              label: m.desktop_menu_paste_match({}, { locale }),
            },
          ]
        : []),
      { role: "delete", label: m.desktop_menu_delete({}, { locale }) },
      { role: "selectAll", label: m.desktop_menu_select_all({}, { locale }) },
      ...(process.platform === "darwin"
        ? [
            { type: "separator" as const },
            {
              label: m.desktop_menu_speech({}, { locale }),
              submenu: [
                {
                  role: "startSpeaking" as const,
                  label: m.desktop_menu_start_speaking({}, { locale }),
                },
                {
                  role: "stopSpeaking" as const,
                  label: m.desktop_menu_stop_speaking({}, { locale }),
                },
              ],
            },
          ]
        : []),
    ],
  });
  template.push({
    label: m.desktop_menu_view({}, { locale }),
    submenu: [
      {
        label: m.desktop_menu_zoom_in({}, { locale }),
        accelerator: "CommandOrControl+=",
        click: () => product()?.adjustZoom("in"),
      },
      {
        label: m.desktop_menu_zoom_out({}, { locale }),
        accelerator: "CommandOrControl+-",
        click: () => product()?.adjustZoom("out"),
      },
      {
        label: m.desktop_menu_actual_size({}, { locale }),
        accelerator: "CommandOrControl+0",
        click: () => product()?.adjustZoom("reset"),
      },
      { type: "separator" },
      { role: "reload", label: m.desktop_menu_reload({}, { locale }) },
      { type: "separator" },
      {
        label: m.desktop_menu_devtools({}, { locale }),
        accelerator: "Control+Alt+I",
        click: () => product()?.toggleDevTools(),
      },
    ],
  });
  Menu.setApplicationMenu(Menu.buildFromTemplate(template));
}
