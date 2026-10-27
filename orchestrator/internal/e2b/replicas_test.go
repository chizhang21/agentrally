package e2b

import (
	"agentrally/orchestrator/internal/clusters"
	"agentrally/orchestrator/internal/metadata"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"sync"
	"testing"
	"time"
)

type admissionWorker struct {
	Database         metadata.Config
	BindingID, KeyID string
	Profile          Profile
}

func TestAdmissionWorker(t *testing.T) {
	raw := os.Getenv("AGENTRALLY_E2B_ADMISSION_WORKER")
	if raw == "" {
		t.Skip("spawned only by TestAdmissionAcrossProcesses")
	}
	var in admissionWorker
	if err := json.Unmarshal([]byte(raw), &in); err != nil {
		t.Fatal(err)
	}
	ctx, stop := context.WithTimeout(context.Background(), 15*time.Second)
	defer stop()
	var db *metadata.Database
	var err error
	for i := 0; i < 5; i++ {
		db, err = metadata.Open(ctx, in.Database)
		if err == nil {
			break
		}
		if !errors.Is(err, metadata.ErrConflict) {
			t.Fatal(err)
		}
		time.Sleep(time.Duration(i+1) * 20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	s, err := New(db, clusters.Registry{}, map[string]Profile{in.Profile.ID: in.Profile}, "", false)
	if err != nil {
		t.Fatal(err)
	}
	binding, err := db.E2BBinding(ctx, in.BindingID)
	if err != nil {
		t.Fatal(err)
	}
	key, err := db.E2BKey(ctx, in.KeyID)
	if err != nil {
		t.Fatal(err)
	}
	_, _, err = s.reserve(ctx, Access{Binding: binding, Key: key}, CreateRequest{TemplateID: "base"}, in.Profile, 300, "")
	result := 201
	if err != nil {
		result = status(err)
		if result != 429 && result != 409 {
			t.Fatalf("reservation failed: %v", err)
		}
	}
	fmt.Printf("E2B_ADMISSION_STATUS=%d\n", result)
}
func TestAdmissionAcrossProcesses(t *testing.T) {
	s, db, _, a, cfg := fixtureConfig(t, 2)
	raw, _ := json.Marshal(admissionWorker{Database: cfg, BindingID: a.Binding.ID, KeyID: a.Key.ID, Profile: s.Profiles[a.Binding.TemplateAliases["base"]]})
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	var jobs sync.WaitGroup
	outputs := make(chan string, 8)
	for i := 0; i < 8; i++ {
		jobs.Add(1)
		go func() {
			defer jobs.Done()
			cmd := exec.Command(exe, "-test.run=^TestAdmissionWorker$")
			cmd.Env = append(os.Environ(), "AGENTRALLY_E2B_ADMISSION_WORKER="+string(raw))
			out, e := cmd.CombinedOutput()
			if e != nil {
				outputs <- "ERROR: " + string(out)
				return
			}
			outputs <- string(out)
		}()
	}
	jobs.Wait()
	close(outputs)
	successes := 0
	for output := range outputs {
		if strings.HasPrefix(output, "ERROR:") {
			t.Fatal(output)
		}
		if strings.Contains(output, "E2B_ADMISSION_STATUS=201") {
			successes++
		}
	}
	all, err := db.E2BSandboxes(context.Background(), a.Binding.ID)
	if err != nil {
		t.Fatal(err)
	}
	if successes != 2 || len(all) != 2 {
		t.Fatalf("cross-process admission exceeded or lost slots: successful=%d reserved=%d", successes, len(all))
	}
}
