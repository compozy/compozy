/** Words for generated volume. Every family has a real subject, and its children split the work. */
import type { Species } from "../contract";

export interface Subject {
  leader: string;
  /** Goes into the child titles, so a child reads as a part of its family. */
  noun: string;
  project: string;
}

export const SUBJECTS: readonly Subject[] = [
  { leader: "Ship PIX refunds", noun: "PIX refund", project: "checkout-web" },
  { leader: "Migrate to ledger v2", noun: "ledger", project: "payments-platform" },
  { leader: "Tune fraud scores", noun: "fraud score", project: "risk-engine" },
  { leader: "Rebuild the docs search", noun: "docs search", project: "docs-site" },
  { leader: "Plan the January launch", noun: "launch page", project: "launch-hq" },
  { leader: "Rotate the PSP keys", noun: "PSP key", project: "platform-infra" },
  { leader: "Add installments", noun: "installment", project: "checkout-web" },
  { leader: "Retry SPEI webhooks", noun: "SPEI webhook", project: "payments-platform" },
  { leader: "Backtest disputes", noun: "dispute model", project: "risk-engine" },
  { leader: "Translate the help center", noun: "help center", project: "docs-site" },
  { leader: "Refresh the pricing page", noun: "pricing", project: "launch-hq" },
  { leader: "Cut the CI time", noun: "CI cache", project: "platform-infra" },
  { leader: "Speed up the cart", noun: "cart", project: "checkout-web" },
  { leader: "Close the December books", noun: "settlement", project: "payments-platform" },
  { leader: "Block stolen cards", noun: "card velocity", project: "risk-engine" },
  { leader: "Document the public API", noun: "API reference", project: "docs-site" },
  { leader: "Launch the partner program", noun: "partner portal", project: "launch-hq" },
  { leader: "Upgrade Postgres", noun: "Postgres", project: "platform-infra" },
  { leader: "Redesign the receipts", noun: "receipt", project: "checkout-web" },
  { leader: "Split the payout service", noun: "payout", project: "payments-platform" },
  { leader: "Explain risk decisions", noun: "risk report", project: "risk-engine" },
  { leader: "Record the onboarding tour", noun: "onboarding", project: "docs-site" },
  { leader: "Prepare the changelog", noun: "changelog", project: "launch-hq" },
  { leader: "Harden the login", noun: "login", project: "platform-infra" },
  { leader: "Support Apple Pay", noun: "Apple Pay", project: "checkout-web" },
  { leader: "Reconcile bank files", noun: "bank file", project: "payments-platform" },
  { leader: "Label the chargebacks", noun: "chargeback", project: "risk-engine" },
  { leader: "Move to the new theme", noun: "theme", project: "docs-site" },
  { leader: "Run the referral test", noun: "referral", project: "launch-hq" },
  { leader: "Trim the cloud bill", noun: "cloud cost", project: "platform-infra" },
  { leader: "Fix the address form", noun: "address form", project: "checkout-web" },
  { leader: "Ship multi-currency", noun: "currency", project: "payments-platform" },
  { leader: "Detect fake accounts", noun: "signup check", project: "risk-engine" },
  { leader: "Write the SDK guides", noun: "SDK guide", project: "docs-site" },
  { leader: "Build the demo store", noun: "demo store", project: "launch-hq" },
  { leader: "Test the backups", noun: "backup", project: "platform-infra" },
  { leader: "Save cards safely", noun: "saved card", project: "checkout-web" },
  { leader: "Archive old invoices", noun: "invoice", project: "payments-platform" },
  { leader: "Review the KYC flow", noun: "KYC", project: "risk-engine" },
  { leader: "Clean the image library", noun: "image", project: "docs-site" },
  { leader: "Open the Mexico store", noun: "Mexico store", project: "launch-hq" },
  { leader: "Move to arm64", noun: "arm64 build", project: "platform-infra" },
  { leader: "Shorten the checkout", noun: "guest checkout", project: "checkout-web" },
  { leader: "Automate the payroll", noun: "payroll", project: "payments-platform" },
  { leader: "Map the money mules", noun: "mule account", project: "risk-engine" },
  { leader: "Rewrite the tutorials", noun: "tutorial", project: "docs-site" },
  { leader: "Plan the meetup", noun: "meetup", project: "launch-hq" },
  { leader: "Replace the queue", noun: "queue", project: "platform-infra" },
  { leader: "Add gift cards", noun: "gift card", project: "checkout-web" },
  { leader: "Sync the tax rates", noun: "tax rate", project: "payments-platform" },
];

export interface Task {
  title: (noun: string) => string;
  activity: string;
}

export const TASKS: readonly Task[] = [
  { title: noun => `Write ${noun} tests`, activity: "Runs the new tests, 18 of 26" },
  { title: noun => `Review the ${noun} diff`, activity: "Reads 14 changed files" },
  { title: noun => `Map the ${noun} code`, activity: "Follows the calls from the route" },
  { title: noun => `Draft the ${noun} copy`, activity: "Writes the second version" },
  { title: noun => `Check ${noun} logs`, activity: "Reads the errors of the last hour" },
  { title: noun => `Fix the ${noun} types`, activity: "Repairs 6 type errors" },
  { title: noun => `Profile the ${noun} path`, activity: "Records a trace of the slow call" },
  { title: noun => `Seed ${noun} data`, activity: "Inserts 5,000 rows" },
  { title: noun => `Watch ${noun} alerts`, activity: "No alert in 22 minutes" },
  { title: noun => `Port the ${noun} hooks`, activity: "Moves the last two hooks" },
  { title: noun => `Capture ${noun} screens`, activity: "Saves the mobile sizes" },
  { title: noun => `Update ${noun} docs`, activity: "Edits the setup page" },
  { title: noun => `Compare ${noun} totals`, activity: "Finds a gap of 3 rows" },
  { title: noun => `Clean ${noun} flags`, activity: "Removes an old flag" },
  { title: noun => `Simulate ${noun} load`, activity: "Sends 400 requests a second" },
  { title: noun => `Stage the ${noun} change`, activity: "Deploys to staging" },
  { title: noun => `Rehearse the ${noun} rollback`, activity: "Restores the last version" },
  { title: noun => `Split the ${noun} module`, activity: "Moves 4 functions" },
];

export interface Question {
  activity: string;
  question: string;
  /** For a question that "Allow" and "Not now" do not answer. */
  answers?: readonly [string, string];
  /** Set when the question names a provider, so the session that asks it runs on that provider. */
  provider?: string;
  species?: Species;
}

export const QUESTIONS: readonly Question[] = [
  { activity: "Asks to run a migration", question: "Can I run the migration on staging?" },
  {
    activity: "Asks for a choice",
    question: "Retry 3 times or 5 times?",
    answers: ["3 times", "5 times"],
  },
  { activity: "Asks to install a package", question: "Can I install this package?" },
  { activity: "Asks to push a branch", question: "Can I push and open the pull request?" },
  {
    activity: "Needs a new sign-in",
    question: "Codex signed out. Can you sign in again?",
    answers: ["Sign in", "Not now"],
    provider: "codex",
    species: "monster",
  },
  {
    activity: "Asks for a review",
    question: "Is this copy ready to publish?",
    answers: ["Publish", "Not yet"],
  },
  { activity: "Asks to delete files", question: "Can I delete the old exports folder?" },
];

export const FAILURES: readonly string[] = [
  "The build stopped: out of memory",
  "The provider did not answer",
  "The migration failed at step 4",
];

/** Sessions that a person starts for one job, with no children. */
export const SOLO_JOBS: readonly (readonly [title: string, activity: string, project: string])[] = [
  ["Raise the Brazil canary", "Watches 20% of the traffic", "checkout-web"],
  ["Answer issue 2417", "Reproduces the bug", "checkout-web"],
  ["Rename the retry option", "Updates 9 call sites", "payments-platform"],
  ["Find the slow query", "Reads the query plan", "payments-platform"],
  ["Sort the dispute archive", "Moves the 2024 files", "risk-engine"],
  ["Explain the score drop", "Compares two weeks", "risk-engine"],
  ["Crop the hero images", "Exports 12 sizes", "docs-site"],
  ["Fix the footer links", "Opens each page", "docs-site"],
  ["Draft the partner email", "Writes a shorter version", "launch-hq"],
  ["List the launch risks", "Reads the last three plans", "launch-hq"],
  ["Renew the certificates", "Checks 8 domains", "platform-infra"],
  ["Free disk space", "Finds old build folders", "platform-infra"],
  ["Bump React", "Reads the changelog", "checkout-web"],
  ["Trace the double charge", "Follows one payment", "payments-platform"],
  ["Count the false alarms", "Groups them by country", "risk-engine"],
  ["Update the logo", "Replaces 6 files", "docs-site"],
  ["Plan the webinar", "Sketches the agenda", "launch-hq"],
  ["Silence the noisy alert", "Tests a new limit", "platform-infra"],
  ["Try the new card input", "Builds a small demo", "checkout-web"],
  ["Export the tax report", "Formats the columns", "payments-platform"],
  ["Read the fraud paper", "Writes five notes", "risk-engine"],
  ["Shorten the quickstart", "Cuts two steps", "docs-site"],
  ["Pick the launch date", "Checks the holidays", "launch-hq"],
  ["Pin the base images", "Reads the digests", "platform-infra"],
  ["Test the coupon field", "Tries 30 codes", "checkout-web"],
  ["Match the bank fees", "Reads the statement", "payments-platform"],
  ["Clean the training set", "Drops duplicate rows", "risk-engine"],
  ["Fix the code samples", "Runs each sample", "docs-site"],
  ["Collect the quotes", "Reads the interviews", "launch-hq"],
  ["Rotate the logs", "Changes the schedule", "platform-infra"],
  ["Lower the bundle size", "Splits the vendor file", "checkout-web"],
  ["Merge the duplicate payees", "Compares the names", "payments-platform"],
  ["Plot the approval rate", "Draws the last quarter", "risk-engine"],
  ["Check the reading level", "Marks long sentences", "docs-site"],
  ["Book the demo slots", "Compares the calendars", "launch-hq"],
  ["Audit the SSH keys", "Finds two unused keys", "platform-infra"],
  ["Fix the zoom on phones", "Opens the page at 390 px", "checkout-web"],
  ["Round the totals", "Checks the half cents", "payments-platform"],
  ["Name the risk levels", "Lists the old names", "risk-engine"],
  ["Index the videos", "Writes the timestamps", "docs-site"],
  ["Rank the feature requests", "Reads 64 requests", "launch-hq"],
  ["Restart the build queue", "Waits for two jobs", "platform-infra"],
  ["Remove the old banner", "Deletes the component", "checkout-web"],
  ["Check the refund limit", "Reads the bank rules", "payments-platform"],
  ["Sample 200 disputes", "Picks them by country", "risk-engine"],
  ["Add alt text", "Describes 40 images", "docs-site"],
  ["Prepare the press kit", "Collects the logos", "launch-hq"],
  ["Move the cron jobs", "Copies the schedule", "platform-infra"],
];
