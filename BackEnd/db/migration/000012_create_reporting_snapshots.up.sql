-- Phase 6 (T6.1): Daily 19:00 local-time immutable occupancy snapshots.

CREATE TABLE daily_occupancy_snapshots (
    id                uuid          PRIMARY KEY DEFAULT gen_random_uuid(),
    business_date     date          NOT NULL UNIQUE,
    captured_at       timestamptz   NOT NULL,
    total_rooms       integer       NOT NULL CHECK (total_rooms >= 0),
    maintenance_rooms integer       NOT NULL CHECK (maintenance_rooms >= 0),
    available_rooms   integer       NOT NULL CHECK (available_rooms = total_rooms - maintenance_rooms AND available_rooms >= 0),
    occupied_rooms    integer       NOT NULL CHECK (occupied_rooms >= 0),
    occupancy_rate    numeric(6,4)  NOT NULL CHECK (occupancy_rate >= 0),
    is_backfilled     boolean       NOT NULL DEFAULT false,
    created_at        timestamptz   NOT NULL DEFAULT now()
);
