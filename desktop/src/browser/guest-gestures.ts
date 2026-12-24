import { randomUUID } from "node:crypto";

const lifetime = 5000;

type Effect = "page" | "download";
export type Actor = "operator" | "agent";
type Report = (gesture: { gesture_id: string; document: string; foreground: boolean }) => void;

export interface PageCause {
  cause: "operator" | "agent" | "unknown";
  gesture_id?: string | undefined;
}

interface Gesture extends PageCause {
  at: number;
  used: Set<Effect>;
}

/**
 * Answers who caused an effect of a page. A press of the operator and an action of an agent are
 * valid for five seconds, once for each effect. The agent goes first, because that result is safe.
 */
export class GuestGestures {
  readonly #report: Report;
  #document = "";
  #operator: Gesture | undefined;
  #agent: Gesture | undefined;
  #agentActed = false;
  #approvedAt = 0;
  readonly #presses: Record<Actor, number> = { operator: 0, agent: 0 };

  constructor(report: Report) {
    this.#report = report;
  }

  get document(): string {
    return this.#document;
  }

  documentChanged(loader: string): void {
    if (loader === this.#document) return;
    this.#document = loader;
    this.#operator = undefined;
    this.#agent = undefined;
    this.#agentActed = false;
    this.#approvedAt = 0;
  }

  /** A press that goes to the page, or to a window that depends on it. */
  operatorPressed(foreground: boolean): void {
    this.#presses.operator++;
    const gesture_id = randomUUID();
    this.#operator = { cause: "operator", gesture_id, at: Date.now(), used: new Set() };
    this.#report({ gesture_id, document: this.#document, foreground });
  }

  /** `press` is set for a mouse button or a key, and not for its release or for another command. */
  agentActed(press = false): void {
    if (press) this.#presses.agent++;
    this.#agent = { cause: "agent", at: Date.now(), used: new Set() };
    this.#agentActed = true;
  }

  /**
   * Whether the operator pressed in the page a moment ago and the agent did nothing after it. The
   * answer does not use the gesture, because the page asks for a permission more than once.
   */
  get operatorActed(): boolean {
    if (!this.#operator || Date.now() - this.#operator.at >= lifetime) return false;
    return !this.#agent || this.#agent.at < this.#operator.at;
  }

  /** The number of presses of one actor. It tells if the actor acted after an earlier moment. */
  presses(actor: Actor): number {
    return this.#presses[actor];
  }

  /** The operator asked for the next download in the app's own menu. */
  approveDownload(): void {
    this.#approvedAt = Date.now();
  }

  /** The cause of an effect that occurs now. It uses the gesture. */
  claim(effect: Effect): PageCause {
    const now = Date.now();
    if (effect === "download") {
      const approved = now - this.#approvedAt < lifetime;
      this.#approvedAt = 0;
      if (approved) return { cause: "operator" };
      // A download can start long after its cause.
      if (this.#agentActed) return { cause: "agent" };
    }
    const recent = [this.#agent, this.#operator].find(
      gesture => gesture && now - gesture.at < lifetime
    );
    if (!recent || recent.used.has(effect)) return { cause: "unknown" };
    recent.used.add(effect);
    return { cause: recent.cause, gesture_id: recent.gesture_id };
  }
}
