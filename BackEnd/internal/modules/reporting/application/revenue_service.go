package application

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/shopspring/decimal"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
)

// RevenueReportParams defines inputs for GET /api/v1/reports/revenue.
type RevenueReportParams struct {
	From    string
	To      string
	GroupBy string
}

// ExportReportParams defines inputs for POST /api/v1/reports/exports.
type ExportReportParams struct {
	ReportType string
	From       string
	To         string
	GroupBy    string
	Period     string
}

// ExportReportResult contains the generated CSV bytes and download filename.
type ExportReportResult struct {
	Filename    string
	ContentType string
	Data        []byte
	RowCount    int
}

// GetRevenueReport computes realized net revenue (payment_allocations + invoice_payments - refunds)
// over [from, to] in hotel_settings.timezone (`report.read`).
func (s *Service) GetRevenueReport(ctx context.Context, actor auth.Principal, params RevenueReportParams) (domain.RevenueReport, error) {
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "report.read"); err != nil {
			return domain.RevenueReport{}, err
		}
	}

	groupBy := strings.ToLower(strings.TrimSpace(params.GroupBy))
	if groupBy == "" {
		groupBy = domain.GroupByDay
	}
	if !domain.IsValidRevenueGroupBy(groupBy) {
		return domain.RevenueReport{}, apperror.Validation("invalid revenue report parameters", apperror.FieldError{
			Field:   "groupBy",
			Message: "must be one of day, month, quarter, year",
		})
	}

	fromDate, toDate, err := parseReportDateRange(params.From, params.To)
	if err != nil {
		return domain.RevenueReport{}, err
	}

	loc, currency, err := s.hotelLocationAndCurrency(ctx)
	if err != nil {
		return domain.RevenueReport{}, err
	}

	fromTS := time.Date(fromDate.Year(), fromDate.Month(), fromDate.Day(), 0, 0, 0, 0, loc)
	toExclusiveTS := time.Date(toDate.Year(), toDate.Month(), toDate.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)

	buckets, err := s.repo.QueryRevenueBuckets(ctx, fromTS, toExclusiveTS, loc.String(), groupBy)
	if err != nil {
		return domain.RevenueReport{}, err
	}

	totalGross := decimal.Zero
	totalRefunds := decimal.Zero
	totalFaceValue := decimal.Zero
	totalChannel := domain.ChannelRevenue{
		Wallet:       decimal.Zero,
		SePay:        decimal.Zero,
		Cash:         decimal.Zero,
		BankTransfer: decimal.Zero,
	}

	for _, b := range buckets {
		totalGross = totalGross.Add(b.GrossCollected)
		totalRefunds = totalRefunds.Add(b.Refunds)
		totalFaceValue = totalFaceValue.Add(b.BookingFaceValue)
		totalChannel.Wallet = totalChannel.Wallet.Add(b.ByChannel.Wallet)
		totalChannel.SePay = totalChannel.SePay.Add(b.ByChannel.SePay)
		totalChannel.Cash = totalChannel.Cash.Add(b.ByChannel.Cash)
		totalChannel.BankTransfer = totalChannel.BankTransfer.Add(b.ByChannel.BankTransfer)
	}

	return domain.RevenueReport{
		From:             fromDate.Format("2006-01-02"),
		To:               toDate.Format("2006-01-02"),
		GroupBy:          groupBy,
		Timezone:         loc.String(),
		Currency:         currency,
		GrossCollected:   totalGross,
		Refunds:          totalRefunds,
		NetRevenue:       totalGross.Sub(totalRefunds),
		BookingFaceValue: totalFaceValue,
		ByChannel:        totalChannel,
		Breakdown:        buckets,
	}, nil
}

// ExportReportCSV generates a bounded synchronous CSV export (with UTF-8 BOM and CSV-injection protection)
// and appends an audit event (`report.export`).
func (s *Service) ExportReportCSV(ctx context.Context, actor auth.Principal, params ExportReportParams) (ExportReportResult, error) {
	if s.authz != nil {
		if err := s.authz.Authorize(ctx, actor, "report.export"); err != nil {
			return ExportReportResult{}, err
		}
	}

	reportType := strings.ToLower(strings.TrimSpace(params.ReportType))
	if !domain.IsValidExportType(reportType) {
		return ExportReportResult{}, apperror.Validation("invalid export parameters", apperror.FieldError{
			Field:   "reportType",
			Message: "must be revenue or occupancy",
		})
	}

	fromDate, toDate, err := parseReportDateRange(params.From, params.To)
	if err != nil {
		return ExportReportResult{}, err
	}
	fromStr := fromDate.Format("2006-01-02")
	toStr := toDate.Format("2006-01-02")

	var (
		csvBytes []byte
		rowCount int
	)

	switch reportType {
	case domain.ExportTypeRevenue:
		groupBy := strings.ToLower(strings.TrimSpace(params.GroupBy))
		if groupBy == "" {
			groupBy = domain.GroupByDay
		}
		if !domain.IsValidRevenueGroupBy(groupBy) {
			return ExportReportResult{}, apperror.Validation("invalid export parameters", apperror.FieldError{
				Field:   "groupBy",
				Message: "must be one of day, month, quarter, year",
			})
		}
		loc, currency, err := s.hotelLocationAndCurrency(ctx)
		if err != nil {
			return ExportReportResult{}, err
		}
		fromTS := time.Date(fromDate.Year(), fromDate.Month(), fromDate.Day(), 0, 0, 0, 0, loc)
		toExclusiveTS := time.Date(toDate.Year(), toDate.Month(), toDate.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, 1)
		buckets, err := s.repo.QueryRevenueBuckets(ctx, fromTS, toExclusiveTS, loc.String(), groupBy)
		if err != nil {
			return ExportReportResult{}, err
		}
		rep := assembleRevenueReport(fromStr, toStr, groupBy, loc.String(), currency, buckets)
		csvBytes, err = domain.RenderRevenueCSV(rep)
		if err != nil {
			return ExportReportResult{}, err
		}
		rowCount = len(rep.Breakdown)

	case domain.ExportTypeOccupancy:
		period := strings.ToLower(strings.TrimSpace(params.Period))
		if period == "" {
			period = domain.PeriodDaily
		}
		if !domain.IsValidOccupancyPeriod(period) {
			return ExportReportResult{}, apperror.Validation("invalid export parameters", apperror.FieldError{
				Field:   "period",
				Message: "must be one of daily, weekly, monthly, quarterly, yearly",
			})
		}
		loc, err := s.hotelLocation(ctx)
		if err != nil {
			return ExportReportResult{}, err
		}
		snapshots, err := s.repo.ListDailyOccupancySnapshots(ctx, fromDate, toDate)
		if err != nil {
			return ExportReportResult{}, err
		}
		totalOccupied, totalAvailable := 0, 0
		for _, snap := range snapshots {
			totalOccupied += snap.OccupiedRooms
			totalAvailable += snap.AvailableRooms
		}
		rep := domain.OccupancyReport{
			Period:                 period,
			From:                   fromStr,
			To:                     toStr,
			Timezone:               loc.String(),
			DateCount:              len(snapshots),
			TotalOccupiedRoomDays:  totalOccupied,
			TotalAvailableRoomDays: totalAvailable,
			AverageOccupancyRate:   domain.ComputeOccupancyRate(totalOccupied, totalAvailable),
			Buckets:                domain.AggregateOccupancyBuckets(period, snapshots),
			Days:                   snapshots,
		}
		csvBytes, err = domain.RenderOccupancyCSV(rep)
		if err != nil {
			return ExportReportResult{}, err
		}
		rowCount = len(snapshots)
	}

	if s.audit != nil {
		var actorID *uuid.UUID
		if actor.UserID != uuid.Nil {
			idCopy := actor.UserID
			actorID = &idCopy
		}
		if err := s.audit.Record(ctx, auditapp.AuditEntry{
			ActorUserID:   actorID,
			Action:        "reporting.export_generated",
			ResourceType:  "report_export",
			RequestID:     platformhttp.RequestIDUUIDFromContext(ctx),
			CorrelationID: platformhttp.CorrelationIDUUIDFromContext(ctx),
			AfterData: map[string]any{
				"report_type": reportType,
				"from":        fromStr,
				"to":          toStr,
				"row_count":   rowCount,
			},
		}); err != nil {
			return ExportReportResult{}, err
		}
	}

	return ExportReportResult{
		Filename:    fmt.Sprintf("%s-report-%s-to-%s.csv", reportType, fromStr, toStr),
		ContentType: "text/csv; charset=utf-8",
		Data:        csvBytes,
		RowCount:    rowCount,
	}, nil
}

func (s *Service) hotelLocationAndCurrency(ctx context.Context) (*time.Location, string, error) {
	tz := "Asia/Ho_Chi_Minh"
	currency := "VND"
	if s.settings != nil {
		settings, err := s.settings.GetSettings(ctx)
		if err != nil {
			return nil, "", err
		}
		if strings.TrimSpace(settings.Timezone) != "" {
			tz = strings.TrimSpace(settings.Timezone)
		}
		if strings.TrimSpace(settings.Currency) != "" {
			currency = strings.TrimSpace(settings.Currency)
		}
	}
	loc, err := time.LoadLocation(tz)
	if err != nil {
		loc = time.UTC
	}
	return loc, currency, nil
}

func assembleRevenueReport(fromStr, toStr, groupBy, tz, currency string, buckets []domain.RevenueBucket) domain.RevenueReport {
	totalGross := decimal.Zero
	totalRefunds := decimal.Zero
	totalFaceValue := decimal.Zero
	totalChannel := domain.ChannelRevenue{
		Wallet:       decimal.Zero,
		SePay:        decimal.Zero,
		Cash:         decimal.Zero,
		BankTransfer: decimal.Zero,
	}
	for _, b := range buckets {
		totalGross = totalGross.Add(b.GrossCollected)
		totalRefunds = totalRefunds.Add(b.Refunds)
		totalFaceValue = totalFaceValue.Add(b.BookingFaceValue)
		totalChannel.Wallet = totalChannel.Wallet.Add(b.ByChannel.Wallet)
		totalChannel.SePay = totalChannel.SePay.Add(b.ByChannel.SePay)
		totalChannel.Cash = totalChannel.Cash.Add(b.ByChannel.Cash)
		totalChannel.BankTransfer = totalChannel.BankTransfer.Add(b.ByChannel.BankTransfer)
	}
	return domain.RevenueReport{
		From:             fromStr,
		To:               toStr,
		GroupBy:          groupBy,
		Timezone:         tz,
		Currency:         currency,
		GrossCollected:   totalGross,
		Refunds:          totalRefunds,
		NetRevenue:       totalGross.Sub(totalRefunds),
		BookingFaceValue: totalFaceValue,
		ByChannel:        totalChannel,
		Breakdown:        buckets,
	}
}
