/** Where the conversation of the agents opens. */
export interface TalkTarget {
  /** The key of a message in the shared index. */
  itemKey: string;
  /** The user asked for this one message, so it gets a ring. */
  ring: boolean;
}
