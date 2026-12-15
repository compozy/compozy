export type Question = {
  id: string;
  title: string;
  description?: string;
  options?: readonly { label: string; detail?: string; recommended?: boolean }[];
};

export type Questionnaire = {
  mode: "blocking" | "nonblocking";
  questions: readonly Question[];
  prompt: string;
  message: string;
};

export const spec: Questionnaire = {
  mode: "blocking",
  prompt: "Write a spec for sharing a session with a teammate.",
  message: "I need your export preferences before I can write the spec.",
  questions: [
    {
      id: "content",
      title: "What should the export include?",
      description: "This determines what your teammate can read without opening CompozyOS.",
      options: [
        {
          label: "Conversation only",
          detail: "Your messages and the agent’s replies.",
          recommended: true,
        },
        { label: "Conversation and tool calls", detail: "Include the commands and their results." },
        { label: "Full session", detail: "Also include file changes and attachments." },
      ],
    },
    {
      id: "format",
      title: "Which format should be the default?",
      description: "Choose the file type people get when they select Export.",
      options: [
        {
          label: "Markdown",
          detail: "Easy to edit or paste into a pull request.",
          recommended: true,
        },
        { label: "PDF", detail: "Keep the layout intact when sharing." },
        { label: "JSON", detail: "Keep the structure for other tools." },
      ],
    },
    {
      id: "range",
      title: "How much history should we export?",
      description: "Long sessions often cover more than one task. Choose where the export starts.",
      options: [
        { label: "Entire conversation", recommended: true },
        { label: "From a selected message" },
        { label: "Only the last exchange" },
      ],
    },
    {
      id: "names",
      title: "How should we identify the speakers?",
      description: "This affects the name above each message in the exported file.",
      options: [
        { label: "You and the agent’s name", recommended: true },
        { label: "User and Assistant" },
      ],
    },
    {
      id: "timestamps",
      title: "Should we show timestamps?",
      description: "Timestamps help readers follow a long session across multiple days.",
      options: [
        { label: "At the start of each day", recommended: true },
        { label: "On every message" },
        { label: "Hide timestamps" },
      ],
    },
    {
      id: "links",
      title: "Where should file links point?",
      description: "A teammate may be reading the export on a different computer.",
      options: [
        { label: "The repository at this revision", recommended: true },
        { label: "Show paths as plain text" },
      ],
    },
    {
      id: "preview",
      title: "When should we show a preview?",
      description: "A preview lets you remove individual messages before saving the file.",
      options: [
        { label: "Before every export", recommended: true },
        { label: "Only when requested" },
      ],
    },
    {
      id: "filename",
      title: "How should we name the file?",
      description: "Pick the starting name. You can still rename the file when saving.",
      options: [
        { label: "Session title and date", recommended: true },
        { label: "Session title" },
        { label: "Ask each time" },
      ],
    },
    {
      id: "save",
      title: "Where should we save the export?",
      description: "Choose the default destination for the desktop app.",
      options: [{ label: "Ask where to save", recommended: true }, { label: "Downloads folder" }],
    },
    {
      id: "preferences",
      title: "Should we remember these choices?",
      description: "This sets the starting options for the next export.",
      options: [
        { label: "For this project", recommended: true },
        { label: "For all projects" },
        { label: "Use once" },
      ],
    },
  ],
};

export const background: Questionnaire = {
  mode: "nonblocking",
  prompt: "Draft the export guide. I’ll pick the examples later.",
  message: "I’ll write the instructions while you choose the examples.",
  questions: [
    {
      id: "example",
      title: "Which example should open the guide?",
      description: "I can finish the instructions before you choose an example.",
      options: [
        {
          label: "Share a conversation",
          detail: "Send a teammate the decisions from a session.",
          recommended: true,
        },
        { label: "Document a bug", detail: "Include the commands that reproduced the issue." },
      ],
    },
    {
      id: "audience",
      title: "Who will read the example?",
      description: "I’ll adjust how much context to include.",
      options: [{ label: "A teammate" }, { label: "Someone outside the project" }],
    },
  ],
};

export const single: Questionnaire = {
  mode: "blocking",
  prompt: "Add a note at the top of every exported session.",
  message: "I’ll include your wording above the first message.",
  questions: [
    {
      id: "note",
      title: "What should the note say?",
      description: "Anyone who opens the exported file will see this text.",
    },
  ],
};
