package postgres

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/audit/domain"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/audit/persistence/postgres/sqlcgen"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
)

// Repository persists append-only audit_events and transactional outbox_events in PostgreSQL.
type Repository struct {
	pool *pgxpool.Pool
}

// NewRepository constructs a PostgreSQL audit/outbox repository.
func NewRepository(pool *pgxpool.Pool) *Repository {
	return &Repository{pool: pool}
}

var _ auditapp.Repository = (*Repository)(nil)

func (r *Repository) queries(ctx context.Context) *sqlcgen.Queries {
	return sqlcgen.New(db.Querier(ctx, r.pool))
}

func (r *Repository) InsertAuditEvent(ctx context.Context, entry domain.AuditEntry) error {
	var beforeJSON, afterJSON []byte
	var err error
	if entry.BeforeData != nil {
		beforeJSON, err = json.Marshal(entry.BeforeData)
		if err != nil {
			return fmt.Errorf("marshal before_data: %w", err)
		}
	}
	if entry.AfterData != nil {
		afterJSON, err = json.Marshal(entry.AfterData)
		if err != nil {
			return fmt.Errorf("marshal after_data: %w", err)
		}
	}

	var reason pgtype.Text
	if entry.Reason != "" {
		reason = pgtype.Text{String: entry.Reason, Valid: true}
	}

	_, err = r.queries(ctx).InsertAuditEvent(ctx, sqlcgen.InsertAuditEventParams{
		ID:            entry.ID,
		OccurredAt:    entry.OccurredAt,
		ActorUserID:   entry.ActorUserID,
		Action:        entry.Action,
		ResourceType:  entry.ResourceType,
		ResourceID:    entry.ResourceID,
		RequestID:     entry.RequestID,
		CorrelationID: entry.CorrelationID,
		IpHash:        entry.IPHash,
		Reason:        reason,
		BeforeData:    beforeJSON,
		AfterData:     afterJSON,
	})
	return db.MapPgError(err)
}

func (r *Repository) InsertOutboxEvent(ctx context.Context, event domain.OutboxEvent) (domain.OutboxEvent, error) {
	row, err := r.queries(ctx).InsertOutboxEvent(ctx, sqlcgen.InsertOutboxEventParams{
		ID:            event.ID,
		AggregateType: event.AggregateType,
		AggregateID:   event.AggregateID,
		EventType:     event.EventType,
		Payload:       []byte(event.Payload),
		OccurredAt:    event.OccurredAt,
		AvailableAt:   event.AvailableAt,
		MaxAttempts:   int32(event.MaxAttempts),
	})
	if err != nil {
		return domain.OutboxEvent{}, db.MapPgError(err)
	}
	return mapOutboxRow(row), nil
}

func (r *Repository) ClaimPendingOutboxEvents(ctx context.Context, now time.Time, limit int) ([]domain.OutboxEvent, error) {
	rows, err := r.queries(ctx).ClaimPendingOutboxEvents(ctx, sqlcgen.ClaimPendingOutboxEventsParams{
		AvailableAt: now,
		Limit:       int32(limit),
	})
	if err != nil {
		return nil, db.MapPgError(err)
	}
	out := make([]domain.OutboxEvent, 0, len(rows))
	for _, row := range rows {
		out = append(out, mapOutboxRow(row))
	}
	return out, nil
}

func (r *Repository) MarkOutboxEventProcessed(ctx context.Context, eventID uuid.UUID, processedAt time.Time) error {
	ts := processedAt.UTC()
	err := r.queries(ctx).MarkOutboxEventProcessed(ctx, sqlcgen.MarkOutboxEventProcessedParams{
		ID:          eventID,
		ProcessedAt: &ts,
	})
	return db.MapPgError(err)
}

func (r *Repository) MarkOutboxEventFailed(ctx context.Context, eventID uuid.UUID, lastErr string, nextAvailableAt time.Time) error {
	err := r.queries(ctx).MarkOutboxEventFailed(ctx, sqlcgen.MarkOutboxEventFailedParams{
		ID:          eventID,
		LastError:   pgtype.Text{String: lastErr, Valid: true},
		AvailableAt: nextAvailableAt.UTC(),
	})
	return db.MapPgError(err)
}

func (r *Repository) ListAuditEvents(ctx context.Context, q domain.AuditEventQuery) ([]domain.AuditEntry, *string, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = 20
	}
	if limit > 100 {
		limit = 100
	}

	var (
		conds []string
		args  []any
	)
	addArg := func(v any) string {
		args = append(args, v)
		return fmt.Sprintf("$%d", len(args))
	}

	if q.ActorUserID != nil {
		conds = append(conds, fmt.Sprintf("actor_user_id = %s", addArg(*q.ActorUserID)))
	}
	if strings.TrimSpace(q.Action) != "" {
		conds = append(conds, fmt.Sprintf("action = %s", addArg(strings.TrimSpace(q.Action))))
	}
	if strings.TrimSpace(q.ResourceType) != "" {
		conds = append(conds, fmt.Sprintf("resource_type = %s", addArg(strings.TrimSpace(q.ResourceType))))
	}
	if q.ResourceID != nil {
		conds = append(conds, fmt.Sprintf("resource_id = %s", addArg(*q.ResourceID)))
	}
	if q.From != nil {
		conds = append(conds, fmt.Sprintf("occurred_at >= %s", addArg(q.From.UTC())))
	}
	if q.To != nil {
		conds = append(conds, fmt.Sprintf("occurred_at <= %s", addArg(q.To.UTC())))
	}

	if strings.TrimSpace(q.Cursor) != "" {
		curTime, curID, err := decodeAuditCursor(q.Cursor)
		if err != nil {
			return nil, nil, apperror.Validation("invalid cursor", apperror.FieldError{
				Field:   "cursor",
				Message: "malformed pagination cursor",
			})
		}
		pTime := addArg(curTime)
		pID := addArg(curID)
		conds = append(conds, fmt.Sprintf("(occurred_at, id) < (%s, %s)", pTime, pID))
	}

	whereClause := ""
	if len(conds) > 0 {
		whereClause = "WHERE " + strings.Join(conds, " AND ")
	}
	limitArg := addArg(limit + 1)

	sqlText := fmt.Sprintf(`
SELECT
    id,
    occurred_at,
    actor_user_id,
    action,
    resource_type,
    resource_id,
    request_id,
    correlation_id,
    reason,
    before_data,
    after_data
FROM audit_events
%s
ORDER BY occurred_at DESC, id DESC
LIMIT %s`, whereClause, limitArg)

	rows, err := db.Querier(ctx, r.pool).Query(ctx, sqlText, args...)
	if err != nil {
		return nil, nil, db.MapPgError(err)
	}
	defer rows.Close()

	entries := make([]domain.AuditEntry, 0, limit)
	for rows.Next() {
		var (
			entry      domain.AuditEntry
			reason     pgtype.Text
			beforeJSON []byte
			afterJSON  []byte
		)
		if err := rows.Scan(
			&entry.ID,
			&entry.OccurredAt,
			&entry.ActorUserID,
			&entry.Action,
			&entry.ResourceType,
			&entry.ResourceID,
			&entry.RequestID,
			&entry.CorrelationID,
			&reason,
			&beforeJSON,
			&afterJSON,
		); err != nil {
			return nil, nil, db.MapPgError(err)
		}
		if reason.Valid {
			entry.Reason = reason.String
		}
		if len(beforeJSON) > 0 {
			var m map[string]any
			if err := json.Unmarshal(beforeJSON, &m); err == nil {
				entry.BeforeData = m
			}
		}
		if len(afterJSON) > 0 {
			var m map[string]any
			if err := json.Unmarshal(afterJSON, &m); err == nil {
				entry.AfterData = m
			}
		}
		entries = append(entries, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, nil, db.MapPgError(err)
	}

	var nextCursor *string
	if len(entries) > limit {
		entries = entries[:limit]
		last := entries[len(entries)-1]
		encoded := encodeAuditCursor(last.OccurredAt, last.ID)
		nextCursor = &encoded
	}
	return entries, nextCursor, nil
}

func encodeAuditCursor(t time.Time, id uuid.UUID) string {
	raw := t.UTC().Format(time.RFC3339Nano) + "|" + id.String()
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeAuditCursor(c string) (time.Time, uuid.UUID, error) {
	b, err := base64.RawURLEncoding.DecodeString(strings.TrimSpace(c))
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	parts := strings.SplitN(string(b), "|", 2)
	if len(parts) != 2 {
		return time.Time{}, uuid.Nil, fmt.Errorf("invalid cursor format")
	}
	ts, err := time.Parse(time.RFC3339Nano, parts[0])
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	uid, err := uuid.Parse(parts[1])
	if err != nil {
		return time.Time{}, uuid.Nil, err
	}
	return ts, uid, nil
}

func mapOutboxRow(row sqlcgen.OutboxEvent) domain.OutboxEvent {
	lastErr := ""
	if row.LastError.Valid {
		lastErr = row.LastError.String
	}
	return domain.OutboxEvent{
		ID:            row.ID,
		AggregateType: row.AggregateType,
		AggregateID:   row.AggregateID,
		EventType:     row.EventType,
		Payload:       json.RawMessage(row.Payload),
		OccurredAt:    row.OccurredAt,
		AvailableAt:   row.AvailableAt,
		ProcessedAt:   row.ProcessedAt,
		Attempts:      int(row.Attempts),
		MaxAttempts:   int(row.MaxAttempts),
		LastError:     lastErr,
	}
}
