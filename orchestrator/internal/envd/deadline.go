package envd

import (
	"errors"
	"net/http"
	"strconv"
	"time"

	"agentrally/orchestrator/internal/execution"
)

// Execution deadlines carry native generations, preventing a delayed request from
// rolling a newer timeout back. Expiration is latched and never revives.
func (s *Server) deadlineHeaders(h http.Header) error {
	value, generation := h.Get(execution.DeadlineHeader), h.Get(execution.GenerationHeader)
	if value == "" && generation == "" {
		return nil
	}
	deadline, err := time.Parse(time.RFC3339Nano, value)
	if err != nil {
		return errors.New("invalid execution deadline")
	}
	gen, err := strconv.ParseInt(generation, 10, 64)
	if err != nil || gen < 1 {
		return errors.New("invalid execution generation")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ctx.Err() != nil || !s.deadline.IsZero() && !time.Now().Before(s.deadline) {
		s.cancel()
		return errors.New("execution expired")
	}
	if gen < s.deadlineGeneration {
		return nil
	}
	if gen == s.deadlineGeneration && !s.deadline.IsZero() && !s.deadline.Equal(deadline) {
		return errors.New("inconsistent execution deadline")
	}
	if !time.Now().Before(deadline) {
		s.cancel()
		return errors.New("execution expired")
	}
	s.deadlineGeneration = gen
	s.deadline = deadline
	s.scheduleDeadlineLocked()
	return nil
}
func (s *Server) scheduleDeadlineLocked() {
	if s.deadlineTimer != nil {
		s.deadlineTimer.Stop()
	}
	if s.deadline.IsZero() {
		return
	}
	s.deadlineTimer = time.AfterFunc(time.Until(s.deadline), func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if time.Now().Before(s.deadline) {
			s.scheduleDeadlineLocked()
			return
		}
		s.cancel()
	})
}
