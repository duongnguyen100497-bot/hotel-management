-- name: InsertDailyOccupancySnapshot :execrows
INSERT INTO daily_occupancy_snapshots (
    id,
    business_date,
    captured_at,
    total_rooms,
    maintenance_rooms,
    available_rooms,
    occupied_rooms,
    occupancy_rate,
    is_backfilled,
    created_at
) VALUES (
    $1, $2, $3, $4, $5, $6, $7, $8, $9, $10
)
ON CONFLICT (business_date) DO NOTHING;

-- name: ListDailyOccupancySnapshots :many
SELECT
    id,
    business_date,
    captured_at,
    total_rooms,
    maintenance_rooms,
    available_rooms,
    occupied_rooms,
    occupancy_rate,
    is_backfilled,
    created_at
FROM daily_occupancy_snapshots
WHERE business_date >= $1
  AND business_date <= $2
ORDER BY business_date ASC;
