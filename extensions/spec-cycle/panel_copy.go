package speccycle

const (
	buildingLabel = "Building"
	reviewerLabel = "Reviewer"
	successTone   = "success"
)

// Concept explanations that the host shows as a (?) beside each visualization title.
// Live status never goes into these sentences.
const (
	progressHelp = "Work moves through six stages from Spec to Ship. Select a stage or a fix chip " +
		"to see what happened there."
	pathHelp  = "Shows which parts wait on earlier ones, so you can see what sets the finish time."
	usageHelp = "AI token usage across building, reviewing and coordinating this run."
	partsHelp = "Work is split into smaller parts. Arrows show which parts wait on earlier ones " +
		"before they can start."
	timelineHelp = "Shows each session on one shared clock. Drag the slider or press Play to replay " +
		"earlier rounds."
	historyHelp  = "A story of completed steps and fixes, newest last. Select a line for details."
	rightNowHelp = "Parts that are being built or reviewed right now, and stops that wait for you."
	landedHelp   = "Each finished part lands on the shared branch in order, as one commit. " +
		"Select a row to inspect it."
	overlapHelp = "Shows which parts changed the same files in parallel. Marked lines are the ones " +
		"the conductor combines."
	reviewCycleHelp = "Reviewers check the combined changes, the conductor sends issues back for a fix, " +
		"and reviewers verify every fix before shipping."
	findingsHelp = "Select a reviewer to filter their notes. When two reviewers flag the same spot, " +
		"the finding is marked as Both agree."
	mergeHelp = "Shows how close the combined changes are to merging once checks, reviews and " +
		"product journeys pass."
	checksHelp   = "Tests and build checks that run on the combined work. Bars show timing on a shared clock."
	journeysHelp = "End-to-end checks that walk through real user flows before shipping."
	botsHelp     = "Automated review tools that inspect the pull request before merging."
)
