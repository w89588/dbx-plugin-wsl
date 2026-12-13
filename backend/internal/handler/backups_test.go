package handler

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/w89588/dbx-plugin-wsl/internal/execx"
)

func awaitJob(t *testing.T, h *Handler, value any) map[string]any {
	t.Helper()
	id := value.(map[string]any)["jobId"].(string)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		snapshot, _ := h.Jobs.Get(id)
		if snapshot["status"] != "running" {
			return snapshot
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("job timeout")
	return nil
}
func TestBackupIntegrityAndRestoreBoundaries(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", filepath.Join(dir, "profile"))
	imports := 0
	importStarted := make(chan struct{}, 1)
	finishImport := make(chan struct{})
	h := New(&fakeExecutor{run: func(_ context.Context, r execx.Request) (execx.Result, error) {
		if len(r.Args) > 1 && r.Args[0] == "--list" && r.Args[1] == "--verbose" {
			return execx.Result{Stdout: "  NAME STATE VERSION\n* TestSource    Stopped    2\n"}, nil
		}
		return execx.Result{}, nil
	}, stream: func(_ context.Context, r execx.Request, _ execx.LineFunc) (execx.StreamResult, error) {
		if r.Args[0] == "--export" {
			return execx.StreamResult{}, os.WriteFile(r.Args[2], []byte("archive"), 0600)
		}
		if r.Args[0] == "--import" {
			imports++
			importStarted <- struct{}{}
			select {
			case <-finishImport:
			case <-time.After(3 * time.Second):
				return execx.StreamResult{ExitCode: 1}, nil
			}
		}
		return execx.StreamResult{}, nil
	}})
	raw, _ := json.Marshal(map[string]any{"name": "TestSource", "directory": dir})
	value, e := call(t, h, "backups/create", string(raw))
	if e != nil {
		t.Fatal(e)
	}
	done := awaitJob(t, h, value)
	if done["status"] != "completed" {
		t.Fatal(done)
	}
	list, e := call(t, h, "backups/list", "{}")
	if e != nil {
		t.Fatal(e)
	}
	encoded, _ := json.Marshal(list)
	var records struct{ Backups []struct{ ID, Path string } }
	json.Unmarshal(encoded, &records)
	if len(records.Backups) != 1 {
		t.Fatal(string(encoded))
	}
	r := records.Backups[0]
	plan, planErr := call(t, h, "backups/plan", string(raw))
	if runtime.GOOS == "windows" && planErr != nil {
		t.Fatal(planErr)
	}
	if planErr == nil && plan.(map[string]any)["basis"] != "archive" {
		t.Fatal(plan)
	}
	next := filepath.Join(dir, "moved.tar")
	relink := func(want string) {
		params, _ := json.Marshal(map[string]string{"id": r.ID, "path": next})
		job, e := call(t, h, "backups/relink", string(params))
		if e != nil {
			t.Fatal(e)
		}
		if snap := awaitJob(t, h, job); snap["status"] != want {
			t.Fatal(snap)
		}
	}
	if err := os.WriteFile(next, []byte("invalid"), 0600); err != nil {
		t.Fatal(err)
	}
	relink("failed")
	checkPath := func(expected string) {
		current, e := call(t, h, "backups/list", "{}")
		if e != nil {
			t.Fatal(e)
		}
		b, _ := json.Marshal(current)
		var v struct {
			Backups []struct {
				Path       string
				VerifiedAt int64
			}
		}
		if json.Unmarshal(b, &v) != nil || len(v.Backups) != 1 || v.Backups[0].Path != expected || v.Backups[0].VerifiedAt <= 0 {
			t.Fatal(string(b))
		}
	}
	checkPath(r.Path)
	if err := os.WriteFile(next, []byte("archive"), 0600); err != nil {
		t.Fatal(err)
	}
	relink("completed")
	checkPath(next)
	r.Path = next
	restore := func(name, location string) (any, bool) {
		raw, _ := json.Marshal(map[string]any{"id": r.ID, "name": name, "location": location})
		v, e := call(t, h, "backups/restore", string(raw))
		return v, e != nil
	}
	if _, blocked := restore("TestSource", filepath.Join(dir, "copy")); !blocked {
		t.Fatal("source overwrite accepted")
	}
	if _, blocked := restore("Clone", dir); !blocked {
		t.Fatal("existing folder accepted")
	}
	if err := os.WriteFile(r.Path, []byte("tampered"), 0600); err != nil {
		t.Fatal(err)
	}
	v, blocked := restore("Clone", filepath.Join(dir, "clone"))
	if blocked {
		t.Fatal("expected asynchronous verification")
	}
	done = awaitJob(t, h, v)
	if done["status"] != "failed" || imports != 0 {
		t.Fatalf("corrupt archive imported: %v %d", done, imports)
	}
	params, _ := json.Marshal(map[string]string{"id": r.ID})
	if err := os.WriteFile(r.Path, []byte("archive"), 0600); err != nil {
		t.Fatal(err)
	}
	v, blocked = restore("Clone", filepath.Join(dir, "clone"))
	if blocked {
		t.Fatal("valid restore rejected")
	}
	select {
	case <-importStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("restore did not reach the import phase")
	}
	_, conflict := call(t, h, "backups/forget", string(params))
	close(finishImport)
	if conflict == nil {
		t.Fatal("removed a record during restore")
	}
	done = awaitJob(t, h, v)
	if done["status"] != "completed" || imports != 1 || done["result"].(map[string]any)["verified"] != true {
		t.Fatalf("valid backup was not restored and verified: %v", done)
	}
	if _, e := call(t, h, "backups/forget", string(params)); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Stat(next); e != nil {
		t.Fatal("forget removed the archive")
	}
	if _, e := call(t, h, "backups/verify", string(params)); e == nil {
		t.Fatal("record still present")
	}
}
