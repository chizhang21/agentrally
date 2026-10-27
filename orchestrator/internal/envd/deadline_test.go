package envd

import (
	"agentrally/orchestrator/internal/execution"
	"net/http"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestDeadlineExtendsShortensAndNeverRevives(t *testing.T) {
	initial := time.Now().Add(150 * time.Millisecond)
	s, err := New(Config{Home: filepath.Join(t.TempDir(), "home"), Deadline: initial})
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	set := func(generation int64, deadline time.Time) error {
		h := make(http.Header)
		h.Set(execution.DeadlineHeader, deadline.Format(time.RFC3339Nano))
		h.Set(execution.GenerationHeader, strconv.FormatInt(generation, 10))
		return s.deadlineHeaders(h)
	}
	if err = set(2, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if err = set(1, initial); err != nil {
		t.Fatal(err)
	}
	time.Sleep(200 * time.Millisecond)
	if s.ctx.Err() != nil {
		t.Fatal("older request rolled deadline back")
	}
	if err = set(3, time.Now().Add(50*time.Millisecond)); err != nil {
		t.Fatal(err)
	}
	select {
	case <-s.ctx.Done():
	case <-time.After(150 * time.Millisecond):
		t.Fatal("shortened deadline did not stop execution")
	}
	if err = set(4, time.Now().Add(time.Second)); err == nil {
		t.Fatal("expired execution revived")
	}
}
