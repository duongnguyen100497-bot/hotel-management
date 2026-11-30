package domain

import (
	"strings"

	"github.com/shopspring/decimal"
)

const CohortDefinitionNote = "Cohort assigns each eligible paid booking event (collapsing a booking_group into 1 event) to its creation timestamp (bookings.created_at) in hotel timezone. Paid gate requires net settled amount (payment_allocations + invoice_payments - refunds) > 0 and excludes fully cancelled/expired events. Late payment in a later period retroactively updates the creation-period cohort."

// IsValidCohortPeriod reports whether period is an allowed returning-customer cohort period.
func IsValidCohortPeriod(period string) bool {
	switch strings.ToLower(strings.TrimSpace(period)) {
	case PeriodWeekly, PeriodMonthly, PeriodQuarterly, PeriodYearly:
		return true
	default:
		return false
	}
}

// ReturningCustomersReport is the response model for GET /api/v1/reports/returning-customers.
type ReturningCustomersReport struct {
	Period                   string          `json:"period"`
	WindowStart              string          `json:"windowStart"`
	WindowEnd                string          `json:"windowEnd"`
	Timezone                 string          `json:"timezone"`
	ReturningCustomerCount   int             `json:"returningCustomerCount"`
	TotalActivePaidCustomers int             `json:"totalActivePaidCustomers"`
	ReturningRate            decimal.Decimal `json:"returningRate"`
	CohortDefinitionNote     string          `json:"cohortDefinitionNote"`
}

// ComputeReturningRate returns returning / total rounded to 4 decimal places, or 0 when total <= 0.
func ComputeReturningRate(returningCount, totalActive int) decimal.Decimal {
	if totalActive <= 0 || returningCount <= 0 {
		return decimal.Zero
	}
	return decimal.NewFromInt(int64(returningCount)).DivRound(decimal.NewFromInt(int64(totalActive)), 4)
}
