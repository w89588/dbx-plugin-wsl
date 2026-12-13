package handler

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/w89588/dbx-plugin-wsl/internal/execx"
)

func TestContainerSessionIsolationAndJobs(t *testing.T) {
	var commands [][]string
	var streamed [][]string
	ex := &fakeExecutor{
		run: func(ctx context.Context, r execx.Request) (execx.Result, error) {
			commands = append(commands, r.Args)
			return execx.Result{}, nil
		},
		stream: func(ctx context.Context, r execx.Request, line execx.LineFunc) (execx.StreamResult, error) {
			streamed = append(streamed, r.Args)
			return execx.StreamResult{}, nil
		},
	}
	h := New(ex)
	if _, e := call(t, h, "wslc/images/list", `{"sessionId":-1}`); e == nil {
		t.Fatal("invalid session accepted")
	}
	if _, e := call(t, h, "wslc/images/list", `{"sessionId":4}`); e != nil {
		t.Fatal(e)
	}
	if _, e := call(t, h, "wslc/images/list", "{}"); e != nil {
		t.Fatal(e)
	}
	if len(commands) != 2 || strings.Join(commands[0][:2], " ") != "--session 4" || commands[1][0] == "--session" {
		t.Fatal(commands)
	}
	ref := "example.com:5000/demo/app:v1"
	v, e := call(t, h, "wslc/images/push", `{"ref":"example.com:5000/demo/app:v1","sessionId":9}`)
	if e != nil {
		t.Fatal(e)
	}
	if snap := awaitJob(t, h, v); snap["status"] != "completed" || snap["sessionId"] != 9 || !reflect.DeepEqual(streamed[0], []string{"--session", "9", "push", ref}) {
		t.Fatal(snap, streamed)
	}
	id := v.(map[string]any)["jobId"].(string)
	if rows := h.Jobs.List(true); len(rows) != 1 || rows[0]["sessionId"] != 9 {
		t.Fatal("job lost the session", rows)
	}
	other := New(ex)
	v, e = call(t, other, "wslc/images/push", `{"ref":"localhost/a:v1"}`)
	if e != nil {
		t.Fatal(e)
	}
	awaitJob(t, other, v)
	if v.(map[string]any)["jobId"] == id {
		t.Fatal("job id reused")
	}
	if found, _ := other.Jobs.Cancel(id); found {
		t.Fatal("previous process can cancel new job")
	}
	for _, bad := range []string{"--all-tags", "alpine", "repo@sha256:abcd", "demo:tag another"} {
		if _, e := call(t, h, "wslc/images/push", `{"ref":"`+bad+`"}`); e == nil {
			t.Fatal("invalid tag", bad)
		}
	}
	file := filepath.Join(t.TempDir(), "中文 file.txt")
	if err := os.WriteFile(file, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	cp := func(direction, path string, valid bool) {
		t.Helper()
		params, _ := json.Marshal(map[string]any{"id": "dev", "localPath": path, "containerPath": "/data/test file", "direction": direction})
		job, e := call(t, h, "wslc/containers/copy", string(params))
		if valid != (e == nil) {
			t.Fatalf("%s: %v", direction, e)
		}
		if valid {
			awaitJob(t, h, job)
		}
	}
	cp("upload", file, true)
	cp("download", file, false)
	cp("download", file+".new", true)
	cp("upload", "relative", false)
	if !reflect.DeepEqual(streamed[2], []string{"cp", file, "dev:/data/test file"}) || !reflect.DeepEqual(streamed[3], []string{"cp", "dev:/data/test file", file + ".new"}) {
		t.Fatal(streamed)
	}
}

func TestEndpointProjectionAndAdvancedRun(t *testing.T) {
	var run []string
	response := `[{"Config":{"Image":"docker.io/library/postgres:17","Env":["POSTGRES_USER=app","POSTGRES_DB=demo","POSTGRES_PASSWORD=private-value"]},"State":{"Running":true,"Health":{"Status":"healthy"}},"Ports":{"5432/tcp":[{"HostIp":"0.0.0.0","HostPort":"15432"},{"HostIp":"::","HostPort":25432}],"5432/udp":[{"HostPort":"6543"}]}}]`
	h := New(&fakeExecutor{run: func(ctx context.Context, r execx.Request) (execx.Result, error) {
		switch r.Args[0] {
		case "inspect":
			return execx.Result{Stdout: response}, nil
		case "run":
			run = r.Args
			return execx.Result{Stdout: "demo"}, nil
		}
		return execx.Result{}, nil
	}})
	info := func() string {
		env, payload := mcpInvoke(t, h, "wsl_read", "wslc/containers/connections", map[string]any{"id": "dev"})
		encoded, _ := json.Marshal(env)
		if strings.Contains(string(encoded), "private-value") || strings.Contains(string(encoded), "PASSWORD") {
			t.Fatal("credential disclosed")
		}
		b, _ := json.Marshal(payload)
		return string(b)
	}
	data := info()
	for _, item := range []string{"postgres", "127.0.0.1", "15432", "25432", "app", "demo", "healthy"} {
		if !strings.Contains(data, item) {
			t.Fatal(data)
		}
	}
	if strings.Contains(data, "6543") {
		t.Fatal(data)
	}
	response = `{"Config":{"Image":"redis:7","Env":["REDIS_PASSWORD=private-value"]},"NetworkSettings":{"Ports":{"6379/tcp":[{"HostPort":"16379"}]}}}`
	if data = info(); !strings.Contains(data, "16379") || !strings.Contains(data, "redis") {
		t.Fatal(data)
	}
	response = `[{"Env":["private-value"`
	info()
	for _, bad := range []string{`"restart":"always","rm":true`, `"healthInterval":"1s"`, `"healthCmd":"check","healthTimeout":"0s"`, `"gpus":"invalid"`, `"network":"--help"`} {
		if _, e := call(t, h, "wslc/containers/run", `{"image":"demo",`+bad+`}`); e == nil {
			t.Fatal(bad)
		}
	}
	if run != nil {
		t.Fatal("invalid run executed")
	}
	if _, e := call(t, h, "wslc/containers/run", `{"image":"demo","restart":"on-failure","network":"bridge","healthCmd":"pg_isready -q","healthInterval":"30s","healthTimeout":"2s","healthRetries":3,"gpus":"all"}`); e != nil {
		t.Fatal(e)
	}
	expected := []string{"run", "--detach", "--network", "bridge", "--restart", "on-failure", "--gpus", "all", "--health-cmd", "pg_isready -q", "--health-interval", "30s", "--health-timeout", "2s", "--health-retries", "3", "demo"}
	if !reflect.DeepEqual(run, expected) {
		t.Fatal(run)
	}
}

func TestNewMethodAccessAndRequiredFields(t *testing.T) {
	h := New(&fakeExecutor{})
	for _, method := range []string{"wsl/distros/move", "wsl/distros/movePlan", "wsl/distros/compactJob", "wslc/images/push", "wslc/containers/copy", "backups/relink", "backups/plan", "backups/forget", "wsl/distros/import", "wslc/containers/exec", "wsl/distros/exec"} {
		_, data := mcpInvoke(t, h, "wsl_describe", method, nil)
		desc := data["methods"].([]any)[0].(map[string]any)
		if desc["access"] != "full" || desc["inputSchema"].(map[string]any)["required"] == nil {
			t.Fatal(desc)
		}
	}
	for _, method := range []string{"system/folder/select", "system/file/select"} {
		env, _ := mcpInvoke(t, h, "wsl_write", method, map[string]any{})
		if env["isError"] != true {
			t.Fatal(method)
		}
	}
}
