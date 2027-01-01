package store

type ProjectClone struct {
	RepositoryKey string
	CloneID       string
	StagingPath   string
	FinalPath     string
	State         string
}
