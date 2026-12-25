import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/desktop_menu";
import { app, Menu, type MenuItemConstructorOptions } from "electron";

import type { ProductWindow } from "./product-window";

/**
 * The native menus. No item closes a window: the page binds Command+W to the CompozyOS window, and
 * a Close item would close the app when the page does not take the key.
 */
export function applicationMenu(
  product: () => Pick<ProductWindow, "adjustZoom" | "navigate" | "toggleDevTools"> | null,
  installCommandLineTool: (() => void) | undefined,
  platform: NodeJS.Platform
): MenuItemConstructorOptions[] {
  const locale = getLocale();
  const template: MenuItemConstructorOptions[] = [];
  if (platform === "darwin") {
    template.push({
      label: app.name,
      submenu: [
        { role: "about", label: m.desktop_menu_about({ app: app.name }, { locale }) },
        { type: "separator" },
        {
          label: m.desktop_menu_settings({}, { locale }),
          accelerator: "CommandOrControl+,",
          click: () => product()?.navigate("/settings"),
        },
        ...(installCommandLineTool
          ? [
              {
                label: m.desktop_menu_install({}, { locale }),
                click: installCommandLineTool,
              },
            ]
          : []),
        { type: "separator" },
        { role: "services", label: m.desktop_menu_services({}, { locale }) },
        { type: "separator" },
        { role: "hide", label: m.desktop_menu_hide({ app: app.name }, { locale }) },
        { role: "hideOthers", label: m.desktop_menu_hide_others({}, { locale }) },
        { role: "unhide", label: m.desktop_menu_show_all({}, { locale }) },
        { type: "separator" },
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
      ...(platform === "darwin"
        ? [
            {
              role: "pasteAndMatchStyle" as const,
              label: m.desktop_menu_paste_match({}, { locale }),
            },
          ]
        : []),
      { role: "delete", label: m.desktop_menu_delete({}, { locale }) },
      { role: "selectAll", label: m.desktop_menu_select_all({}, { locale }) },
      ...(platform === "darwin"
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
      ...(platform === "darwin"
        ? [
            { type: "separator" as const },
            {
              role: "togglefullscreen" as const,
              label: m.desktop_menu_full_screen({}, { locale }),
            },
          ]
        : []),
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
  if (platform === "darwin") {
    template.push({
      role: "windowMenu",
      label: m.desktop_menu_window({}, { locale }),
      submenu: [
        { role: "minimize", label: m.desktop_menu_minimize({}, { locale }) },
        { role: "zoom", label: m.desktop_menu_zoom({}, { locale }) },
        { type: "separator" },
        { role: "front", label: m.desktop_menu_front({}, { locale }) },
      ],
    });
  }
  return template;
}

export function installApplicationMenu(
  product: () => ProductWindow | null,
  installCommandLineTool?: () => void
): void {
  Menu.setApplicationMenu(
    Menu.buildFromTemplate(applicationMenu(product, installCommandLineTool, process.platform))
  );
}
