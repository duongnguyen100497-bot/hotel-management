package application

import (
	"context"
	"strings"
	"time"

	"github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
)

// ReturningCustomersParams defines inputs for GET /api/v1/reports/returning-customers.
type ReturningCustomersParams struct {
	Period     string
	AnchorDate string
	Year       *int
	Month      *int
	Quarter    *int
}

// GetReturningCustomersReport computes returning customer cohort metrics (`report.read`).
func (s *Service) GetReturningCustomersReport(ctx context.Context, actor auth.Principal, params ReturningCustomersParams) (domain.ReturningCustomersReport, error) {
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "report.read"); err != nil {
			return domain.ReturningCustomersReport{}, err
		}
	}

	period := strings.ToLower(strings.TrimSpace(params.Period))
	if period == "" {
		period = domain.PeriodMonthly
	}
	if !domain.IsValidCohortPeriod(period) {
		return domain.ReturningCustomersReport{}, apperror.Validation("invalid returning customers parameters", apperror.FieldError{
			Field:   "period",
			Message: "must be one of weekly, monthly, quarterly, yearly",
		})
	}

	loc, err := s.hotelLocation(ctx)
	if err != nil {
		return domain.ReturningCustomersReport{}, err
	}

	windowStart, windowEndExclusive, err := resolveCohortWindow(period, params, s.clk.Now().In(loc), loc)
	if err != nil {
		return domain.ReturningCustomersReport{}, err
	}

	returningCount, totalActive, err := s.repo.QueryReturningCustomers(ctx, period, windowStart, windowEndExclusive)
	if err != nil {
		return domain.ReturningCustomersReport{}, err
	}

	return domain.ReturningCustomersReport{
		Period:                   period,
		WindowStart:              windowStart.Format("2006-01-02"),
		WindowEnd:                windowEndExclusive.AddDate(0, 0, -1).Format("2006-01-02"),
		Timezone:                 loc.String(),
		ReturningCustomerCount:   returningCount,
		TotalActivePaidCustomers: totalActive,
		ReturningRate:            domain.ComputeReturningRate(returningCount, totalActive),
		CohortDefinitionNote:     domain.CohortDefinitionNote,
	}, nil
}

func resolveCohortWindow(period string, params ReturningCustomersParams, nowLocal time.Time, loc *time.Location) (time.Time, time.Time, error) {
	anchor := dateOnlyIn(nowLocal, loc)
	if strings.TrimSpace(params.AnchorDate) != "" {
		parsed, err := time.Parse("2006-01-02", strings.TrimSpace(params.AnchorDate))
		if err != nil {
			return time.Time{}, time.Time{}, apperror.Validation("invalid anchorDate", apperror.FieldError{
				Field:   "anchorDate",
				Message: "must be a valid YYYY-MM-DD date",
			})
		}
		anchor = time.Date(parsed.Year(), parsed.Month(), parsed.Day(), 0, 0, 0, 0, loc)
	}

	switch period {
	case domain.PeriodWeekly:
		endExcl := anchor.AddDate(0, 0, 1)
		start := endExcl.AddDate(0, 0, -7)
		return start, endExcl, nil

	case domain.PeriodMonthly:
		year := anchor.Year()
		month := int(anchor.Month())
		if params.Year != nil {
			if *params.Year < 2000 || *params.Year > 2100 {
				return time.Time{}, time.Time{}, apperror.Validation("invalid year", apperror.FieldError{Field: "year", Message: "must be between 2000 and 2100"})
			}
			year = *params.Year
		}
		if params.Month != nil {
			if *params.Month < 1 || *params.Month > 12 {
				return time.Time{}, time.Time{}, apperror.Validation("invalid month", apperror.FieldError{Field: "month", Message: "must be between 1 and 12"})
			}
			month = *params.Month
		}
		start := time.Date(year, time.Month(month), 1, 0, 0, 0, 0, loc)
		return start, start.AddDate(0, 1, 0), nil

	case domain.PeriodQuarterly:
		year := anchor.Year()
		quarter := (int(anchor.Month())-1)/3 + 1
		if params.Year != nil {
			if *params.Year < 2000 || *params.Year > 2100 {
				return time.Time{}, time.Time{}, apperror.Validation("invalid year", apperror.FieldError{Field: "year", Message: "must be between 2000 and 2100"})
			}
			year = *params.Year
		}
		if params.Quarter != nil {
			if *params.Quarter < 1 || *params.Quarter > 4 {
				return time.Time{}, time.Time{}, apperror.Validation("invalid quarter", apperror.FieldError{Field: "quarter", Message: "must be between 1 and 4"})
			}
			quarter = *params.Quarter
		}
		startMonth := time.Month((quarter-1)*3 + 1)
		start := time.Date(year, startMonth, 1, 0, 0, 0, 0, loc)
		return start, start.AddDate(0, 3, 0), nil

	case domain.PeriodYearly:
		year := anchor.Year()
		if params.Year != nil {
			if *params.Year < 2000 || *params.Year > 2100 {
				return time.Time{}, time.Time{}, apperror.Validation("invalid year", apperror.FieldError{Field: "year", Message: "must be between 2000 and 2100"})
			}
			year = *params.Year
		}
		start := time.Date(year, time.January, 1, 0, 0, 0, 0, loc)
		return start, start.AddDate(1, 0, 0), nil

	default:
		return time.Time{}, time.Time{}, apperror.Validation("invalid period")
	}
}
