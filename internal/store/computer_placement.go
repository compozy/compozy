package store

type ComputerPlacement struct {
	Reason         string `json:"reason"`
	Occupied       int    `json:"occupied"`
	Limit          int    `json:"limit"`
	FromComputer   string `json:"from_computer"`
	FromComputerID string `json:"from_computer_id,omitempty"`
	StartingCommit string `json:"starting_commit,omitempty"`
	FetchFailed    bool   `json:"fetch_failed,omitempty"`
	Pressure       string `json:"pressure,omitempty"`
	Computer       string `json:"computer,omitempty"`
}
