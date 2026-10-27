package store

import (
	"agentrally/api"
	"agentrally/orchestrator/internal/metadata"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sync"
)

var ErrConflict = metadata.ErrConflict
var ErrUnavailable = errors.New("cluster unavailable")

type Store struct {
	Repository metadata.Repository
	mu         sync.Mutex
}

// MembershipID binds grants to an exact CR UID, never a reusable object name.
func MembershipID(cluster, uid string) string {
	b := sha256.Sum256([]byte(cluster + "/" + uid))
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
func (s *Store) Init(ctx context.Context) error {
	id, err := api.NewID()
	if err != nil {
		return err
	}
	_, err = s.Repository.InitIdentity(ctx, id)
	return err
}
func (s *Store) Record(ctx context.Context, kind, id string) (*metadata.ManagementRecord, error) {
	return s.Repository.Record(ctx, kind, id)
}
func (s *Store) EnsureGroup(ctx context.Context, cluster, name, uid, owner string) (*metadata.ManagementRecord, error) {
	if uid == "" {
		return nil, fmt.Errorf("Kubernetes group UID is missing")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var out *metadata.ManagementRecord
	err := s.Repository.Transaction(ctx, func(repo metadata.Repository) error {
		id := MembershipID(cluster, uid)
		var err error
		out, err = repo.Record(ctx, "agentGroup", id)
		if err == nil {
			return nil
		}
		if !errors.Is(err, metadata.ErrNotFound) {
			return err
		}
		out = &metadata.ManagementRecord{ID: id, Spec: metadata.ManagementRecordSpec{Kind: "AgentGroup", ClusterID: cluster, Name: name, UID: uid, AgentGroupID: id, Members: map[string]api.AgentGroupRole{}}}
		if owner != "" {
			out.Spec.Members[owner] = api.RoleOwner
		}
		return repo.CreateRecord(ctx, out)
	})
	return out, err
}
func (s *Store) SetMember(ctx context.Context, group, actor, user string, role api.AgentGroupRole, admin bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.Repository.Transaction(ctx, func(repo metadata.Repository) error {
		return (&Store{Repository: repo}).setMember(ctx, group, actor, user, role, admin)
	})
}
