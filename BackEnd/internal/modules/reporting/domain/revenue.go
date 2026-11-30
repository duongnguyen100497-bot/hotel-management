package domain

import (
	"bytes"
	"encoding/csv"
	"strconv"
	"strings"

	"github.com/shopspring/decimal"
)

const (
	GroupByDay     = "day"
	GroupByMonth   = "month"
	GroupByQuarter = "quarter"
	GroupByYear    = "year"

	ExportTypeRevenue   = "revenue"
	ExportTypeOccupancy = "occupancy"
)

var utf8BOM = []byte{0xEF, 0xBB, 0xBF}

// IsValidRevenueGroupBy reports whether groupBy is an allowed revenue aggregation bucket.
func IsValidRevenueGroupBy(groupBy string) bool {
	switch strings.ToLower(strings.TrimSpace(groupBy)) {
	case GroupByDay, GroupByMonth, GroupByQuarter, GroupByYear:
		return true
	default:
		return false
	}
}

// IsValidExportType reports whether reportType is supported for synchronous CSV export.
func IsValidExportType(reportType string) bool {
	switch strings.ToLower(strings.TrimSpace(reportType)) {
	case ExportTypeRevenue, ExportTypeOccupancy:
		return true
	default:
		return false
	}
}

// ChannelRevenue breaks down collected revenue by settlement channel.
type ChannelRevenue struct {
	Wallet       decimal.Decimal `json:"wallet"`
	SePay        decimal.Decimal `json:"sepay"`
	Cash         decimal.Decimal `json:"cash"`
	BankTransfer decimal.Decimal `json:"bankTransfer"`
}

// RevenueBucket represents net revenue metrics for one grouped time bucket.
type RevenueBucket struct {
	PeriodKey        string          `json:"periodKey"`
	GrossCollected   decimal.Decimal `json:"grossCollected"`
	Refunds          decimal.Decimal `json:"refunds"`
	NetRevenue       decimal.Decimal `json:"netRevenue"`
	BookingFaceValue decimal.Decimal `json:"bookingFaceValue"`
	ByChannel        ChannelRevenue  `json:"byChannel"`
}

// RevenueReport is the response model for GET /api/v1/reports/revenue.
type RevenueReport struct {
	From             string          `json:"from"`
	To               string          `json:"to"`
	GroupBy          string          `json:"groupBy"`
	Timezone         string          `json:"timezone"`
	Currency         string          `json:"currency"`
	GrossCollected   decimal.Decimal `json:"grossCollected"`
	Refunds          decimal.Decimal `json:"refunds"`
	NetRevenue       decimal.Decimal `json:"netRevenue"`
	BookingFaceValue decimal.Decimal `json:"bookingFaceValue"`
	ByChannel        ChannelRevenue  `json:"byChannel"`
	Breakdown        []RevenueBucket `json:"breakdown"`
}

// SanitizeCSVCell neutralizes spreadsheet formula injection (CSV injection) for free-form cells
// beginning with '=', '+', '-', '@', tab, or carriage return. Pure numeric values (including negative
// decimals like "-500000.00") are preserved untouched.
func SanitizeCSVCell(value string) string {
	if value == "" {
		return ""
	}
	if _, err := decimal.NewFromString(value); err == nil {
		return value
	}
	switch value[0] {
	case '=', '+', '-', '@', '\t', '\r':
		return "'" + value
	default:
		return value
	}
}

// RenderRevenueCSV serializes a RevenueReport to UTF-8 BOM CSV bytes.
func RenderRevenueCSV(rep RevenueReport) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write(utf8BOM)
	w := csv.NewWriter(&buf)

	headers := []string{
		"period",
		"gross_collected",
		"refunds",
		"net_revenue",
		"booking_face_value",
		"wallet",
		"sepay",
		"cash",
		"bank_transfer",
		"currency",
	}
	if err := w.Write(headers); err != nil {
		return nil, err
	}

	for _, b := range rep.Breakdown {
		row := []string{
			SanitizeCSVCell(b.PeriodKey),
			b.GrossCollected.StringFixed(2),
			b.Refunds.StringFixed(2),
			b.NetRevenue.StringFixed(2),
			b.BookingFaceValue.StringFixed(2),
			b.ByChannel.Wallet.StringFixed(2),
			b.ByChannel.SePay.StringFixed(2),
			b.ByChannel.Cash.StringFixed(2),
			b.ByChannel.BankTransfer.StringFixed(2),
			SanitizeCSVCell(rep.Currency),
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}

	totalRow := []string{
		"TOTAL",
		rep.GrossCollected.StringFixed(2),
		rep.Refunds.StringFixed(2),
		rep.NetRevenue.StringFixed(2),
		rep.BookingFaceValue.StringFixed(2),
		rep.ByChannel.Wallet.StringFixed(2),
		rep.ByChannel.SePay.StringFixed(2),
		rep.ByChannel.Cash.StringFixed(2),
		rep.ByChannel.BankTransfer.StringFixed(2),
		SanitizeCSVCell(rep.Currency),
	}
	if err := w.Write(totalRow); err != nil {
		return nil, err
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// RenderOccupancyCSV serializes an OccupancyReport to UTF-8 BOM CSV bytes.
func RenderOccupancyCSV(rep OccupancyReport) ([]byte, error) {
	var buf bytes.Buffer
	buf.Write(utf8BOM)
	w := csv.NewWriter(&buf)

	headers := []string{
		"business_date",
		"total_rooms",
		"maintenance_rooms",
		"available_rooms",
		"occupied_rooms",
		"occupancy_rate",
		"is_backfilled",
	}
	if err := w.Write(headers); err != nil {
		return nil, err
	}

	for _, d := range rep.Days {
		row := []string{
			SanitizeCSVCell(d.BusinessDate),
			strconv.Itoa(d.TotalRooms),
			strconv.Itoa(d.MaintenanceRooms),
			strconv.Itoa(d.AvailableRooms),
			strconv.Itoa(d.OccupiedRooms),
			d.OccupancyRate.StringFixed(4),
			strconv.FormatBool(d.IsBackfilled),
		}
		if err := w.Write(row); err != nil {
			return nil, err
		}
	}

	totalRow := []string{
		"TOTAL",
		"",
		"",
		strconv.Itoa(rep.TotalAvailableRoomDays),
		strconv.Itoa(rep.TotalOccupiedRoomDays),
		rep.AverageOccupancyRate.StringFixed(4),
		"",
	}
	if err := w.Write(totalRow); err != nil {
		return nil, err
	}

	w.Flush()
	if err := w.Error(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}
