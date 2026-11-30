package domain

import (
	"encoding/json"
	"time"

	"github.com/google/uuid"
)

// AuditEntry represents an immutable append-only audit log record.
type AuditEntry struct {
	ID            uuid.UUID      `json:"id"`
	OccurredAt    time.Time      `json:"occurredAt"`
	ActorUserID   *uuid.UUID     `json:"actorUserId,omitempty"`
	Action        string         `json:"action"`
	ResourceType  string         `json:"resourceType"`
	ResourceID    *uuid.UUID     `json:"resourceId,omitempty"`
	RequestID     *uuid.UUID     `json:"requestId,omitempty"`
	CorrelationID *uuid.UUID     `json:"correlationId,omitempty"`
	IPHash        []byte         `json:"-"`
	Reason        string         `json:"reason,omitempty"`
	BeforeData    map[string]any `json:"beforeData,omitempty"`
	AfterData     map[string]any `json:"afterData,omitempty"`
}

// AuditEventQuery defines filter and cursor-pagination parameters for GET /api/v1/audit-events.
type AuditEventQuery struct {
	ActorUserID  *uuid.UUID
	Action       string
	ResourceType string
	ResourceID   *uuid.UUID
	From         *time.Time
	To           *time.Time
	Cursor       string
	Limit        int
}

// OutboxEvent represents a transactional outbox message persisted in the same DB transaction
// as the triggering business write.
type OutboxEvent struct {
	ID            uuid.UUID
	AggregateType string
	AggregateID   uuid.UUID
	EventType     string
	Payload       json.RawMessage
	OccurredAt    time.Time
	AvailableAt   time.Time
	ProcessedAt   *time.Time
	Attempts      int
	MaxAttempts   int
	LastError     string
}
