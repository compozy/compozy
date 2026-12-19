import * as m from "@compozy/i18n/messages/workspace";
export const WORKSPACE_SETUP_COPY = {
  dialog: {
    get title() {
      return m.workspace_add_project();
    },
    get description() {
      return m.workspace_choose_the_folder_your_agents_work_in();
    },
    get action() {
      return m.workspace_add_project();
    },
  },
} as const;
