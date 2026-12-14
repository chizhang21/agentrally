// Package connector serves the Operator's outbound management channel. It
// never opens a Kubernetes connection or stores native request bodies.
package connector

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/metadata"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
)

const MaxMessageBytes = 4 << 20
const onlineGrace = 5 * time.Second

var ErrOffline = errors.New("connector is offline")
var ErrBusy = errors.New("connector already has an active poll")
var ErrOutcomeUnknown = errors.New("connector write outcome is unknown; read the resource before retrying")
var ErrUnauthorized = errors.New("connector credential rejected")
var ErrInvalidResponse = errors.New("invalid connector response")
var ErrUnexpectedResponse = errors.New("unknown connector response")

type Scope struct {
	GroupName    string `json:"groupName"`
	GroupUID     string `json:"groupUID,omitempty"`
	NamespaceUID string `json:"namespaceUID,omitempty"`
}

type Request struct {
	ID        string          `json:"id"`
	Method    string          `json:"method"`
	Resource  string          `json:"resource"`
	Namespace string          `json:"namespace,omitempty"`
	Name      string          `json:"name,omitempty"`
	Body      json.RawMessage `json:"body,omitempty"`
	Limit     int64           `json:"limit,omitempty"`
	Continue  string          `json:"continue,omitempty"`
	Scope     *Scope          `json:"scope,omitempty"`
	Intent    json.RawMessage `json:"intent,omitempty"`
}

type Response struct {
	ID     string          `json:"id"`
	Status int             `json:"status"`
	Body   json.RawMessage `json:"body"`
}

type operation struct {
	request      Request
	revoked      <-chan struct{}
	result       chan Response
	acknowledged *Response
	cancelled    bool
	delivered    bool
}

type session struct {
	pending       chan *operation
	polling       bool
	suspended     bool
	revoked       chan struct{}
	activeTokenID string
	lastPoll      time.Time
	inflight      *operation
}

// Broker allows one in-flight native operation per cluster. Pending payloads
// exist only in memory; the SQL ledger contains hashes and delivery states.
type Broker struct {
	Store    *metadata.Database
	mu       sync.Mutex
	sessions map[string]*session
}

func New(store *metadata.Database) *Broker {
	return &Broker{Store: store, sessions: map[string]*session{}}
}

func (b *Broker) Register(id string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.sessions[id] == nil {
		b.sessions[id] = &session{pending: make(chan *operation, 64)}
	}
}

func (b *Broker) Online(id string) bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	s := b.sessions[id]
	return s != nil && !s.suspended && (s.polling || s.inflight != nil || time.Since(s.lastPoll) < onlineGrace)
}

func tokenHash(value string) string {
	sum := sha256.Sum256([]byte(value))
	return hex.EncodeToString(sum[:])
}

func (b *Broker) IssueToken(ctx context.Context, clusterID, name string) (string, metadata.ConnectorToken, error) {
	b.mu.Lock()
	_, exists := b.sessions[clusterID]
	b.mu.Unlock()
	if !exists || name == "" || len(name) > 80 {
		return "", metadata.ConnectorToken{}, errors.New("invalid connector cluster or token name")
	}
	value, token, err := newRuntimeToken(clusterID, name)
	if err != nil {
		return "", token, err
	}
	if err := b.Store.CreateConnectorToken(ctx, token); err != nil {
		return "", metadata.ConnectorToken{}, err
	}
	return value, token, nil
}

func newRuntimeToken(clusterID, name string) (string, metadata.ConnectorToken, error) {
	id, err := api.NewID()
	if err != nil {
		return "", metadata.ConnectorToken{}, err
	}
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return "", metadata.ConnectorToken{}, err
	}
	value := "arconn_" + base64.RawURLEncoding.EncodeToString(raw)
	token := metadata.ConnectorToken{ID: id, ClusterID: clusterID, Name: name, Prefix: value[:14], Hash: tokenHash(value), CreatedAt: time.Now().UTC()}
	return value, token, nil
}

// IssueEnrollment creates an installation credential, never a polling credential.
func (b *Broker) IssueEnrollment(ctx context.Context, cluster string) (string, time.Time, error) {
	b.mu.Lock()
	_, exists := b.sessions[cluster]
	b.mu.Unlock()
	if !exists {
		return "", time.Time{}, metadata.ErrNotFound
	}
	var raw [32]byte
	if _, err := rand.Read(raw[:]); err != nil {
		return "", time.Time{}, err
	}
	value := "arenroll_" + base64.RawURLEncoding.EncodeToString(raw[:])
	expires := time.Now().UTC().Truncate(time.Second).Add(15 * time.Minute)
	if err := b.Store.SetEnrollment(ctx, cluster, tokenHash(value), expires); err != nil {
		return "", time.Time{}, err
	}
	return value, expires, nil
}

func (b *Broker) Enroll(ctx context.Context, cluster, invitation string) (string, error) {
	b.mu.Lock()
	_, exists := b.sessions[cluster]
	b.mu.Unlock()
	if !exists || len(invitation) != len("arenroll_")+43 || !strings.HasPrefix(invitation, "arenroll_") {
		return "", ErrUnauthorized
	}
	value, token, err := newRuntimeToken(cluster, "enrolled-connector")
	if err != nil {
		return "", err
	}
	err = b.Store.ExchangeEnrollment(ctx, tokenHash(invitation), token)
	if errors.Is(err, metadata.ErrNotFound) {
		return "", ErrUnauthorized
	}
	if err != nil {
		return "", err
	}
	return value, nil
}

func (b *Broker) Tokens(ctx context.Context, clusterID string) ([]metadata.ConnectorToken, error) {
	return b.Store.ConnectorTokens(ctx, clusterID)
}

func (b *Broker) RevokeToken(ctx context.Context, clusterID, id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if err := b.Store.RevokeConnectorToken(ctx, clusterID, id); err != nil {
		return err
	}
	if s := b.sessions[clusterID]; s != nil && s.activeTokenID == id && !s.suspended {
		// Stop accepting work until a new authenticated poll starts. Work
		// already delivered to the Operator retains its unknown-outcome rules.
		s.suspended = true
		close(s.revoked)
		s.lastPoll = time.Time{}
	}
	return nil
}

func (b *Broker) Authenticate(ctx context.Context, clusterID, bearer string) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	_, err := b.credentialID(ctx, clusterID, bearer)
	return err
}

func (b *Broker) credentialID(ctx context.Context, clusterID, bearer string) (string, error) {
	if b.sessions[clusterID] == nil || len(bearer) < 40 || len(bearer) > 128 {
		return "", ErrUnauthorized
	}
	token, err := b.Store.ConnectorTokenByHash(ctx, tokenHash(bearer))
	if err != nil && ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil && !errors.Is(err, metadata.ErrNotFound) {
		return "", err
	}
	if err != nil || token.ClusterID != clusterID || token.RevokedAt != nil {
		return "", ErrUnauthorized
	}
	return token.ID, nil
}

func (b *Broker) Execute(ctx context.Context, clusterID string, req Request) (Response, error) {
	b.mu.Lock()
	s := b.sessions[clusterID]
	if s == nil || s.suspended || !s.polling && s.inflight == nil && time.Since(s.lastPoll) >= onlineGrace {
		if s == nil {
			slog.Debug("Connector management request rejected while offline", "cluster", clusterID, "method", req.Method, "resource", req.Resource, "reason", "unregistered")
		} else {
			slog.Debug("Connector management request rejected while offline", "cluster", clusterID, "method", req.Method, "resource", req.Resource, "polling", s.polling, "inflight", s.inflight != nil, "suspended", s.suspended, "lastPoll", s.lastPoll)
		}
		b.mu.Unlock()
		return Response{}, ErrOffline
	}
	revoked := s.revoked
	b.mu.Unlock()
	id, err := api.NewID()
	if err != nil {
		return Response{}, err
	}
	req.ID = id
	data, err := json.Marshal(req)
	if err != nil || len(data) > MaxMessageBytes {
		return Response{}, fmt.Errorf("connector request exceeds message limit")
	}
	digest := sha256.Sum256(data)
	target := req.Namespace + "/" + req.Name
	if req.Method == "POST" && req.Name == "" {
		var object struct {
			Metadata struct {
				Name string `json:"name"`
			} `json:"metadata"`
		}
		if json.Unmarshal(req.Body, &object) == nil {
			target = req.Namespace + "/" + object.Metadata.Name
		}
	}
	if err := b.Store.CreateConnectorOperation(ctx, metadata.ConnectorOperation{
		ID: id, ClusterID: clusterID, Method: req.Method, Resource: req.Resource,
		Target: target, RequestHash: hex.EncodeToString(digest[:]), State: "Queued",
	}); err != nil {
		return Response{}, err
	}
	op := &operation{request: req, revoked: revoked, result: make(chan Response, 1)}
	select {
	case s.pending <- op:
	case <-ctx.Done():
		_ = b.Store.UpdateConnectorOperation(context.WithoutCancel(ctx), clusterID, id, "Expired", 0)
		return Response{}, ctx.Err()
	default:
		_ = b.Store.UpdateConnectorOperation(ctx, clusterID, id, "Expired", 0)
		return Response{}, ErrBusy
	}
	timer := time.NewTimer(45 * time.Second)
	defer timer.Stop()
	select {
	case response := <-op.result:
		return response, nil
	case <-revoked:
	case <-ctx.Done():
	case <-timer.C:
	}
	b.mu.Lock()
	if op.acknowledged != nil {
		response := *op.acknowledged
		b.mu.Unlock()
		return response, nil
	}
	op.cancelled = true
	delivered := op.delivered
	if s.inflight == op {
		s.inflight = nil
	}
	b.mu.Unlock()
	state := "Expired"
	if delivered {
		state = "Unknown"
	}
	_ = b.Store.UpdateConnectorOperation(context.WithoutCancel(ctx), clusterID, id, state, 0)
	if delivered {
		return Response{}, ErrOutcomeUnknown
	}
	return Response{}, ErrOffline
}

// Poll returns at most one request. It marks delivery before handing bytes to
// HTTP; a lost HTTP response is therefore unknown, never automatically replayed.
func (b *Broker) Poll(ctx context.Context, clusterID, bearer string) (*Request, error) {
	b.mu.Lock()
	// A response or a competing poll must never take ownership of an
	// existing long poll. Serialize credential validation with revocation.
	id, err := b.credentialID(ctx, clusterID, bearer)
	if err != nil {
		b.mu.Unlock()
		return nil, err
	}
	s := b.sessions[clusterID]
	if s.polling || s.inflight != nil {
		slog.Warn("Connector poll rejected while another operation is active", "cluster", clusterID, "polling", s.polling, "inflight", s.inflight != nil)
		b.mu.Unlock()
		return nil, ErrBusy
	}
	if s.revoked == nil || s.suspended {
		s.revoked = make(chan struct{})
		s.suspended = false
	}
	revoked := s.revoked
	s.activeTokenID = id
	s.polling = true
	s.lastPoll = time.Now()
	b.mu.Unlock()
	slog.Debug("Connector poll started", "cluster", clusterID)
	defer func() {
		b.mu.Lock()
		s.polling = false
		if ctx.Err() != nil || s.suspended {
			s.lastPoll = time.Time{}
		} else {
			s.lastPoll = time.Now()
		}
		b.mu.Unlock()
		slog.Debug("Connector poll ended", "cluster", clusterID, "contextError", ctx.Err() != nil)
	}()
	timer := time.NewTimer(28 * time.Second)
	defer timer.Stop()
	for {
		select {
		case <-revoked:
			return nil, ErrUnauthorized
		case op := <-s.pending:
			b.mu.Lock()
			if s.suspended {
				b.mu.Unlock()
				return nil, ErrUnauthorized
			}
			// A replacement poll may arrive before a revoked caller has
			// observed cancellation. Never deliver work from that session.
			if op.cancelled || op.revoked != revoked {
				b.mu.Unlock()
				continue
			}
			s.inflight = op
			op.delivered = true
			b.mu.Unlock()
			slog.Debug("Connector request delivered", "cluster", clusterID, "method", op.request.Method, "resource", op.request.Resource)
			if err := b.Store.UpdateConnectorOperation(ctx, clusterID, op.request.ID, "Delivered", 0); err != nil {
				b.mu.Lock()
				s.inflight = nil
				b.mu.Unlock()
				return nil, err
			}
			return &op.request, nil
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-timer.C:
			return nil, nil
		}
	}
}

func (b *Broker) Acknowledge(ctx context.Context, clusterID string, response Response) error {
	if response.ID == "" || response.Status < 100 || response.Status > 599 || !json.Valid(response.Body) {
		return ErrInvalidResponse
	}
	b.mu.Lock()
	s := b.sessions[clusterID]
	if s == nil {
		b.mu.Unlock()
		return ErrUnauthorized
	}
	op := s.inflight
	if op == nil || op.request.ID != response.ID {
		b.mu.Unlock()
		// A response may outlive the waiting HTTP request or a backend restart.
		// Accept it only when the durable ledger proves this ID was delivered.
		state, err := b.Store.ConnectorOperationState(ctx, clusterID, response.ID)
		if err != nil && !errors.Is(err, metadata.ErrNotFound) {
			return err
		}
		if err != nil || state != "Delivered" && state != "Unknown" && state != "Responded" {
			return ErrUnexpectedResponse
		}
		return b.Store.UpdateConnectorOperation(ctx, clusterID, response.ID, "Responded", response.Status)
	}
	b.mu.Unlock()
	if err := b.Store.UpdateConnectorOperation(ctx, clusterID, response.ID, "Responded", response.Status); err != nil {
		return err
	}
	b.mu.Lock()
	if s.inflight == op {
		s.inflight = nil
		s.lastPoll = time.Now()
		op.acknowledged = &response
		select {
		case op.result <- response:
		default:
		}
	}
	b.mu.Unlock()
	slog.Debug("Connector response acknowledged", "cluster", clusterID, "status", response.Status)
	return nil
}
