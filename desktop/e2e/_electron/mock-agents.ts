import { appendFile, mkdir, writeFile } from "node:fs/promises";
import { join } from "node:path";

import { installAcpMockDriver } from "./go-fixtures";

interface MockAgent {
  readonly name: string;
  /** The agent of the fixture file that gives the turns. */
  readonly fixtureAgent?: string;
}

/** Adds agents of an acpmock fixture to a home, before its daemon starts. */
export async function installMockAgents(
  home: string,
  fixture: string,
  agents: readonly MockAgent[]
): Promise<void> {
  const driver = join(home, "acpmock-driver");
  const diagnostics = join(home, "logs", "acpmock");
  await installAcpMockDriver(driver);
  await mkdir(diagnostics, { recursive: true });
  for (const { name, fixtureAgent = name } of agents) {
    const directory = join(home, "agents", name);
    await mkdir(directory, { recursive: true });
    const command = [
      driver,
      "--fixture",
      fixture,
      "--agent",
      fixtureAgent,
      "--diagnostics",
      join(diagnostics, `${name}.jsonl`),
    ]
      .map(value => `'${value.replaceAll("'", "'\\''")}'`)
      .join(" ");
    await writeFile(
      join(directory, "AGENT.md"),
      `---\nname: ${name}\nprovider: acpmock\ncommand: ${JSON.stringify(command)}\npermissions: approve-all\n---\nComplete the requested work.\n`
    );
  }
  await appendFile(
    join(home, "config.toml"),
    `
[daemon.load]
admission_threshold = 0
[roles.auto_title]
enabled = false
[provider_usage]
enabled = false
[automation]
enabled = false
[model_catalog.sources.models_dev]
enabled = false
[providers.acpmock]
command = ${JSON.stringify(driver)}
harness = "acp"
auth_mode = "none"
none_security = "local_transport"
${["claude", "codex", "gemini", "opencode"].map(name => `[providers.${name}.models.discovery]\nenabled = false`).join("\n")}
`
  );
}
