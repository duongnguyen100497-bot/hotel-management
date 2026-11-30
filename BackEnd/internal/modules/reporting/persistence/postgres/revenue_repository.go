package postgres

import (
	"context"
	"fmt"
	"time"

	"github.com/shopspring/decimal"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
)

// QueryRevenueBuckets computes realized cash-in revenue (payment_allocations + invoice_payments - refunds)
// and reference booking_face_value grouped by day/month/quarter/year in the hotel timezone.
func (r *Repository) QueryRevenueBuckets(
	ctx context.Context,
	fromTS, toExclusiveTS time.Time,
	timezone string,
	groupBy string,
) ([]domain.RevenueBucket, error) {
	bucketExpr := bucketSQLExpr(groupBy)
	sqlText := fmt.Sprintf(`
WITH collected AS (
    SELECT
        %s AS period_key,
        CASE WHEN pa.source = 'wallet' THEN pa.amount ELSE 0 END AS wallet_amt,
        CASE WHEN pa.source = 'sepay'  THEN pa.amount ELSE 0 END AS sepay_amt,
        0::numeric(14,2) AS cash_amt,
        0::numeric(14,2) AS bank_transfer_amt,
        pa.amount AS gross_amt,
        0::numeric(14,2) AS refund_amt,
        0::numeric(14,2) AS face_value_amt
    FROM payment_allocations pa
    WHERE pa.settled_at >= $1 AND pa.settled_at < $2

    UNION ALL

    SELECT
        %s AS period_key,
        CASE WHEN ip.method = 'wallet'        THEN ip.amount ELSE 0 END AS wallet_amt,
        0::numeric(14,2) AS sepay_amt,
        CASE WHEN ip.method = 'cash'          THEN ip.amount ELSE 0 END AS cash_amt,
        CASE WHEN ip.method = 'bank_transfer' THEN ip.amount ELSE 0 END AS bank_transfer_amt,
        ip.amount AS gross_amt,
        0::numeric(14,2) AS refund_amt,
        0::numeric(14,2) AS face_value_amt
    FROM invoice_payments ip
    WHERE ip.recorded_at >= $1 AND ip.recorded_at < $2

    UNION ALL

    SELECT
        %s AS period_key,
        0::numeric(14,2) AS wallet_amt,
        0::numeric(14,2) AS sepay_amt,
        0::numeric(14,2) AS cash_amt,
        0::numeric(14,2) AS bank_transfer_amt,
        0::numeric(14,2) AS gross_amt,
        rf.amount AS refund_amt,
        0::numeric(14,2) AS face_value_amt
    FROM refunds rf
    WHERE rf.created_at >= $1 AND rf.created_at < $2

    UNION ALL

    SELECT
        %s AS period_key,
        0::numeric(14,2) AS wallet_amt,
        0::numeric(14,2) AS sepay_amt,
        0::numeric(14,2) AS cash_amt,
        0::numeric(14,2) AS bank_transfer_amt,
        0::numeric(14,2) AS gross_amt,
        0::numeric(14,2) AS refund_amt,
        b.total_amount AS face_value_amt
    FROM bookings b
    WHERE b.status IN ('confirmed', 'checked_in', 'checked_out')
      AND b.created_at >= $1 AND b.created_at < $2
)
SELECT
    period_key,
    COALESCE(SUM(gross_amt), 0)::numeric(14,2) AS gross_collected,
    COALESCE(SUM(refund_amt), 0)::numeric(14,2) AS refunds,
    COALESCE(SUM(face_value_amt), 0)::numeric(14,2) AS booking_face_value,
    COALESCE(SUM(wallet_amt), 0)::numeric(14,2) AS wallet_amt,
    COALESCE(SUM(sepay_amt), 0)::numeric(14,2) AS sepay_amt,
    COALESCE(SUM(cash_amt), 0)::numeric(14,2) AS cash_amt,
    COALESCE(SUM(bank_transfer_amt), 0)::numeric(14,2) AS bank_transfer_amt
FROM collected
GROUP BY period_key
ORDER BY period_key ASC`,
		fmt.Sprintf(bucketExpr, "pa.settled_at"),
		fmt.Sprintf(bucketExpr, "ip.recorded_at"),
		fmt.Sprintf(bucketExpr, "rf.created_at"),
		fmt.Sprintf(bucketExpr, "b.created_at"),
	)

	rows, err := db.Querier(ctx, r.pool).Query(ctx, sqlText, fromTS, toExclusiveTS, timezone)
	if err != nil {
		return nil, db.MapPgError(err)
	}
	defer rows.Close()

	out := make([]domain.RevenueBucket, 0)
	for rows.Next() {
		var (
			periodKey        string
			gross            decimal.Decimal
			refunds          decimal.Decimal
			bookingFaceValue decimal.Decimal
			walletAmt        decimal.Decimal
			sepayAmt         decimal.Decimal
			cashAmt          decimal.Decimal
			bankTransferAmt  decimal.Decimal
		)
		if err := rows.Scan(
			&periodKey,
			&gross,
			&refunds,
			&bookingFaceValue,
			&walletAmt,
			&sepayAmt,
			&cashAmt,
			&bankTransferAmt,
		); err != nil {
			return nil, db.MapPgError(err)
		}
		out = append(out, domain.RevenueBucket{
			PeriodKey:        periodKey,
			GrossCollected:   gross,
			Refunds:          refunds,
			NetRevenue:       gross.Sub(refunds),
			BookingFaceValue: bookingFaceValue,
			ByChannel: domain.ChannelRevenue{
				Wallet:       walletAmt,
				SePay:        sepayAmt,
				Cash:         cashAmt,
				BankTransfer: bankTransferAmt,
			},
		})
	}
	if err := rows.Err(); err != nil {
		return nil, db.MapPgError(err)
	}
	return out, nil
}

func bucketSQLExpr(groupBy string) string {
	switch groupBy {
	case domain.GroupByMonth:
		return `to_char(%s AT TIME ZONE $3, 'YYYY-MM')`
	case domain.GroupByQuarter:
		return `to_char(%s AT TIME ZONE $3, 'YYYY-"Q"Q')`
	case domain.GroupByYear:
		return `to_char(%s AT TIME ZONE $3, 'YYYY')`
	default:
		return `to_char(%s AT TIME ZONE $3, 'YYYY-MM-DD')`
	}
}
