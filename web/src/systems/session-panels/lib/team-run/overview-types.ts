/** The plain facts that Overview shows. They need no other type of the model. */

export interface TeamUsage {
  tokens: number;
  /** `null` means no limit. */
  limit: number | null;
  /** A member has no token report, so the real total is higher. */
  partial?: boolean;
}

/** Notifications that did not reach a session, in the words of the program. */
export interface TeamDelivery {
  text: string;
  detail?: string;
}

/** Each value is absent when the program has none. The tile then does not show. */
export interface TeamTiles {
  waiting?: number;
  workTime?: number;
  tokens?: number;
  images?: number;
}
