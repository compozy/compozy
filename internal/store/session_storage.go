package store

// SessionStorageOutcome is the final result of the storage conversion of one session database.
type SessionStorageOutcome string

const (
	SessionStorageConverted SessionStorageOutcome = "converted"
	// SessionStorageFailed keeps a database in its old format because converted rows did not
	// give the original bytes.
	SessionStorageFailed SessionStorageOutcome = "failed"
)
