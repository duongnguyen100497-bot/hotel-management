package application

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/big"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/google/uuid"
	auditapp "github.com/trandinh0506/hotel-management/backend/internal/modules/audit/application"
	identityapp "github.com/trandinh0506/hotel-management/backend/internal/modules/identity/application"
	"github.com/trandinh0506/hotel-management/backend/internal/modules/people/domain"
	peoplepg "github.com/trandinh0506/hotel-management/backend/internal/modules/people/persistence/postgres"
	rbacapp "github.com/trandinh0506/hotel-management/backend/internal/modules/rbac/application"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/apperror"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/auth"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/clock"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/db"
	platformhttp "github.com/trandinh0506/hotel-management/backend/internal/platform/http"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/id"
	"github.com/trandinh0506/hotel-management/backend/internal/platform/validate"
)

// Exported application-level aliases for cross-module callers.
type (
	Employee = domain.Employee
	Customer = domain.Customer
)

const (
	EmploymentStatusActive   = domain.EmploymentStatusActive
	EmploymentStatusInactive = domain.EmploymentStatusInactive

	CustomerSourceOnline = domain.CustomerSourceOnline
	CustomerSourceWalkIn = domain.CustomerSourceWalkIn
)

// CustomerReader provides read-only customer profile queries for Booking/Wallet/StayOps modules.
type CustomerReader interface {
	GetCustomerByID(ctx context.Context, id uuid.UUID) (domain.Customer, error)
	GetCustomerByUserID(ctx context.Context, userID uuid.UUID) (domain.Customer, error)
}

// Repository defines the persistence contract for employees and customers.
type Repository interface {
	CreateEmployee(ctx context.Context, emp domain.Employee) (domain.Employee, error)
	GetEmployeeByID(ctx context.Context, id uuid.UUID) (domain.Employee, error)
	GetEmployeeByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.Employee, error)
	GetEmployeeByUserID(ctx context.Context, userID uuid.UUID) (domain.Employee, error)
	ListEmployees(ctx context.Context, limit int) ([]domain.Employee, error)
	UpdateEmployeeOptimistic(ctx context.Context, id uuid.UUID, fullName, phone, positionTitle string, expectedVersion int, now time.Time) (domain.Employee, error)
	DeactivateEmployee(ctx context.Context, id uuid.UUID, now time.Time) (domain.Employee, error)

	CreateCustomer(ctx context.Context, cust domain.Customer) (domain.Customer, error)
	GetCustomerByID(ctx context.Context, id uuid.UUID) (domain.Customer, error)
	GetCustomerByIDForUpdate(ctx context.Context, id uuid.UUID) (domain.Customer, error)
	GetCustomerByUserID(ctx context.Context, userID uuid.UUID) (domain.Customer, error)
	ListCustomers(ctx context.Context, search string, cursor peoplepg.CustomerListCursor, limit int) ([]domain.Customer, error)
	UpdateCustomerOptimistic(ctx context.Context, cust domain.Customer, expectedVersion int, now time.Time) (domain.Customer, error)
	ArchiveCustomer(ctx context.Context, id uuid.UUID, now time.Time) (domain.Customer, error)
}

// IdentityPort defines the cross-module identity contract consumed by People.
type IdentityPort interface {
	CreatePendingStaffUser(ctx context.Context, params identityapp.CreatePendingStaffParams) (identityapp.PendingStaffProvision, error)
	ReissueActivationToken(ctx context.Context, userID uuid.UUID) (identityapp.PendingStaffProvision, error)
	DeactivateUser(ctx context.Context, userID uuid.UUID) (identityapp.User, error)
	UpdateDisplayName(ctx context.Context, userID uuid.UUID, displayName string) (identityapp.User, error)
	GetUserByID(ctx context.Context, userID uuid.UUID) (identityapp.User, error)
}

// RBACPort defines the cross-module RBAC contract consumed by People.
type RBACPort interface {
	rbacapp.Authorizer
	AssignInitialRoles(ctx context.Context, actor auth.Principal, targetUserID uuid.UUID, roleCodes []string, roleIDs []uuid.UUID) ([]rbacapp.Role, error)
	EnsureNotLastActiveRootAdmin(ctx context.Context, targetUserID uuid.UUID) error
	ListUserRoles(ctx context.Context, userID uuid.UUID) ([]rbacapp.Role, error)
}

// CreateEmployeeParams defines inputs for creating a new employee and provisioning their pending staff account.
// Note: Admin never supplies a password or employeeCode; employeeCode is auto-generated as EMP-<TAG>-<RANDOM_6>,
// and the employee sets their password via the single-use SMTP activation link.
type CreateEmployeeParams struct {
	FullName      string
	Phone         string
	Email         string
	PositionTitle string
	Username      string
	RoleCodes     []string
	RoleIDs       []uuid.UUID
}

// UpdateEmployeeParams defines inputs for updating an employee with optimistic locking (version).
type UpdateEmployeeParams struct {
	ID              uuid.UUID
	FullName        string
	Phone           string
	PositionTitle   string
	ExpectedVersion int
}

type employeeActivationOutboxPayload struct {
	UserID         uuid.UUID `json:"userId"`
	EmployeeID     uuid.UUID `json:"employeeId"`
	EmployeeCode   string    `json:"employeeCode"`
	Email          string    `json:"email"`
	FullName       string    `json:"fullName"`
	PositionTitle  string    `json:"positionTitle"`
	EncryptedToken string    `json:"encryptedToken"`
	ExpiresAt      time.Time `json:"expiresAt"`
}

// CustomerArchiveChecker is an optional hook (wired in Phase 3) to block archiving a customer
// who currently has active bookings or open stays.
type CustomerArchiveChecker interface {
	EnsureCustomerCanBeArchived(ctx context.Context, customerID uuid.UUID) error
}

// WalletProvisionerHook is an optional hook (wired in Phase 4 T4.1) invoked inside the same
// transaction when an online customer profile is created for a user.
type WalletProvisionerHook interface {
	EnsureCustomerWallet(ctx context.Context, customerID, userID uuid.UUID) error
}

// Service implements employee and customer lifecycle use cases.
type Service struct {
	txRunner       db.TxRunner
	repo           Repository
	identity       IdentityPort
	rbac           RBACPort
	audit          auditapp.Recorder
	outbox         auditapp.OutboxEnqueuer
	clk            clock.Clock
	ids            id.Generator
	archiveChecker CustomerArchiveChecker
	walletHook     WalletProvisionerHook
}

// Compile-time checks.
var (
	_ CustomerReader                       = (*Service)(nil)
	_ identityapp.CustomerRegistrationHook = (*Service)(nil)
)

// NewService constructs a People application service.
func NewService(
	txRunner db.TxRunner,
	repo Repository,
	identity IdentityPort,
	rbac RBACPort,
	audit auditapp.Recorder,
	outbox auditapp.OutboxEnqueuer,
	clk clock.Clock,
	ids id.Generator,
) *Service {
	if clk == nil {
		clk = clock.NewSystem()
	}
	if ids == nil {
		ids = id.NewUUIDGenerator()
	}
	return &Service{
		txRunner: txRunner,
		repo:     repo,
		identity: identity,
		rbac:     rbac,
		audit:    audit,
		outbox:   outbox,
		clk:      clk,
		ids:      ids,
	}
}

const (
	employeeCodeAlphabet = "ABCDEFGHJKLMNPQRSTUVWXYZ23456789"
	employeeCodeRandLen  = 6
	employeeCodeMaxRetry = 5
)

// resolveEmployeeCodeTag derives the role/position tag for EMP-<TAG>-<RANDOM_6>.
// Priority for built-in RBAC roles: ADM > MGR > FD > ACC > custom role initials > position initials > STF.
func resolveEmployeeCodeTag(roleCodes []string, positionTitle string) string {
	normalized := make(map[string]struct{}, len(roleCodes))
	for _, rc := range roleCodes {
		c := strings.ToLower(strings.TrimSpace(rc))
		if c != "" {
			normalized[c] = struct{}{}
		}
	}
	for _, entry := range []struct {
		code string
		tag  string
	}{
		{"system-administrator", "ADM"},
		{"hotel-manager", "MGR"},
		{"front-desk", "FD"},
		{"accounting", "ACC"},
	} {
		if _, ok := normalized[entry.code]; ok {
			return entry.tag
		}
	}

	for _, rc := range roleCodes {
		if tag := extractCodeInitials(rc); tag != "" {
			return tag
		}
	}
	if tag := extractCodeInitials(positionTitle); tag != "" {
		return tag
	}
	return "STF"
}

func extractCodeInitials(raw string) string {
	words := strings.FieldsFunc(strings.TrimSpace(raw), func(r rune) bool {
		return r == '-' || r == '_' || unicode.IsSpace(r)
	})
	var b strings.Builder
	for _, w := range words {
		for _, r := range w {
			if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') {
				b.WriteRune(unicode.ToUpper(r))
				break
			}
		}
		if b.Len() >= 4 {
			break
		}
	}
	if b.Len() >= 2 {
		return b.String()
	}
	return ""
}

func generateEmployeeCode(tag string) (string, error) {
	if strings.TrimSpace(tag) == "" {
		tag = "STF"
	}
	buf := make([]byte, employeeCodeRandLen)
	max := big.NewInt(int64(len(employeeCodeAlphabet)))
	for i := range buf {
		n, err := rand.Int(rand.Reader, max)
		if err != nil {
			return "", err
		}
		buf[i] = employeeCodeAlphabet[n.Int64()]
	}
	return fmt.Sprintf("EMP-%s-%s", tag, string(buf)), nil
}

func isEmployeeCodeUniqueViolation(err error) bool {
	pgErr, ok := db.PgError(err)
	if !ok || pgErr.Code != db.CodeUniqueViolation {
		return false
	}
	return strings.Contains(strings.ToLower(pgErr.ConstraintName), "employee_code")
}

// CreateEmployee atomically creates a pending_activation staff user, issues an AES-256-GCM encrypted activation token,
// assigns initial RBAC roles (subject to caller grantable-set rules), auto-generates employeeCode (EMP-<TAG>-<RANDOM_6>),
// inserts the employee profile, enqueues identity.employee_activation_requested in outbox_events, and records an audit event.
func (s *Service) CreateEmployee(ctx context.Context, actor auth.Principal, params CreateEmployeeParams) (domain.Employee, error) {
	if err := s.rbac.Authorize(ctx, actor, "employee.create"); err != nil {
		return domain.Employee{}, err
	}
	fullName := strings.TrimSpace(params.FullName)
	position := strings.TrimSpace(params.PositionTitle)

	var fields []apperror.FieldError
	if fullName == "" {
		fields = append(fields, apperror.FieldError{Field: "fullName", Message: "fullName is required"})
	} else if validate.ExceedsMaxRunes(fullName, validate.MaxNameLength) {
		fields = append(fields, apperror.FieldError{Field: "fullName", Message: fmt.Sprintf("must be at most %d characters", validate.MaxNameLength)})
	}
	phone, phoneErr := validate.NormalizeAndValidatePhone(params.Phone)
	if phoneErr != nil {
		fields = append(fields, apperror.FieldError{Field: "phone", Message: phoneErr.Error()})
	}
	email, emailErr := validate.NormalizeAndValidateEmail(params.Email)
	if emailErr != nil {
		fields = append(fields, apperror.FieldError{Field: "email", Message: emailErr.Error()})
	}
	if position == "" {
		fields = append(fields, apperror.FieldError{Field: "positionTitle", Message: "positionTitle is required"})
	} else if validate.ExceedsMaxRunes(position, validate.MaxTitleLength) {
		fields = append(fields, apperror.FieldError{Field: "positionTitle", Message: fmt.Sprintf("must be at most %d characters", validate.MaxTitleLength)})
	}
	if len(fields) > 0 {
		return domain.Employee{}, apperror.Validation("invalid employee payload", fields...)
	}

	now := s.clk.Now()
	var created domain.Employee

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		prov, err := s.identity.CreatePendingStaffUser(txCtx, identityapp.CreatePendingStaffParams{
			Email:       email,
			DisplayName: fullName,
			Username:    params.Username,
		})
		if err != nil {
			return err
		}

		assignedRoles, err := s.rbac.AssignInitialRoles(txCtx, actor, prov.User.ID, params.RoleCodes, params.RoleIDs)
		if err != nil {
			return err
		}

		roleCodes := make([]string, 0, len(assignedRoles))
		for _, r := range assignedRoles {
			roleCodes = append(roleCodes, r.Code)
		}
		codeTag := resolveEmployeeCodeTag(roleCodes, position)

		var emp domain.Employee
		var createErr error
		for attempt := 0; attempt < employeeCodeMaxRetry; attempt++ {
			code, genErr := generateEmployeeCode(codeTag)
			if genErr != nil {
				return apperror.Internal(genErr)
			}
			createErr = db.WithinSavepoint(txCtx, func(spCtx context.Context) error {
				var err error
				emp, err = s.repo.CreateEmployee(spCtx, domain.Employee{
					ID:               s.ids.NewUUID(),
					UserID:           prov.User.ID,
					EmployeeCode:     code,
					FullName:         fullName,
					Phone:            phone,
					Email:            prov.User.Email,
					PositionTitle:    position,
					EmploymentStatus: domain.EmploymentStatusActive,
					CreatedAt:        now,
				})
				return err
			})
			if createErr == nil {
				break
			}
			if !isEmployeeCodeUniqueViolation(createErr) {
				return createErr
			}
		}
		if createErr != nil {
			return createErr
		}

		emp.AccountStatus = prov.User.Status
		emp.Roles = roleCodes

		payloadBytes, err := json.Marshal(employeeActivationOutboxPayload{
			UserID:         prov.User.ID,
			EmployeeID:     emp.ID,
			EmployeeCode:   emp.EmployeeCode,
			Email:          emp.Email,
			FullName:       emp.FullName,
			PositionTitle:  emp.PositionTitle,
			EncryptedToken: prov.EncryptedToken,
			ExpiresAt:      prov.ExpiresAt,
		})
		if err != nil {
			return apperror.Internal(err)
		}

		if err := s.outbox.Enqueue(txCtx, auditapp.OutboxEvent{
			ID:            s.ids.NewUUID(),
			AggregateType: "employee",
			AggregateID:   emp.ID,
			EventType:     identityapp.EventEmployeeActivationRequested,
			Payload:       payloadBytes,
			OccurredAt:    now,
			AvailableAt:   now,
		}); err != nil {
			return err
		}

		if s.audit != nil {
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actor.UserID,
				Action:        "people.employee_created",
				ResourceType:  "employee",
				ResourceID:    &emp.ID,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				AfterData: map[string]any{
					"employee_code":  emp.EmployeeCode,
					"user_id":        emp.UserID.String(),
					"email":          emp.Email,
					"full_name":      emp.FullName,
					"position_title": emp.PositionTitle,
					"account_status": emp.AccountStatus,
					"roles":          roleCodes,
				},
			}); err != nil {
				return err
			}
		}

		created = emp
		return nil
	})
	return created, err
}

// ResendEmployeeActivation invalidates prior activation tokens for a pending_activation employee
// and enqueues a new activation email in outbox_events.
func (s *Service) ResendEmployeeActivation(ctx context.Context, actor auth.Principal, employeeID uuid.UUID) error {
	if err := s.rbac.Authorize(ctx, actor, "employee.update"); err != nil {
		return err
	}
	now := s.clk.Now()
	return s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		emp, err := s.repo.GetEmployeeByIDForUpdate(txCtx, employeeID)
		if err != nil {
			return err
		}
		if emp.EmploymentStatus != domain.EmploymentStatusActive {
			return apperror.Conflict("cannot resend activation for an inactive employee")
		}

		prov, err := s.identity.ReissueActivationToken(txCtx, emp.UserID)
		if err != nil {
			return err
		}

		payloadBytes, err := json.Marshal(employeeActivationOutboxPayload{
			UserID:         emp.UserID,
			EmployeeID:     emp.ID,
			EmployeeCode:   emp.EmployeeCode,
			Email:          emp.Email,
			FullName:       emp.FullName,
			PositionTitle:  emp.PositionTitle,
			EncryptedToken: prov.EncryptedToken,
			ExpiresAt:      prov.ExpiresAt,
		})
		if err != nil {
			return apperror.Internal(err)
		}

		if err := s.outbox.Enqueue(txCtx, auditapp.OutboxEvent{
			ID:            s.ids.NewUUID(),
			AggregateType: "employee",
			AggregateID:   emp.ID,
			EventType:     identityapp.EventEmployeeActivationRequested,
			Payload:       payloadBytes,
			OccurredAt:    now,
			AvailableAt:   now,
		}); err != nil {
			return err
		}

		if s.audit != nil {
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actor.UserID,
				Action:        "people.employee_activation_resent",
				ResourceType:  "employee",
				ResourceID:    &emp.ID,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				AfterData: map[string]any{
					"user_id":    emp.UserID.String(),
					"expires_at": prov.ExpiresAt.UTC().Format(time.RFC3339),
				},
			}); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListEmployees returns active employees enriched with their account status and assigned role codes.
func (s *Service) ListEmployees(ctx context.Context, actor auth.Principal, limit int) ([]domain.Employee, error) {
	if err := s.rbac.Authorize(ctx, actor, "employee.read"); err != nil {
		return nil, err
	}
	emps, err := s.repo.ListEmployees(ctx, limit)
	if err != nil {
		return nil, err
	}
	for i := range emps {
		if err := s.enrichEmployee(ctx, &emps[i]); err != nil {
			return nil, err
		}
	}
	return emps, nil
}

// GetEmployee returns a single employee by ID enriched with account status and assigned roles.
func (s *Service) GetEmployee(ctx context.Context, actor auth.Principal, employeeID uuid.UUID) (domain.Employee, error) {
	if err := s.rbac.Authorize(ctx, actor, "employee.read"); err != nil {
		return domain.Employee{}, err
	}
	emp, err := s.repo.GetEmployeeByID(ctx, employeeID)
	if err != nil {
		return domain.Employee{}, err
	}
	if err := s.enrichEmployee(ctx, &emp); err != nil {
		return domain.Employee{}, err
	}
	return emp, nil
}

// UpdateEmployee updates an employee's fullName, phone, and positionTitle with optimistic locking (version).
func (s *Service) UpdateEmployee(ctx context.Context, actor auth.Principal, params UpdateEmployeeParams) (domain.Employee, error) {
	if err := s.rbac.Authorize(ctx, actor, "employee.update"); err != nil {
		return domain.Employee{}, err
	}
	if params.ExpectedVersion < 1 {
		return domain.Employee{}, apperror.Validation("version is required for optimistic locking", apperror.FieldError{
			Field:   "version",
			Message: "must be >= 1",
		})
	}

	now := s.clk.Now()
	var updated domain.Employee
	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		before, err := s.repo.GetEmployeeByIDForUpdate(txCtx, params.ID)
		if err != nil {
			return err
		}
		var fields []apperror.FieldError
		fullName := strings.TrimSpace(params.FullName)
		if fullName == "" {
			fullName = before.FullName
		} else if validate.ExceedsMaxRunes(fullName, validate.MaxNameLength) {
			fields = append(fields, apperror.FieldError{Field: "fullName", Message: fmt.Sprintf("must be at most %d characters", validate.MaxNameLength)})
		}
		phone := strings.TrimSpace(params.Phone)
		if phone == "" {
			phone = before.Phone
		} else {
			normPhone, err := validate.NormalizeAndValidatePhone(phone)
			if err != nil {
				fields = append(fields, apperror.FieldError{Field: "phone", Message: err.Error()})
			} else {
				phone = normPhone
			}
		}
		position := strings.TrimSpace(params.PositionTitle)
		if position == "" {
			position = before.PositionTitle
		} else if validate.ExceedsMaxRunes(position, validate.MaxTitleLength) {
			fields = append(fields, apperror.FieldError{Field: "positionTitle", Message: fmt.Sprintf("must be at most %d characters", validate.MaxTitleLength)})
		}
		if len(fields) > 0 {
			return apperror.Validation("invalid employee payload", fields...)
		}

		after, err := s.repo.UpdateEmployeeOptimistic(txCtx, params.ID, fullName, phone, position, params.ExpectedVersion, now)
		if err != nil {
			return err
		}
		if fullName != before.FullName {
			if _, err := s.identity.UpdateDisplayName(txCtx, after.UserID, fullName); err != nil {
				return err
			}
		}

		if s.audit != nil {
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actor.UserID,
				Action:        "people.employee_updated",
				ResourceType:  "employee",
				ResourceID:    &after.ID,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				BeforeData: map[string]any{
					"full_name":      before.FullName,
					"phone":          before.Phone,
					"position_title": before.PositionTitle,
					"version":        before.Version,
				},
				AfterData: map[string]any{
					"full_name":      after.FullName,
					"phone":          after.Phone,
					"position_title": after.PositionTitle,
					"version":        after.Version,
				},
			}); err != nil {
				return err
			}
		}

		if err := s.enrichEmployee(txCtx, &after); err != nil {
			return err
		}
		updated = after
		return nil
	})
	return updated, err
}

// DeactivateEmployee atomically sets employees.employment_status='inactive', sets users.status='disabled',
// revokes all active sessions, and blocks deactivating the last active Root Admin.
func (s *Service) DeactivateEmployee(ctx context.Context, actor auth.Principal, employeeID uuid.UUID, reason string) (domain.Employee, error) {
	if err := s.rbac.Authorize(ctx, actor, "employee.deactivate"); err != nil {
		return domain.Employee{}, err
	}
	now := s.clk.Now()
	var deactivated domain.Employee

	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		before, err := s.repo.GetEmployeeByIDForUpdate(txCtx, employeeID)
		if err != nil {
			return err
		}
		if err := s.rbac.EnsureNotLastActiveRootAdmin(txCtx, before.UserID); err != nil {
			return err
		}
		after, err := s.repo.DeactivateEmployee(txCtx, before.ID, now)
		if err != nil {
			return err
		}
		if _, err := s.identity.DeactivateUser(txCtx, before.UserID); err != nil {
			return err
		}
		if s.audit != nil {
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actor.UserID,
				Action:        "people.employee_deactivated",
				ResourceType:  "employee",
				ResourceID:    &after.ID,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				Reason:        strings.TrimSpace(reason),
				BeforeData: map[string]any{
					"employment_status": before.EmploymentStatus,
				},
				AfterData: map[string]any{
					"employment_status": after.EmploymentStatus,
					"account_status":    identityapp.UserStatusDisabled,
				},
			}); err != nil {
				return err
			}
		}
		if err := s.enrichEmployee(txCtx, &after); err != nil {
			return err
		}
		deactivated = after
		return nil
	})
	return deactivated, err
}

func (s *Service) enrichEmployee(ctx context.Context, emp *domain.Employee) error {
	if emp == nil {
		return nil
	}
	if s.identity != nil {
		if u, err := s.identity.GetUserByID(ctx, emp.UserID); err == nil {
			emp.AccountStatus = u.Status
		}
	}
	if s.rbac != nil {
		if roles, err := s.rbac.ListUserRoles(ctx, emp.UserID); err == nil {
			codes := make([]string, 0, len(roles))
			for _, r := range roles {
				codes = append(codes, r.Code)
			}
			emp.Roles = codes
		}
	}
	return nil
}

// GetCustomerByID implements CustomerReader.
func (s *Service) GetCustomerByID(ctx context.Context, id uuid.UUID) (domain.Customer, error) {
	return s.repo.GetCustomerByID(ctx, id)
}

// GetCustomerByUserID implements CustomerReader.
func (s *Service) GetCustomerByUserID(ctx context.Context, userID uuid.UUID) (domain.Customer, error) {
	return s.repo.GetCustomerByUserID(ctx, userID)
}

// SetCustomerArchiveChecker wires the Phase 3 active-booking check before archiving a customer.
func (s *Service) SetCustomerArchiveChecker(checker CustomerArchiveChecker) {
	s.archiveChecker = checker
}

// SetWalletProvisionerHook wires the Phase 4 wallet creation hook on online customer registration.
func (s *Service) SetWalletProvisionerHook(hook WalletProvisionerHook) {
	s.walletHook = hook
}

// OnCustomerRegistered implements identityapp.CustomerRegistrationHook, atomically creating an online
// customer profile (and triggering WalletProvisionerHook in Phase 4) within the registration transaction.
func (s *Service) OnCustomerRegistered(ctx context.Context, user identityapp.User, phone string) error {
	_, err := s.CreateCustomerForUser(ctx, user, phone)
	return err
}

// CreateCustomerForUser creates an online customer record bound to user.ID inside the active transaction.
func (s *Service) CreateCustomerForUser(ctx context.Context, user identityapp.User, phone string) (domain.Customer, error) {
	cleanPhone := strings.TrimSpace(phone)
	if cleanPhone == "" {
		cleanPhone = "N/A"
	}
	now := s.clk.Now()
	uid := user.ID
	cust, err := s.repo.CreateCustomer(ctx, domain.Customer{
		ID:        s.ids.NewUUID(),
		UserID:    &uid,
		FullName:  user.DisplayName,
		Phone:     cleanPhone,
		Email:     user.Email,
		Source:    domain.CustomerSourceOnline,
		CreatedAt: now,
	})
	if err != nil {
		return domain.Customer{}, err
	}
	if s.walletHook != nil {
		if err := s.walletHook.EnsureCustomerWallet(ctx, cust.ID, user.ID); err != nil {
			return domain.Customer{}, err
		}
	}
	return cust, nil
}

// CreateWalkInCustomerParams defines inputs for front-desk staff creating a walk-in customer (user_id = NULL).
type CreateWalkInCustomerParams struct {
	FullName        string
	Phone           string
	Email           string
	NationalityCode string
	GovernmentID    string
	Address         string
}

// UpdateCustomerParams defines inputs for staff updating a customer profile with optimistic locking (version).
type UpdateCustomerParams struct {
	ID              uuid.UUID
	FullName        *string
	Phone           *string
	Email           *string
	NationalityCode *string
	GovernmentID    *string
	Address         *string
	ExpectedVersion int
}

// CreateWalkInCustomer creates a walk-in customer profile (user_id = NULL, source = 'walk_in') and records a redacted audit entry.
func (s *Service) CreateWalkInCustomer(ctx context.Context, actor auth.Principal, params CreateWalkInCustomerParams) (domain.Customer, error) {
	if err := s.rbac.Authorize(ctx, actor, "customer.create"); err != nil {
		return domain.Customer{}, err
	}
	fullName := strings.TrimSpace(params.FullName)
	nationality := strings.ToUpper(strings.TrimSpace(params.NationalityCode))
	govID := strings.TrimSpace(params.GovernmentID)
	address := strings.TrimSpace(params.Address)

	var fields []apperror.FieldError
	if fullName == "" {
		fields = append(fields, apperror.FieldError{Field: "fullName", Message: "fullName is required"})
	} else if validate.ExceedsMaxRunes(fullName, validate.MaxNameLength) {
		fields = append(fields, apperror.FieldError{Field: "fullName", Message: fmt.Sprintf("must be at most %d characters", validate.MaxNameLength)})
	}
	phone, phoneErr := validate.NormalizeAndValidatePhone(params.Phone)
	if phoneErr != nil {
		fields = append(fields, apperror.FieldError{Field: "phone", Message: phoneErr.Error()})
	}
	email := strings.ToLower(strings.TrimSpace(params.Email))
	if email != "" {
		normEmail, err := validate.NormalizeAndValidateEmail(email)
		if err != nil {
			fields = append(fields, apperror.FieldError{Field: "email", Message: err.Error()})
		} else {
			email = normEmail
		}
	}
	if validate.ExceedsMaxRunes(nationality, validate.MaxNationalityLength) {
		fields = append(fields, apperror.FieldError{Field: "nationalityCode", Message: fmt.Sprintf("must be at most %d characters", validate.MaxNationalityLength)})
	}
	if validate.ExceedsMaxRunes(govID, validate.MaxGovernmentIDLength) {
		fields = append(fields, apperror.FieldError{Field: "governmentId", Message: fmt.Sprintf("must be at most %d characters", validate.MaxGovernmentIDLength)})
	}
	if validate.ExceedsMaxRunes(address, validate.MaxAddressLength) {
		fields = append(fields, apperror.FieldError{Field: "address", Message: fmt.Sprintf("must be at most %d characters", validate.MaxAddressLength)})
	}
	if len(fields) > 0 {
		return domain.Customer{}, apperror.Validation("invalid customer payload", fields...)
	}

	now := s.clk.Now()
	var created domain.Customer
	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		c, err := s.repo.CreateCustomer(txCtx, domain.Customer{
			ID:              s.ids.NewUUID(),
			UserID:          nil,
			FullName:        fullName,
			Phone:           phone,
			Email:           email,
			NationalityCode: nationality,
			GovernmentID:    govID,
			Address:         address,
			Source:          domain.CustomerSourceWalkIn,
			CreatedAt:       now,
		})
		if err != nil {
			return err
		}
		if s.walletHook != nil {
			if err := s.walletHook.EnsureCustomerWallet(txCtx, c.ID, uuid.Nil); err != nil {
				return err
			}
		}
		if s.audit != nil {
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actor.UserID,
				Action:        "people.customer_created",
				ResourceType:  "customer",
				ResourceID:    &c.ID,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				AfterData: map[string]any{
					"full_name":            c.FullName,
					"phone":                c.Phone,
					"email":                c.Email,
					"source":               c.Source,
					"government_id_masked": domain.MaskGovernmentID(c.GovernmentID),
				},
			}); err != nil {
				return err
			}
		}
		created = c
		return nil
	})
	return created, err
}

// ListCustomers returns cursor-paginated active customers with government_id masked in list items.
func (s *Service) ListCustomers(ctx context.Context, actor auth.Principal, search, rawCursor string, limit int) ([]domain.Customer, *string, error) {
	if err := s.rbac.Authorize(ctx, actor, "customer.read"); err != nil {
		return nil, nil, err
	}
	if limit <= 0 {
		limit = 20
	}
	cursor, err := decodeCustomerCursor(rawCursor)
	if err != nil {
		return nil, nil, err
	}

	rows, err := s.repo.ListCustomers(ctx, search, cursor, limit+1)
	if err != nil {
		return nil, nil, err
	}

	var nextCursor *string
	if len(rows) > limit {
		last := rows[limit-1]
		encoded := encodeCustomerCursor(last.CreatedAt, last.ID)
		nextCursor = &encoded
		rows = rows[:limit]
	}

	for i := range rows {
		rows[i].GovernmentID = domain.MaskGovernmentID(rows[i].GovernmentID)
	}
	return rows, nextCursor, nil
}

// GetCustomer retrieves full customer details for authorized staff.
func (s *Service) GetCustomer(ctx context.Context, actor auth.Principal, customerID uuid.UUID) (domain.Customer, error) {
	if err := s.rbac.Authorize(ctx, actor, "customer.read"); err != nil {
		return domain.Customer{}, err
	}
	return s.repo.GetCustomerByID(ctx, customerID)
}

// UpdateCustomer updates a customer profile with optimistic locking (version) and never logs raw government_id.
func (s *Service) UpdateCustomer(ctx context.Context, actor auth.Principal, params UpdateCustomerParams) (domain.Customer, error) {
	if err := s.rbac.Authorize(ctx, actor, "customer.update"); err != nil {
		return domain.Customer{}, err
	}
	if params.ExpectedVersion < 1 {
		return domain.Customer{}, apperror.Validation("version is required for optimistic locking", apperror.FieldError{
			Field:   "version",
			Message: "must be >= 1",
		})
	}

	now := s.clk.Now()
	var updated domain.Customer
	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		before, err := s.repo.GetCustomerByIDForUpdate(txCtx, params.ID)
		if err != nil {
			return err
		}
		target := before
		var fields []apperror.FieldError
		if params.FullName != nil {
			if trimmed := strings.TrimSpace(*params.FullName); trimmed != "" {
				if validate.ExceedsMaxRunes(trimmed, validate.MaxNameLength) {
					fields = append(fields, apperror.FieldError{Field: "fullName", Message: fmt.Sprintf("must be at most %d characters", validate.MaxNameLength)})
				} else {
					target.FullName = trimmed
				}
			}
		}
		if params.Phone != nil {
			if trimmed := strings.TrimSpace(*params.Phone); trimmed != "" {
				normPhone, err := validate.NormalizeAndValidatePhone(trimmed)
				if err != nil {
					fields = append(fields, apperror.FieldError{Field: "phone", Message: err.Error()})
				} else {
					target.Phone = normPhone
				}
			}
		}
		if params.Email != nil {
			trimmed := strings.ToLower(strings.TrimSpace(*params.Email))
			if trimmed != "" {
				normEmail, err := validate.NormalizeAndValidateEmail(trimmed)
				if err != nil {
					fields = append(fields, apperror.FieldError{Field: "email", Message: err.Error()})
				} else {
					target.Email = normEmail
				}
			} else {
				target.Email = ""
			}
		}
		if params.NationalityCode != nil {
			trimmed := strings.ToUpper(strings.TrimSpace(*params.NationalityCode))
			if validate.ExceedsMaxRunes(trimmed, validate.MaxNationalityLength) {
				fields = append(fields, apperror.FieldError{Field: "nationalityCode", Message: fmt.Sprintf("must be at most %d characters", validate.MaxNationalityLength)})
			} else {
				target.NationalityCode = trimmed
			}
		}
		if params.GovernmentID != nil {
			trimmed := strings.TrimSpace(*params.GovernmentID)
			if validate.ExceedsMaxRunes(trimmed, validate.MaxGovernmentIDLength) {
				fields = append(fields, apperror.FieldError{Field: "governmentId", Message: fmt.Sprintf("must be at most %d characters", validate.MaxGovernmentIDLength)})
			} else {
				target.GovernmentID = trimmed
			}
		}
		if params.Address != nil {
			trimmed := strings.TrimSpace(*params.Address)
			if validate.ExceedsMaxRunes(trimmed, validate.MaxAddressLength) {
				fields = append(fields, apperror.FieldError{Field: "address", Message: fmt.Sprintf("must be at most %d characters", validate.MaxAddressLength)})
			} else {
				target.Address = trimmed
			}
		}
		if len(fields) > 0 {
			return apperror.Validation("invalid customer payload", fields...)
		}

		after, err := s.repo.UpdateCustomerOptimistic(txCtx, target, params.ExpectedVersion, now)
		if err != nil {
			return err
		}
		if after.UserID != nil && after.FullName != before.FullName {
			if _, err := s.identity.UpdateDisplayName(txCtx, *after.UserID, after.FullName); err != nil {
				return err
			}
		}
		if s.audit != nil {
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actor.UserID,
				Action:        "people.customer_updated",
				ResourceType:  "customer",
				ResourceID:    &after.ID,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				BeforeData: map[string]any{
					"full_name":            before.FullName,
					"phone":                before.Phone,
					"email":                before.Email,
					"government_id_masked": domain.MaskGovernmentID(before.GovernmentID),
					"version":              before.Version,
				},
				AfterData: map[string]any{
					"full_name":            after.FullName,
					"phone":                after.Phone,
					"email":                after.Email,
					"government_id_masked": domain.MaskGovernmentID(after.GovernmentID),
					"version":              after.Version,
				},
			}); err != nil {
				return err
			}
		}
		updated = after
		return nil
	})
	return updated, err
}

// ArchiveCustomer soft-archives a customer record (checking CustomerArchiveChecker if wired).
func (s *Service) ArchiveCustomer(ctx context.Context, actor auth.Principal, customerID uuid.UUID, reason string) (domain.Customer, error) {
	if err := s.rbac.Authorize(ctx, actor, "customer.archive"); err != nil {
		return domain.Customer{}, err
	}
	now := s.clk.Now()
	var archived domain.Customer
	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		before, err := s.repo.GetCustomerByIDForUpdate(txCtx, customerID)
		if err != nil {
			return err
		}
		if s.archiveChecker != nil {
			if err := s.archiveChecker.EnsureCustomerCanBeArchived(txCtx, before.ID); err != nil {
				return err
			}
		}
		after, err := s.repo.ArchiveCustomer(txCtx, before.ID, now)
		if err != nil {
			return err
		}
		if s.audit != nil {
			if err := s.audit.Record(txCtx, auditapp.AuditEntry{
				ActorUserID:   &actor.UserID,
				Action:        "people.customer_archived",
				ResourceType:  "customer",
				ResourceID:    &after.ID,
				RequestID:     platformhttp.RequestIDUUIDFromContext(txCtx),
				CorrelationID: platformhttp.CorrelationIDUUIDFromContext(txCtx),
				Reason:        strings.TrimSpace(reason),
				BeforeData: map[string]any{
					"full_name": before.FullName,
				},
			}); err != nil {
				return err
			}
		}
		archived = after
		return nil
	})
	return archived, err
}

// MeProfile represents the authenticated caller's self-service profile across user, customer, or employee records.
type MeProfile struct {
	User     identityapp.User `json:"user"`
	Customer *domain.Customer `json:"customer,omitempty"`
	Employee *domain.Employee `json:"employee,omitempty"`
	Roles    []string         `json:"roles,omitempty"`
}

// UpdateMeParams defines mutable fields for PATCH /api/v1/me (login email is immutable).
type UpdateMeParams struct {
	DisplayName     *string
	Phone           *string
	NationalityCode *string
	GovernmentID    *string
	Address         *string
}

// GetMe returns the caller's own account and profile (contextual ownership strictly bound to principal.UserID).
func (s *Service) GetMe(ctx context.Context, actor auth.Principal) (MeProfile, error) {
	user, err := s.identity.GetUserByID(ctx, actor.UserID)
	if err != nil {
		return MeProfile{}, err
	}
	out := MeProfile{User: user}

	if user.Kind == identityapp.UserKindCustomer {
		if cust, err := s.repo.GetCustomerByUserID(ctx, user.ID); err == nil {
			out.Customer = &cust
		}
	} else {
		if emp, err := s.repo.GetEmployeeByUserID(ctx, user.ID); err == nil {
			_ = s.enrichEmployee(ctx, &emp)
			out.Employee = &emp
		}
		if s.rbac != nil {
			if roles, err := s.rbac.ListUserRoles(ctx, user.ID); err == nil {
				codes := make([]string, 0, len(roles))
				for _, r := range roles {
					codes = append(codes, r.Code)
				}
				out.Roles = codes
			}
		}
	}
	return out, nil
}

// UpdateMe updates the caller's own profile (strictly bound to actor.UserID; login email is immutable).
func (s *Service) UpdateMe(ctx context.Context, actor auth.Principal, params UpdateMeParams) (MeProfile, error) {
	var fields []apperror.FieldError
	if params.DisplayName != nil {
		trimmed := strings.TrimSpace(*params.DisplayName)
		if trimmed == "" {
			fields = append(fields, apperror.FieldError{Field: "displayName", Message: "must not be empty"})
		} else if validate.ExceedsMaxRunes(trimmed, validate.MaxNameLength) {
			fields = append(fields, apperror.FieldError{Field: "displayName", Message: fmt.Sprintf("must be at most %d characters", validate.MaxNameLength)})
		}
	}
	var normalizedPhone *string
	if params.Phone != nil && strings.TrimSpace(*params.Phone) != "" {
		p, err := validate.NormalizeAndValidatePhone(*params.Phone)
		if err != nil {
			fields = append(fields, apperror.FieldError{Field: "phone", Message: err.Error()})
		} else {
			normalizedPhone = &p
		}
	}
	if params.NationalityCode != nil && validate.ExceedsMaxRunes(strings.TrimSpace(*params.NationalityCode), validate.MaxNationalityLength) {
		fields = append(fields, apperror.FieldError{Field: "nationalityCode", Message: fmt.Sprintf("must be at most %d characters", validate.MaxNationalityLength)})
	}
	if params.GovernmentID != nil && validate.ExceedsMaxRunes(strings.TrimSpace(*params.GovernmentID), validate.MaxGovernmentIDLength) {
		fields = append(fields, apperror.FieldError{Field: "governmentId", Message: fmt.Sprintf("must be at most %d characters", validate.MaxGovernmentIDLength)})
	}
	if params.Address != nil && validate.ExceedsMaxRunes(strings.TrimSpace(*params.Address), validate.MaxAddressLength) {
		fields = append(fields, apperror.FieldError{Field: "address", Message: fmt.Sprintf("must be at most %d characters", validate.MaxAddressLength)})
	}
	if len(fields) > 0 {
		return MeProfile{}, apperror.Validation("invalid profile payload", fields...)
	}

	now := s.clk.Now()
	err := s.txRunner.WithinTx(ctx, func(txCtx context.Context) error {
		user, err := s.identity.GetUserByID(txCtx, actor.UserID)
		if err != nil {
			return err
		}

		newDisplayName := user.DisplayName
		if params.DisplayName != nil {
			newDisplayName = strings.TrimSpace(*params.DisplayName)
			if _, err := s.identity.UpdateDisplayName(txCtx, user.ID, newDisplayName); err != nil {
				return err
			}
		}

		if user.Kind == identityapp.UserKindCustomer {
			cust, err := s.repo.GetCustomerByUserID(txCtx, user.ID)
			if err != nil {
				uid := user.ID
				phone := "N/A"
				if normalizedPhone != nil {
					phone = *normalizedPhone
				}
				_, createErr := s.repo.CreateCustomer(txCtx, domain.Customer{
					ID:              s.ids.NewUUID(),
					UserID:          &uid,
					FullName:        newDisplayName,
					Phone:           phone,
					Email:           user.Email,
					NationalityCode: derefTrimUpper(params.NationalityCode),
					GovernmentID:    derefTrim(params.GovernmentID),
					Address:         derefTrim(params.Address),
					Source:          domain.CustomerSourceOnline,
					CreatedAt:       now,
				})
				return createErr
			}

			locked, err := s.repo.GetCustomerByIDForUpdate(txCtx, cust.ID)
			if err != nil {
				return err
			}
			locked.FullName = newDisplayName
			if normalizedPhone != nil {
				locked.Phone = *normalizedPhone
			}
			if params.NationalityCode != nil {
				locked.NationalityCode = strings.ToUpper(strings.TrimSpace(*params.NationalityCode))
			}
			if params.GovernmentID != nil {
				locked.GovernmentID = strings.TrimSpace(*params.GovernmentID)
			}
			if params.Address != nil {
				locked.Address = strings.TrimSpace(*params.Address)
			}
			if _, err := s.repo.UpdateCustomerOptimistic(txCtx, locked, locked.Version, now); err != nil {
				return err
			}
		} else {
			if emp, err := s.repo.GetEmployeeByUserID(txCtx, user.ID); err == nil {
				locked, err := s.repo.GetEmployeeByIDForUpdate(txCtx, emp.ID)
				if err != nil {
					return err
				}
				phone := locked.Phone
				if params.Phone != nil && strings.TrimSpace(*params.Phone) != "" {
					phone = strings.TrimSpace(*params.Phone)
				}
				if _, err := s.repo.UpdateEmployeeOptimistic(txCtx, locked.ID, newDisplayName, phone, locked.PositionTitle, locked.Version, now); err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return MeProfile{}, err
	}
	return s.GetMe(ctx, actor)
}

func derefTrim(p *string) string {
	if p == nil {
		return ""
	}
	return strings.TrimSpace(*p)
}

func derefTrimUpper(p *string) string {
	if p == nil {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(*p))
}

func encodeCustomerCursor(createdAt time.Time, id uuid.UUID) string {
	raw := fmt.Sprintf("%d|%s", createdAt.UTC().UnixNano(), id.String())
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeCustomerCursor(encoded string) (peoplepg.CustomerListCursor, error) {
	trimmed := strings.TrimSpace(encoded)
	if trimmed == "" {
		return peoplepg.CustomerListCursor{HasCursor: false}, nil
	}
	decoded, err := base64.RawURLEncoding.DecodeString(trimmed)
	if err != nil {
		return peoplepg.CustomerListCursor{}, apperror.Validation("invalid cursor", apperror.FieldError{
			Field:   "cursor",
			Message: "malformed pagination cursor",
		})
	}
	parts := strings.SplitN(string(decoded), "|", 2)
	if len(parts) != 2 {
		return peoplepg.CustomerListCursor{}, apperror.Validation("invalid cursor", apperror.FieldError{
			Field:   "cursor",
			Message: "malformed pagination cursor",
		})
	}
	nanos, err := strconv.ParseInt(parts[0], 10, 64)
	if err != nil {
		return peoplepg.CustomerListCursor{}, apperror.Validation("invalid cursor", apperror.FieldError{
			Field:   "cursor",
			Message: "malformed pagination cursor timestamp",
		})
	}
	id, err := uuid.Parse(parts[1])
	if err != nil || id == uuid.Nil {
		return peoplepg.CustomerListCursor{}, apperror.Validation("invalid cursor", apperror.FieldError{
			Field:   "cursor",
			Message: "malformed pagination cursor id",
		})
	}
	return peoplepg.CustomerListCursor{
		HasCursor: true,
		CreatedAt: time.Unix(0, nanos).UTC(),
		ID:        id,
	}, nil
}
