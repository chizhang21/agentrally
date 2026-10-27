//go:build !linux

package envd

import "errors"

func (s *Server) ReapOrphans() error {
	return errors.New("agentrally-envd requires Linux process isolation")
}
