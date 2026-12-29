package agentinstance

import (
	"errors"
	"math"
	"math/big"
	"time"
)

const GlobalBudgetScope = "global"

type MonthlyBudgetLimits struct {
	Tokens int64   `json:"tokens"`
	USD    float64 `json:"usd"`
}

func (l MonthlyBudgetLimits) Validate() error {
	if l.Tokens < 0 || l.USD < 0 || math.IsNaN(l.USD) || math.IsInf(l.USD, 0) {
		return errors.New("agentinstance: monthly limits must be finite and non-negative")
	}
	return nil
}

func (l MonthlyBudgetLimits) Enabled() bool { return l.Tokens > 0 || l.USD > 0 }

type MonthlyBudgetStatus struct {
	Limits           MonthlyBudgetLimits
	Month            string
	UsedTokens       int64
	UsedUSD          float64
	HasUnpricedUsage bool
	Paused           bool
	Resumed          bool
	Notified         bool
}

type MonthlyBudgetAssessment struct{ Warn, Exhausted bool }

// BudgetMonth uses calendar dates, including months with a daylight saving change.
func BudgetMonth(at time.Time) string { return budgetMonthIn(at, time.Local) }

func budgetMonthIn(at time.Time, zone *time.Location) string { return at.In(zone).Format("2006-01") }

// EvaluateMonthlyBudget compares exact known costs. Missing prices do not imply exhaustion.
func EvaluateMonthlyBudget(l MonthlyBudgetLimits, used DailyBudgetUsage) (MonthlyBudgetAssessment, error) {
	var result MonthlyBudgetAssessment
	if err := l.Validate(); err != nil {
		return result, err
	}
	if err := used.Validate(); err != nil {
		return result, err
	}
	if l.Tokens > 0 {
		result.Warn = used.Tokens >= l.Tokens-l.Tokens/5
		result.Exhausted = used.Tokens >= l.Tokens
	}
	if l.USD > 0 && used.USD != nil {
		limit := decimalUSD(l.USD)
		result.Warn = result.Warn || used.USD.Cmp(new(big.Rat).Mul(limit, big.NewRat(4, 5))) >= 0
		result.Exhausted = result.Exhausted || used.USD.Cmp(limit) >= 0
	}
	return result, nil
}
