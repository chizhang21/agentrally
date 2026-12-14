package metadata

import (
	"context"
	"errors"
	"time"

	"agentrally/api"
)

var ErrNotFound = errors.New("metadata not found")
var ErrExists = errors.New("metadata already exists")
var ErrConflict = errors.New("resource conflict")

// Repository transactions expose the same operations against one SQL transaction.
// Save methods compare Version and advance it only after a successful write.
type Repository interface {
	Identity(context.Context) (string, error)
	InitIdentity(context.Context, string) (string, error)
	Record(context.Context, string, string) (*ManagementRecord, error)
	Records(context.Context, string) ([]ManagementRecord, error)
	CreateRecord(context.Context, *ManagementRecord) error
	SaveRecord(context.Context, *ManagementRecord) error
	User(context.Context, string) (User, error)
	UserID(context.Context, string) (User, error)
	Users(context.Context) ([]User, error)
	CreateUser(context.Context, User) error
	UpdateUser(context.Context, User) error
	Session(context.Context, string) (Session, error)
	Sessions(context.Context) ([]Session, error)
	CreateSession(context.Context, Session) error
	DeleteSession(context.Context, string) error
	DeleteUserSessions(context.Context, string) error
	CollectSessions(context.Context, time.Time) error
	OIDCIdentity(context.Context, string, string) (OIDCIdentity, error)
	OIDCIdentities(context.Context) ([]OIDCIdentity, error)
	CreateOIDCIdentity(context.Context, OIDCIdentity) error
	CreateOIDCAttempt(context.Context, OIDCAttempt) error
	TakeOIDCAttempt(context.Context, string, string, time.Time) (OIDCAttempt, error)
	CollectOIDCAttempts(context.Context, time.Time) error
	Transaction(context.Context, func(Repository) error) error
	E2BBinding(context.Context, string) (*E2BBinding, error)
	E2BBindings(context.Context) ([]E2BBinding, error)
	CreateE2BBinding(context.Context, *E2BBinding) error
	SaveE2BBinding(context.Context, *E2BBinding) error
	E2BKey(context.Context, string) (*E2BKey, error)
	E2BKeyHash(context.Context, string) (*E2BKey, error)
	E2BKeys(context.Context, string) ([]E2BKey, error)
	CreateE2BKey(context.Context, *E2BKey) error
	SaveE2BKey(context.Context, *E2BKey) error
	E2BSandbox(context.Context, string) (*E2BSandbox, error)
	E2BSandboxes(context.Context, string) ([]E2BSandbox, error)
	CreateE2BSandbox(context.Context, *E2BSandbox) error
	SaveE2BSandbox(context.Context, *E2BSandbox) error
	E2BGrant(context.Context, string) (*E2BGrant, error)
	E2BGrants(context.Context) ([]E2BGrant, error)
	CreateE2BGrant(context.Context, *E2BGrant) error
	SaveE2BGrant(context.Context, *E2BGrant) error
	E2BOperation(context.Context, string) (*E2BOperation, error)
	E2BIdempotency(context.Context, string, string) (*E2BOperation, error)
	E2BOperations(context.Context) ([]E2BOperation, error)
	CreateE2BOperation(context.Context, *E2BOperation) error
	SaveE2BOperation(context.Context, *E2BOperation) error
	CollectE2B(context.Context, time.Time) error
	ToolGatewayGroup(context.Context, string) (*api.ToolGatewayGroup, error)
	ToolGatewayGroups(context.Context) ([]api.ToolGatewayGroup, error)
	SaveToolGatewayGroup(context.Context, *api.ToolGatewayGroup) error
	ToolGatewayKey(context.Context, string) (*ToolGatewayKey, error)
	ToolGatewayKeys(context.Context, string) ([]ToolGatewayKey, error)
	SaveToolGatewayKey(context.Context, *ToolGatewayKey) error
	AllConnectorTokens(context.Context) ([]ConnectorToken, error)
	CreateConnectorToken(context.Context, ConnectorToken) error
	ManagedCredentials(context.Context) ([]ManagedCredential, error)
	CreateManagedCredential(context.Context, ManagedCredential) error
	Ping(context.Context) error
}
