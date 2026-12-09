package cli

// Help text for the computer move commands. The generated CLI reference reads it.

const moveToComputerLong = "Move a session, with its conversation and its code, to another linked computer. " +
	"The branch, unpushed commits, staged changes and unstaged changes arrive without a push. " +
	"The CLI reads the preflight first, prints the target, the processes that stop and the warnings, " +
	"and asks once. " +
	"When the project is missing on the target, add --add-project to clone origin there. " +
	"When this session's kept worktree holds the branch on the target, the CLI shows that worktree's " +
	"release preview and asks to release it. " +
	"After the move, the copy on the source computer is archived and read-only. " +
	"Exit codes: 0 moved or accepted, 1 failed after start, 2 refused at preflight, 3 cancelled. " +
	"Use --computer to move a session that runs on another computer. " +
	"This is not session move, which only places a session in a folder."

const moveToComputerExample = `  # Move a session to devbox and wait until it runs there
  compozy session move-to-computer sess_abc --to devbox

  # Move a session from devbox back to this computer, with a first prompt
  compozy session move-to-computer sess_def --computer devbox --to local --message "Run the e2e suite"

  # Clone the project on the target when it is missing, and return at once
  compozy session move-to-computer sess_abc --to buildbox --add-project --yes --no-wait`

const moveStatusLong = "Read one computer move by its move id. " +
	"When this computer does not know the move, the controller reads the linked computers. " +
	"The read never adopts or drives the move."

const moveStatusExample = `  compozy session move-to-computer status mv_01JF8Q2Z7K4T --json`

const moveListLong = "List computer moves. --open lists the open moves on every reachable linked computer, " +
	"including moves that lost their controller. The controller column is this, other or none. " +
	"The list only reads."

const moveListExample = `  compozy session move-to-computer list --open`

const moveCancelLong = "Cancel a move before the source commits it. The session stays on its source computer " +
	"and becomes writable again. Processes that the move stopped do not restart. " +
	"After the commit, cancel returns move_committed and the move completes on the target."

const moveCancelExample = `  compozy session move-to-computer cancel mv_01JF8Q2Z7K4T`

const releaseCheckoutLong = "Remove the worktree that a moved session kept on its old computer. " +
	"The CLI always reads the release preview first: the path, the size, the files that the target " +
	"did not receive and the ignored items that are deleted too. It asks before it removes anything. " +
	"--preview prints the preview and changes nothing. When the worktree changed after the preview, " +
	"the CLI prints the fresh preview and asks again. The branch stays. " +
	"Use --computer for a worktree kept on another computer."

const releaseCheckoutExample = `  # Read the preview only
  compozy session release-checkout sess_abc --preview

  # Remove a worktree kept on devbox
  compozy session release-checkout sess_abc --computer devbox`
