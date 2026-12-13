package wsl

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/w89588/dbx-plugin-wsl/internal/apperr"
	"github.com/w89588/dbx-plugin-wsl/internal/winenv"
)

type HistoryParams struct {
	Target string `json:"target"`
}
type CompareParams struct {
	Target   string `json:"target"`
	Filename string `json:"filename"`
}
type configBackup struct {
	Filename string `json:"filename"`
	Modified int64  `json:"modified"`
	Bytes    int64  `json:"bytes"`
}

var backupSuffix = regexp.MustCompile(`^\.bak-[0-9]{8}-[0-9]{6}(-[0-9]+)?$`)

func (s *Service) configPath(ctx context.Context, target string) (string, *apperr.Error) {
	switch strings.ToLower(strings.TrimSpace(target)) {
	case "wslconfig":
		return filepath.Join(winenv.HomeDir(), ".wslconfig"), nil
	case "wslc", "wslcsettings":
		return s.WslcSettingsPath(ctx), nil
	default:
		return "", apperr.InvalidParams("target 必须是 wslconfig 或 wslc", "请检查请求参数", "")
	}
}

func isConfigBackup(path, name string) bool {
	base := filepath.Base(path)
	return strings.HasPrefix(name, base) && backupSuffix.MatchString(strings.TrimPrefix(name, base))
}

func (s *Service) ConfigHistory(ctx context.Context, target string) (any, *apperr.Error) {
	path, e := s.configPath(ctx, target)
	if e != nil {
		return nil, e
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil && !os.IsNotExist(err) {
		return nil, apperr.Internal("读取备份目录失败", err.Error())
	}
	files := []configBackup{}
	for _, entry := range entries {
		if !isConfigBackup(path, entry.Name()) {
			continue
		}
		info, err := entry.Info()
		if err == nil && info.Mode().IsRegular() {
			files = append(files, configBackup{entry.Name(), info.ModTime().UnixMilli(), info.Size()})
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].Modified > files[j].Modified })
	return map[string]any{"files": files}, nil
}

func (s *Service) ConfigCompare(ctx context.Context, p CompareParams) (any, *apperr.Error) {
	configMu.Lock()
	defer configMu.Unlock()
	path, e := s.configPath(ctx, p.Target)
	if e != nil {
		return nil, e
	}
	if !isConfigBackup(path, p.Filename) {
		return nil, apperr.InvalidParams("请选择该配置的历史备份", "", "")
	}
	backup := filepath.Join(filepath.Dir(path), p.Filename)
	info, err := os.Lstat(backup)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxConfigBytes {
		return nil, apperr.Conflict("备份不可用", "请选择有效的配置备份", "")
	}
	raw, err := os.ReadFile(backup)
	if err != nil || len(raw) > maxConfigBytes || !utf8.Valid(raw) || strings.ContainsRune(string(raw), 0) {
		return nil, apperr.Conflict("无法读取 UTF-8 备份", "请检查备份编码及大小", "")
	}
	current, e := readConfigFile(path)
	if e != nil {
		return nil, e
	}
	return map[string]any{"before": current["content"], "after": string(raw), "revision": current["revision"], "filename": p.Filename}, nil
}
