package postgres

import (
	"context"
	"time"

	"github.com/trandinh0506/hotel-management/backend/internal/modules/reporting/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
)

// QueryReturningCustomers computes total active paid customers and returning customers for the given cohort period and window.
func (r *Repository) QueryReturningCustomers(
	ctx context.Context,
	period string,
	windowStart, windowEndExclusive time.Time,
) (returningCount int, totalActivePaid int, err error) {
	const baseCTE = `
WITH booking_settled AS (
    SELECT
        b.id AS booking_id,
        COALESCE(b.booking_group_id, b.id) AS event_key,
        b.customer_id,
        b.status,
        b.created_at,
        COALESCE((SELECT SUM(pa.amount) FROM payment_allocations pa WHERE pa.booking_id = b.id), 0)
        + COALESCE((SELECT SUM(ip.amount) FROM invoice_payments ip WHERE ip.booking_id = b.id), 0)
        - COALESCE((SELECT SUM(rf.amount) FROM refunds rf WHERE rf.booking_id = b.id), 0) AS net_settled
    FROM bookings b
),
eligible_events AS (
    SELECT
        event_key,
        customer_id,
        MIN(created_at) AS event_created_at
    FROM booking_settled
    GROUP BY event_key, customer_id
    HAVING SUM(net_settled) > 0
       AND BOOL_OR(status NOT IN ('cancelled', 'expired'))
)`

	var sqlText string
	if period == domain.PeriodWeekly {
		sqlText = baseCTE + `
SELECT
    COUNT(DISTINCT e.customer_id)::int AS total_active_paid_customers,
    COUNT(DISTINCT CASE
        WHEN EXISTS (
            SELECT 1
            FROM eligible_events earlier
            WHERE earlier.customer_id = e.customer_id
              AND earlier.event_key <> e.event_key
              AND earlier.event_created_at <= e.event_created_at - interval '7 days'
        ) THEN e.customer_id
    END)::int AS returning_customer_count
FROM eligible_events e
WHERE e.event_created_at >= $1
  AND e.event_created_at < $2`
	} else {
		sqlText = baseCTE + `,
window_counts AS (
    SELECT
        customer_id,
        COUNT(*)::int AS event_count
    FROM eligible_events
    WHERE event_created_at >= $1
      AND event_created_at < $2
    GROUP BY customer_id
)
SELECT
    COUNT(*)::int AS total_active_paid_customers,
    COUNT(*) FILTER (WHERE event_count >= 2)::int AS returning_customer_count
FROM window_counts`
	}

	err = db.Querier(ctx, r.pool).QueryRow(ctx, sqlText, windowStart, windowEndExclusive).Scan(&totalActivePaid, &returningCount)
	if err != nil {
		return 0, 0, db.MapPgError(err)
	}
	return returningCount, totalActivePaid, nil
}
