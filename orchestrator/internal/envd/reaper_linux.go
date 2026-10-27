//go:build linux

package envd

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// ReapOrphans is enabled only by the daemon executable. Registered direct
// children remain owned by exec.Cmd.Wait; this loop reaps adopted descendants.
func (s *Server) ReapOrphans() error {
	if err := unix.Prctl(unix.PR_SET_CHILD_SUBREAPER, 1, 0, 0, 0); err != nil {
		return err
	}
	go func() {
		ticker := time.NewTicker(200 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-s.ctx.Done():
				return
			case <-ticker.C:
				files, _ := filepath.Glob("/proc/self/task/*/children")
				s.mu.Lock()
				for _, path := range files {
					data, err := os.ReadFile(path)
					if err != nil {
						continue
					}
					for _, value := range strings.Fields(string(data)) {
						pid, e := strconv.Atoi(value)
						if e != nil {
							continue
						}
						if _, managed := s.processes[uint32(pid)]; managed {
							continue
						}
						var status syscall.WaitStatus
						_, _ = syscall.Wait4(pid, &status, syscall.WNOHANG, nil)
					}
				}
				s.mu.Unlock()
			}
		}
	}()
	return nil
}
