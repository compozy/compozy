import { getLocale } from "@compozy/i18n";
import * as shell from "@compozy/i18n/messages/shell_core";
import { delay, HttpResponse } from "msw";
import { compozyApiMock } from "@/storybook/openapi-msw";
import { changedProjectCommand, projectDeclarationFixtures } from "./project-declaration-fixtures";

export function projectApprovalHandlers(
  state: "review" | "long" | "changed" | "loading" | "error" | "empty" = "review"
) {
  let changed = state === "changed";
  const items = projectDeclarationFixtures(changed ? "review" : state);
  return [
    compozyApiMock.get("/api/settings/project-declarations", async () => {
      if (state === "loading") await delay("infinite");
      if (state === "error")
        return HttpResponse.json(
          { error: shell.shell_core_read_approvals({}, { locale: getLocale() }) },
          { status: 403 }
        );
      return HttpResponse.json({ declarations: items });
    }),
    compozyApiMock.put("/api/settings/project-declarations/{id}/approval", ({ params }) => {
      const declaration = items.find(item => item.id === params.id);
      if (!declaration)
        return HttpResponse.json({ error: "Declaration not found." }, { status: 404 });
      if (changed) {
        changed = false;
        Object.assign(declaration, changedProjectCommand);
        return HttpResponse.json(
          { error: "The declaration changed.", code: "project_declaration_changed" },
          { status: 409 }
        );
      }
      declaration.active = true;
      declaration.state = "approved";
      return HttpResponse.json({ declaration });
    }),
    compozyApiMock.delete("/api/settings/project-declarations/{id}/approval", ({ params }) => {
      const declaration = items.find(item => item.id === params.id);
      if (!declaration)
        return HttpResponse.json({ error: "Declaration not found." }, { status: 404 });
      declaration.active = declaration.kind !== "hook";
      declaration.state = "waiting";
      return HttpResponse.json({ declaration });
    }),
  ];
}
