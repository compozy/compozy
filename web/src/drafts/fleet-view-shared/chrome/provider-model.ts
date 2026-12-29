/**
 * The model that the message field shows for a session. The shared composer knows the catalog of
 * Claude and Codex. For any other provider it shows the name that it gets here.
 */
interface SessionModel {
  provider: string;
  model: string;
}

const MODELS: Readonly<Record<string, string>> = {
  claude: "claude-opus-5-5",
  codex: "gpt-6-astra",
  gemini: "Gemini 3.5 Pro",
  opencode: "Kimi K3",
  cursor: "Composer 2.5",
};

/** A provider without a known model shows its own name, never the model of another one. */
export function modelOf(provider: string): SessionModel {
  return { provider, model: MODELS[provider] ?? provider };
}
