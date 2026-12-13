//go:build windows

package wsl

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/w89588/dbx-plugin-wsl/internal/execx"
	"github.com/w89588/dbx-plugin-wsl/internal/jobs"
	"github.com/w89588/dbx-plugin-wsl/internal/winenv"
)

type diskTestHost struct {
	state, base, guid string
	calls             [][]string
	noChange          bool
}

func (d *diskTestHost) Resolve(execx.Tool) (string, error) { return "test", nil }
func (d *diskTestHost) Run(ctx context.Context, r execx.Request) (execx.Result, error) {
	return execx.Result{Stdout: " NAME STATE VERSION\n* Dev    " + d.state + "    2\n"}, nil
}
func (d *diskTestHost) Stream(ctx context.Context, r execx.Request, line execx.LineFunc) (execx.StreamResult, error) {
	d.calls = append(d.calls, r.Args)
	if len(r.Args) == 4 && !d.noChange {
		if e := os.Rename(d.base, r.Args[3]); e != nil {
			return execx.StreamResult{}, e
		}
		d.base = r.Args[3]
	}
	return execx.StreamResult{}, nil
}
func (d *diskTestHost) registry() (winenv.Lxss, error) {
	return winenv.Lxss{Distros: []winenv.LxssDistro{{DistributionName: "Dev", GUID: d.guid, BasePath: d.base, Version: 2}}}, nil
}

func TestDiskPlanMoveAndCompact(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("LOCALAPPDATA", dir)
	host := &diskTestHost{state: "Stopped", base: filepath.Join(dir, "source"), guid: "dev-guid"}
	if err := os.Mkdir(host.base, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(host.base, "ext4.vhdx"), make([]byte, 8192), 0600); err != nil {
		t.Fatal(err)
	}
	s := New(host, jobs.NewManager())
	s.readRegistry = host.registry
	p := MoveParams{Name: "Dev", Location: filepath.Join(dir, "目标 space")}
	check := func(move bool, status string) {
		t.Helper()
		job, e := s.DiskJob(nil, p, move)
		if e != nil {
			t.Fatal(e)
		}
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); {
			snap, _ := s.Jobs.Get(job.(map[string]any)["jobId"].(string))
			if snap["status"] != "running" {
				if snap["status"] != status {
					t.Fatalf("want %s got %#v", status, snap)
				}
				return
			}
			time.Sleep(time.Millisecond)
		}
		t.Fatal("job did not finish")
	}
	ctx := context.Background()
	for _, bad := range []string{dir, "relative", filepath.Join(host.base, "nested")} {
		if _, e := s.MovePlan(ctx, MoveParams{Name: "Dev", Location: bad}); e == nil {
			t.Fatalf("accepted %s", bad)
		}
	}
	release, e := s.diskLocks.exclusive("dEV")
	if e != nil {
		t.Fatal(e)
	}
	if _, e := s.DistroInfo(ctx, "Dev"); e == nil || e.Code != "CONFLICT" {
		t.Fatal("live details bypassed disk maintenance", e)
	}
	if _, e := s.DistroExec(ctx, ExecParams{Name: "Dev", Command: "true"}); e == nil || e.Code != "CONFLICT" {
		t.Fatal("command bypassed disk maintenance", e)
	}
	if _, e := s.DistroCompact(ctx, "Dev"); e == nil {
		t.Fatal("synchronous compact bypassed the disk lock")
	}
	if _, e := s.DistroResize(ctx, nil, ResizeParams{Name: "Dev", Size: "64GB"}); e == nil {
		t.Fatal("resize bypassed the disk lock")
	}
	if _, e := s.BackupCreate(ctx, nil, BackupCreateParams{Name: "Dev", Directory: filepath.Join(dir, "backup")}); e == nil {
		t.Fatal("backup bypassed the disk lock")
	}
	if _, e := os.Stat(filepath.Join(dir, "backup")); !os.IsNotExist(e) {
		t.Fatal("busy disk created a backup folder")
	}
	if _, e := s.DiskJob(nil, p, false); e == nil {
		t.Fatal("concurrent job accepted")
	}
	release()
	host.state = "Running"
	if _, e := s.MovePlan(ctx, p); e == nil {
		t.Fatal("running distribution accepted")
	}
	host.state = "Stopped"
	plan, e := s.MovePlan(ctx, p)
	if e != nil {
		t.Fatal(e)
	}
	if _, err := os.Stat(p.Location); !os.IsNotExist(err) {
		t.Fatal("preview created the target")
	}
	disk := plan["disk"].(DiskUsage)
	if disk.Sparse == nil || disk.Allocated == nil || disk.Length != 8192 {
		t.Fatal(disk)
	}
	p.GUID = "different"
	p.Source = plan["source"].(string)
	p.Location = plan["location"].(string)
	check(true, "failed")
	if len(host.calls) > 0 {
		t.Fatal("stale plan executed")
	}
	p.GUID = host.guid
	unlock, e := s.destinations.exclusive(p.Location)
	if e != nil {
		t.Fatal(e)
	}
	check(true, "failed")
	unlock()
	if len(host.calls) != 0 {
		t.Fatal("two jobs could use the same destination")
	}
	_, first, e := s.useDistro("Dev")
	if e != nil {
		t.Fatal(e)
	}
	_, second, e := s.useDistro("dev")
	if e != nil {
		t.Fatal("ordinary queries should not exclude each other", e)
	}
	first()
	if _, e := s.DiskJob(nil, p, true); e == nil || e.Code != "CONFLICT" {
		t.Fatal("move started while a live request was active", e)
	}
	second()
	host.noChange = true
	check(true, "failed") // successful command without a move must not pass
	host.noChange = false
	check(true, "completed")
	check(false, "completed")
	if !strings.EqualFold(host.base, p.Location) || strings.Join(host.calls[1][:3], " ") != "--manage Dev --move" || strings.Join(host.calls[2], " ") != "--manage Dev --compact" {
		t.Fatal(host.calls)
	}
}
