package sessiondb

type sessionWriteKind int

const (
	sessionWriteEvent sessionWriteKind = iota + 1
	sessionWriteEventIfAbsent
	sessionWriteEventBatch
	sessionWriteEventBatchIfAbsent
	sessionWriteUsage
	sessionWriteHookRun
	sessionWriteArchive
	sessionWriteConversationRewindBaselineRefresh
	sessionWriteConversationRewind
	sessionWriteClear
	sessionWriteComponentClaim
	sessionWriteComponentFinalize
)
