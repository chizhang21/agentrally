package envd

import (
	pb "agentrally/orchestrator/internal/envdpb/process"
	"connectrpc.com/connect"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func awaitProcess(t *testing.T, p *process) {
	t.Helper()
	end := time.Now().Add(4 * time.Second)
	for time.Now().Before(end) {
		p.mu.Lock()
		done := p.done
		p.mu.Unlock()
		if done {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("process did not terminate")
}
func TestProcessQuotaOutputAndLifetime(t *testing.T) {
	s, err := New(Config{Home: filepath.Join(t.TempDir(), "home"), Limits: Limits{MaxProcesses: 1, MaxProcessSeconds: 1, MaxProcessOutputBytes: 32}})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	start := func(command string) (*process, error) {
		return s.start(&pb.StartRequest{Process: &pb.ProcessConfig{Cmd: "/bin/sh", Args: []string{"-c", command}}})
	}
	p, err := start("sleep 30")
	if err != nil {
		t.Fatal(err)
	}
	if _, err = start("touch should-not-exist"); connect.CodeOf(err) != connect.CodeResourceExhausted {
		t.Fatal("process quota not enforced", err)
	}
	awaitProcess(t, p)
	p.mu.Lock()
	failure := p.failure
	p.mu.Unlock()
	if connect.CodeOf(failure) != connect.CodeDeadlineExceeded {
		t.Fatal("process lifetime not enforced", failure)
	}
	if _, err = os.Stat(filepath.Join(s.cfg.Home, "should-not-exist")); !os.IsNotExist(err) {
		t.Fatal("rejected process ran")
	}
	p, err = start("printf '%0100d' 1")
	if err != nil {
		t.Fatal(err)
	}
	awaitProcess(t, p)
	p.mu.Lock()
	failure = p.failure
	p.mu.Unlock()
	if connect.CodeOf(failure) != connect.CodeResourceExhausted {
		t.Fatal("output cap not enforced", failure)
	}
}
func TestChildrenCannotOutliveCompletedHandle(t *testing.T) {
	s, err := New(Config{Home: filepath.Join(t.TempDir(), "home")})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	p, err := s.start(&pb.StartRequest{Process: &pb.ProcessConfig{Cmd: "/bin/sh", Args: []string{"-c", "sleep 30 </dev/null >/dev/null 2>&1 & echo $! > child.pid"}}})
	if err != nil {
		t.Fatal(err)
	}
	awaitProcess(t, p)
	raw, err := os.ReadFile(filepath.Join(s.cfg.Home, "child.pid"))
	if err != nil {
		t.Fatal(err)
	}
	end := time.Now().Add(time.Second)
	for time.Now().Before(end) {
		status, err := os.ReadFile("/proc/" + strings.TrimSpace(string(raw)) + "/status")
		if os.IsNotExist(err) || strings.Contains(string(status), "State:\tZ") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("descendant survived completed handle")
}
