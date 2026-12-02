-- Run with: make db-analyze
-- Requires PostgreSQL started with: -c shared_preload_libraries=pg_stat_statements

CREATE EXTENSION IF NOT EXISTS pg_stat_statements;

\echo '=== 1. TOP 15 QUERIES BY TOTAL EXECUTION TIME (ms) ==='
SELECT
    calls,
    ROUND(total_exec_time::numeric, 2) AS total_ms,
    ROUND(mean_exec_time::numeric, 2)  AS mean_ms,
    ROUND(max_exec_time::numeric, 2)   AS max_ms,
    rows,
    LEFT(REGEXP_REPLACE(query, '\s+', ' ', 'g'), 140) AS query_snippet
FROM pg_stat_statements
WHERE dbid = (SELECT oid FROM pg_database WHERE datname = current_database())
ORDER BY total_exec_time DESC
LIMIT 15;

\echo '=== 2. TABLES WITH HIGH SEQUENTIAL SCANS (MISSING INDEX CANDIDATES) ==='
SELECT
    relname AS table_name,
    seq_scan,
    idx_scan,
    n_live_tup AS live_rows,
    CASE
        WHEN seq_scan + idx_scan = 0 THEN 0
        ELSE ROUND(100.0 * idx_scan / (seq_scan + idx_scan), 1)
    END AS idx_usage_pct
FROM pg_stat_user_tables
WHERE n_live_tup > 100
ORDER BY seq_scan DESC
LIMIT 15;

\echo '=== 3. UNUSED NON-UNIQUE INDEXES ==='
SELECT
    s.relname AS table_name,
    s.indexrelname AS index_name,
    pg_size_pretty(pg_relation_size(s.indexrelid)) AS index_size,
    s.idx_scan
FROM pg_stat_user_indexes s
JOIN pg_index i ON s.indexrelid = i.indexrelid
WHERE s.idx_scan = 0
  AND NOT i.indisunique
  AND NOT i.indisprimary
ORDER BY pg_relation_size(s.indexrelid) DESC
LIMIT 15;

\echo '=== 4. BUFFER CACHE HIT RATIO (TARGET > 99%) ==='
SELECT
    ROUND(100.0 * sum(blks_hit) / NULLIF(sum(blks_hit + blks_read), 0), 2) AS cache_hit_pct
FROM pg_stat_database
WHERE datname = current_database();

\echo '=== 5. ACTIVE / WAITING CONNECTIONS ==='
SELECT
    application_name,
    state,
    wait_event_type,
    wait_event,
    COUNT(*) AS conns
FROM pg_stat_activity
WHERE datname = current_database()
GROUP BY 1, 2, 3, 4
ORDER BY conns DESC;
