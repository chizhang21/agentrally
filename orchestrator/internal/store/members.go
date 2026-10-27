package store

import (
	"agentrally/api"
	"context"
	"errors"
	"fmt"
)

var ErrForbidden = errors.New("forbidden")

// setMember applies the last-owner invariant inside the metadata transaction.
func (s *Store) setMember(ctx context.Context, agentGroup, actor, user string, role api.AgentGroupRole, admin bool) error {
	p, e := s.Record(ctx, "agentGroup", agentGroup)
	if e != nil {
		return e
	}
	if !admin && p.Spec.Members[actor] != api.RoleOwner {
		return fmt.Errorf("%w: owner access required", ErrForbidden)
	}
	if p.Spec.Members == nil {
		p.Spec.Members = map[string]api.AgentGroupRole{}
	}
	if len(p.Spec.Members) == 0 && role == api.RoleMember {
		return fmt.Errorf("%w: assign an Owner before adding Members", ErrConflict)
	}
	if role != "" && !role.Valid() {
		return fmt.Errorf("invalid agentGroup role")
	}
	if p.Spec.Members[user] == api.RoleOwner && role != api.RoleOwner {
		owners := 0
		for _, r := range p.Spec.Members {
			if r == api.RoleOwner {
				owners++
			}
		}
		if owners <= 1 {
			return fmt.Errorf("%w: cannot remove or downgrade the last Owner", ErrConflict)
		}
	}
	if role == "" {
		delete(p.Spec.Members, user)
	} else {
		p.Spec.Members[user] = role
	}
	return s.Repository.SaveRecord(ctx, p)
}
