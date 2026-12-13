package wsl

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

func TestConfigHistoryAndConflict(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	file := filepath.Join(dir, ".wslconfig")
	original := "\ufeff[wsl2]\r\nmemory=4096MB\r\n"
	if err := os.WriteFile(file, []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	s := &Service{}
	if _, e := s.ConfigWrite(ctx, ConfigWriteParams{Target: "wslconfig", Content: "new", ExpectedRevision: configRevision(true, []byte(original))}); e != nil {
		t.Fatal(e)
	}
	for _, name := range []string{"../.wslconfig.bak-20261010-120000", "settings.yaml.bak-20261010-120000", ".wslconfig.bak-other"} {
		if _, e := s.ConfigCompare(ctx, CompareParams{Target: "wslconfig", Filename: name}); e == nil {
			t.Fatal("unexpected filename", name)
		}
	}
	v, e := s.ConfigHistory(ctx, "wslconfig")
	if e != nil {
		t.Fatal(e)
	}
	files := v.(map[string]any)["files"].([]configBackup)
	if len(files) != 1 {
		t.Fatal(files)
	}
	result, e := s.ConfigCompare(ctx, CompareParams{Target: "wslconfig", Filename: files[0].Filename})
	if e != nil {
		t.Fatal(e)
	}
	diff := result.(map[string]any)
	if diff["after"] != original || diff["before"] != "new" {
		t.Fatal(diff)
	}
	if err := os.WriteFile(file, []byte("external"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, e := s.ConfigWrite(ctx, ConfigWriteParams{Target: "wslconfig", ExpectedRevision: diff["revision"].(string), Content: original}); e == nil || e.Code != "CONFLICT" {
		t.Fatal(e)
	}
}

func TestConfigBackupsNeverReplaceExistingFiles(t *testing.T) {
	dir := t.TempDir()
	prefix := filepath.Join(dir, ".wslconfig.bak-20261213-000000")
	first, err := saveConfigBackup(prefix, []byte("first"))
	if err != nil {
		t.Fatal(err)
	}
	second, err := saveConfigBackup(prefix, []byte("second"))
	if err != nil || first == second {
		t.Fatal(first, second, err)
	}
	for name, expected := range map[string]string{first: "first", second: "second"} {
		raw, err := os.ReadFile(name)
		if err != nil || string(raw) != expected || !isConfigBackup(".wslconfig", filepath.Base(name)) {
			t.Fatal(name, string(raw), err)
		}
	}
	if _, err := saveConfigBackup(filepath.Join(dir, "missing", "settings.yaml.bak-20261213-000000"), nil); err == nil {
		t.Fatal("backup storage failure was ignored")
	}
}
