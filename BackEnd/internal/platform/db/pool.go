package db

import (
	"context"
	"fmt"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// PoolConfig configures the shared PostgreSQL connection pool.
type PoolConfig struct {
	DatabaseURL        string
	MaxConns           int32
	MinConns           int32
	ConnectTimeout     time.Duration
	MaxConnLifetime    time.Duration
	MaxConnIdleTime    time.Duration
	HealthCheckPeriod  time.Duration
	StatementTimeout   time.Duration
	LockTimeout        time.Duration
	IdleInTxTimeout    time.Duration
	SlowQueryThreshold time.Duration
	ApplicationName    string
	Logger             *slog.Logger
}

// NewPool creates a configured pgxpool.Pool and verifies initial connectivity with Ping.
func NewPool(ctx context.Context, cfg PoolConfig) (*pgxpool.Pool, error) {
	if cfg.DatabaseURL == "" {
		return nil, fmt.Errorf("database url is required")
	}
	poolCfg, err := pgxpool.ParseConfig(cfg.DatabaseURL)
	if err != nil {
		return nil, fmt.Errorf("parse database url: %w", err)
	}

	if cfg.MaxConns > 0 {
		poolCfg.MaxConns = cfg.MaxConns
	}
	if cfg.MinConns >= 0 {
		poolCfg.MinConns = cfg.MinConns
	}
	if cfg.MaxConnLifetime > 0 {
		poolCfg.MaxConnLifetime = cfg.MaxConnLifetime
	} else {
		poolCfg.MaxConnLifetime = 30 * time.Minute
	}
	if cfg.MaxConnIdleTime > 0 {
		poolCfg.MaxConnIdleTime = cfg.MaxConnIdleTime
	} else {
		poolCfg.MaxConnIdleTime = 5 * time.Minute
	}
	if cfg.HealthCheckPeriod > 0 {
		poolCfg.HealthCheckPeriod = cfg.HealthCheckPeriod
	} else {
		poolCfg.HealthCheckPeriod = 30 * time.Second
	}

	connectTimeout := cfg.ConnectTimeout
	if connectTimeout <= 0 {
		connectTimeout = 5 * time.Second
	}
	poolCfg.ConnConfig.ConnectTimeout = connectTimeout

	if poolCfg.ConnConfig.RuntimeParams == nil {
		poolCfg.ConnConfig.RuntimeParams = make(map[string]string)
	}
	setRuntimeParamIfUnset := func(key, val string) {
		if _, exists := poolCfg.ConnConfig.RuntimeParams[key]; !exists {
			poolCfg.ConnConfig.RuntimeParams[key] = val
		}
	}
	if cfg.StatementTimeout > 0 {
		setRuntimeParamIfUnset("statement_timeout", strconv.FormatInt(cfg.StatementTimeout.Milliseconds(), 10))
	}
	if cfg.LockTimeout > 0 {
		setRuntimeParamIfUnset("lock_timeout", strconv.FormatInt(cfg.LockTimeout.Milliseconds(), 10))
	}
	if cfg.IdleInTxTimeout > 0 {
		setRuntimeParamIfUnset("idle_in_transaction_session_timeout", strconv.FormatInt(cfg.IdleInTxTimeout.Milliseconds(), 10))
	}
	appName := strings.TrimSpace(cfg.ApplicationName)
	if appName == "" {
		appName = "hotel-api"
	}
	setRuntimeParamIfUnset("application_name", appName)

	if cfg.SlowQueryThreshold > 0 && cfg.Logger != nil {
		poolCfg.ConnConfig.Tracer = &slowQueryTracer{
			logger:    cfg.Logger,
			threshold: cfg.SlowQueryThreshold,
		}
	}

	pool, err := pgxpool.NewWithConfig(ctx, poolCfg)
	if err != nil {
		return nil, fmt.Errorf("create pgx pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, connectTimeout)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}

	return pool, nil
}

type queryTraceKey struct{}

type queryTraceInfo struct {
	sql       string
	startedAt time.Time
}

type slowQueryTracer struct {
	logger    *slog.Logger
	threshold time.Duration
}

func (t *slowQueryTracer) TraceQueryStart(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryStartData) context.Context {
	return context.WithValue(ctx, queryTraceKey{}, queryTraceInfo{
		sql:       data.SQL,
		startedAt: time.Now(),
	})
}

func (t *slowQueryTracer) TraceQueryEnd(ctx context.Context, _ *pgx.Conn, data pgx.TraceQueryEndData) {
	info, ok := ctx.Value(queryTraceKey{}).(queryTraceInfo)
	if !ok {
		return
	}
	elapsed := time.Since(info.startedAt)
	if elapsed < t.threshold {
		return
	}
	attrs := []any{
		slog.Duration("duration", elapsed),
		slog.Duration("threshold", t.threshold),
		slog.String("sql", compactSQL(info.sql, 500)),
	}
	if data.Err != nil {
		attrs = append(attrs, slog.Any("error", data.Err))
	}
	t.logger.WarnContext(ctx, "slow database query detected", attrs...)
}

func compactSQL(raw string, maxLen int) string {
	collapsed := strings.Join(strings.Fields(raw), " ")
	if maxLen > 0 && len(collapsed) > maxLen {
		return collapsed[:maxLen] + "..."
	}
	return collapsed
}

// PingCheck returns a readiness probe callback backed by pool.Ping.
func PingCheck(pool *pgxpool.Pool) func(context.Context) error {
	return func(ctx context.Context) error {
		if pool == nil {
			return fmt.Errorf("postgres pool is nil")
		}
		return pool.Ping(ctx)
	}
}
