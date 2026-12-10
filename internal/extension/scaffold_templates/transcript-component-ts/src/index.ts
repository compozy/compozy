import { pathToFileURL } from "node:url";

import { Extension, type ExtensionOptions, type JSONValue } from "@compozy/extension-sdk";
import { badge, card } from "@compozy/extension-sdk/transcript";

interface IssueProps {
  id: string;
}

const issueSchema: JSONValue = {
  type: "object",
  required: ["id"],
  properties: { id: { type: "string" } },
};

export function createExtension(options: ExtensionOptions = {}): Extension {
  const extension = new Extension(
    {
      name: "__EXTENSION_NAME__",
      version: "0.1.0",
      description: "Show issues in the transcript",
      subprocess: { command: "node", args: ["index.js"] },
      resources: {
        transcript: {
          components: [
            {
              id: "issue_card",
              name: "IssueCard",
              title: "Issue",
              props_schema: issueSchema,
              args: ["id"],
            },
          ],
        },
      },
    },
    options
  );
  extension.tool<IssueProps>(
    "get_issue",
    {
      description: "Read an issue by ID",
      inputSchema: issueSchema,
      readOnly: true,
      resultComponent: "issue_card",
    },
    ({ input }) => ({
      content: [{ type: "text", text: input.id }],
      structured: { id: input.id },
      truncated: false,
      bytes: 0,
      duration_ms: 0,
    })
  );
  extension.component<IssueProps>("issue_card", ({ id }) =>
    card({ title: id }, [badge("Open", { tone: "info" })])
  );
  return extension;
}

const entryPoint = process.argv[1];
if (entryPoint && import.meta.url === pathToFileURL(entryPoint).href) {
  await createExtension().start();
}
