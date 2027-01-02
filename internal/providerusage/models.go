package providerusage

import "time"

type Envelope struct {
	KeychainSupported bool
	ProfileID         string
	Revision          uint64 // monotonic per profile within one daemon process
	GeneratedAt       time.Time
	Enabled           bool
	Tray              *TraySignal // nil when no known window
	Targets           []Snapshot  // resolver order; daemon catalog uses canonical provider IDs
}

type TraySignal struct {
	ProviderID  string
	WindowID    string
	Label       string // "Codex · Weekly"
	UsedPercent float64
	ResetsAt    *time.Time
	Severity    Severity // neutral | warning | exhausted
	Stale       bool
}

type Snapshot struct {
	collectedAt   time.Time
	ProviderID    string
	CollectorID   string // collector family when it differs from ProviderID (an alias); "" otherwise
	ProviderName  string
	Status        Status
	Source        *Source // nil before first success
	Account       *Account
	Pool          *PoolSummary
	Accounts      []PoolAccount
	Windows       []Window
	Balances      []Balance
	SpendCaps     []SpendCap
	Confidence    Confidence // exact | percent_only | estimated
	MeasuredAt    *time.Time // when the provider measured / we received accepted data
	CheckedAt     *time.Time // last attempt, success or failure
	NextRefreshAt *time.Time
	Refreshing    bool // a collection for this target is in flight
	Error         *UsageError

	// Only this envelope read confirmed the account identity.
	AccountVerified bool `json:"-"`
}

type Source struct {
	Kind  SourceKind // cli_rpc | oauth_http | api_key_http | acp_observed
	Label string     // "Codex app-server", "Claude Code OAuth", "OpenRouter API key"
}

type Account struct {
	Label string // email or org display name; display-only
	Plan  string // provider plan string, verbatim ("max_20x", "pro", "team")
}

type PoolSummary struct {
	State             PoolState
	AccountsTotal     int
	AccountsAvailable int
	ReopensAt         *time.Time
}

type PoolAccount struct {
	ID          string
	Label       string
	Plan        string
	State       PoolAccountState
	AvailableAt *time.Time
	Windows     []Window
	Balances    []Balance
	SpendCaps   []SpendCap
	MeasuredAt  *time.Time
	Error       *UsageError
}

type Window struct {
	ID              string     // stable per provider: "session", "weekly", "weekly_opus", "model:<slug>:weekly", "monthly"
	Label           string     // "Session", "Weekly", "Weekly · Opus"
	Kind            WindowKind // session | daily | weekly | monthly | model | other
	DurationSeconds *int64
	UsedPercent     *float64 // nil = unknown
	Used            *Amount  // optional raw counts when the provider reports them
	Limit           *Amount
	ResetsAt        *time.Time
	ResetText       string // provider text when no timestamp exists
}

type Amount struct {
	Value string // decimal string, no float rounding
	Unit  string // "USD", "CNY", "credits", "requests", "tokens"
}

type Balance struct {
	ID        string // "credits", "prepaid", "promo"
	Label     string
	Remaining Amount
	ExpiresAt *time.Time
}

type SpendCap struct {
	ID          string // "extra_usage", "key_limit", "monthly_budget"
	Label       string
	Used        Amount
	Limit       *Amount // nil = no cap reported (not "unlimited")
	UsedPercent *float64
	ResetsAt    *time.Time
	Enabled     *bool
}

type UsageError struct {
	Code       ErrorCode // see _dx.md Errors
	Message    string    // redacted, operator-readable
	Action     string    // "sign_in" | "allow_keychain" | "refresh" | "retry" | "configure" | ""
	RetryAfter *time.Time
}
