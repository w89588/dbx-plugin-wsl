package wsl

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"

	sdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
	"github.com/w89588/dbx-plugin-wsl/internal/apperr"
	"github.com/w89588/dbx-plugin-wsl/internal/execx"
	"github.com/w89588/dbx-plugin-wsl/internal/jobs"
	"github.com/w89588/dbx-plugin-wsl/internal/winenv"
)

type DiskUsage struct {
	Path      string  `json:"vhdPath"`
	Length    int64   `json:"vhdBytes"`
	Sparse    *bool   `json:"sparse"`
	Allocated *uint64 `json:"allocatedBytes"`
	Free      *uint64 `json:"freeBytes"`
}

func diskUsage(base string) DiskUsage {
	var disk DiskUsage
	if base == "" {
		return disk
	}
	disk.Path = filepath.Join(base, "ext4.vhdx")
	if info, err := os.Stat(disk.Path); err == nil && info.Mode().IsRegular() {
		disk.Length = info.Size()
		disk.Sparse, disk.Allocated = winenv.DiskAttributes(disk.Path)
	}
	if free, e := winenv.FreeDiskBytes(base); e == nil {
		disk.Free = &free
	}
	return disk
}

type MoveParams struct {
	Name     string `json:"name"`
	Location string `json:"location"`
	GUID     string `json:"guid"`
	Source   string `json:"source"`
}

func cleanBase(path string) string { return filepath.Clean(strings.TrimPrefix(path, `\\?\`)) }

func (s *Service) stoppedDisk(ctx context.Context, name string) (winenv.LxssDistro, *apperr.Error) {
	entry, snap, ok, e := s.lookup(ctx, name)
	d := snap.Registry[strings.ToLower(name)]
	if e != nil {
		return d, e
	}
	if !ok {
		return d, apperr.NotFound("发行版不存在", "刷新列表", "")
	}
	if entry.Version != 2 || entry.State != "Stopped" {
		return d, apperr.Conflict("仅支持已停止的 WSL 2 发行版", "请确认版本并先停止发行版", "")
	}
	if d.GUID == "" || !filepath.IsAbs(d.BasePath) || diskUsage(d.BasePath).Length <= 0 {
		return d, apperr.Conflict("无法确认发行版磁盘", "请检查注册信息与 ext4.vhdx", "")
	}
	return d, nil
}

// Reject existing or nested destinations. Do not create or remove anything during planning.
func (s *Service) MovePlan(ctx context.Context, p MoveParams) (map[string]any, *apperr.Error) {
	name, e := validateName(p.Name)
	if e != nil {
		return nil, e
	}
	target := strings.TrimSpace(p.Location)
	if !filepath.IsAbs(target) || strings.HasPrefix(target, `\`) || strings.HasPrefix(target, "/") || strings.ContainsAny(target, "\x00\r\n") {
		return nil, apperr.InvalidParams("请选择本机磁盘上的新目录", "使用绝对路径", "")
	}
	target = filepath.Clean(target)
	d, e := s.stoppedDisk(ctx, name)
	if e != nil {
		return nil, e
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		return nil, apperr.Conflict("目标目录已存在或不可访问", "请使用新目录", "")
	}
	parent, err := filepath.EvalSymlinks(filepath.Dir(target))
	if err != nil || !filepath.IsAbs(parent) || strings.HasPrefix(cleanBase(parent), `\\`) {
		return nil, apperr.InvalidParams("无法访问本机目标父目录", "选择已存在的本机父目录", "")
	}
	source, err := filepath.EvalSymlinks(d.BasePath)
	if err != nil {
		return nil, apperr.Conflict("无法核实源目录", "请检查发行版路径", "")
	}
	target = filepath.Join(cleanBase(parent), filepath.Base(target))
	if rel, err := filepath.Rel(cleanBase(source), target); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return nil, apperr.Conflict("目标不能位于源目录内", "请改用独立目录", "")
	}
	disk := diskUsage(d.BasePath)
	free, err := winenv.FreeDiskBytes(parent)
	if err != nil {
		return nil, apperr.Conflict("无法核实目标可用空间", "请选择其他目录", "")
	}
	if !strings.EqualFold(filepath.VolumeName(cleanBase(source)), filepath.VolumeName(target)) && free < uint64(disk.Length) {
		return nil, apperr.Conflict("目标可用空间小于 VHD 文件长度", "请释放空间或更换磁盘", "")
	}
	return map[string]any{"name": name, "guid": d.GUID, "source": cleanBase(d.BasePath), "location": target, "disk": disk, "freeBytes": free, "lastBackup": s.latestBackup(name)}, nil
}

// A distribution can have concurrent live queries, but disk maintenance
// must not overlap any request that could start that distribution.
type resourceLocks struct {
	mu    sync.Mutex
	users map[string]int // -1 for exclusive access, positive for shared access
}

func (l *resourceLocks) exclusive(key string) (func(), *apperr.Error) {
	return l.reserve(key, true)
}

func (l *resourceLocks) reserve(key string, exclusive bool) (func(), *apperr.Error) {
	key = strings.ToLower(key)
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.users == nil {
		l.users = make(map[string]int)
	}
	n := l.users[key]
	if n < 0 || (exclusive && n != 0) {
		return nil, apperr.Conflict("已有任务在处理该资源", "等待当前任务结束", "")
	}
	if exclusive {
		l.users[key] = -1
	} else {
		l.users[key] = n + 1
	}
	return func() {
		l.mu.Lock()
		defer l.mu.Unlock()
		if l.users[key] <= 1 {
			delete(l.users, key)
		} else {
			l.users[key]--
		}
	}, nil
}

func (s *Service) useDistro(value string) (string, func(), *apperr.Error) {
	name, e := validateName(value)
	if e != nil {
		return "", nil, e
	}
	release, e := s.diskLocks.reserve(name, false)
	return name, release, e
}

// Reserve the distribution before returning a job ID, including for the
// older export, resize and version conversion APIs.
func (s *Service) startDiskJob(name, method string, emitter *sdk.Emitter, task jobs.Task) (any, *apperr.Error) {
	release, e := s.diskLocks.exclusive(name)
	if e != nil {
		return nil, e
	}
	return s.startJob(method, emitter, func(ctx context.Context, j *jobs.Job) (any, *apperr.Error) {
		defer release()
		return task(ctx, j)
	})
}

func (s *Service) DiskJob(emitter *sdk.Emitter, p MoveParams, move bool) (any, *apperr.Error) {
	name, e := validateName(p.Name)
	if e != nil {
		return nil, e
	}
	method := "wsl/distros/compactJob"
	if move {
		method = "wsl/distros/move"
		if p.GUID == "" || p.Source == "" || p.Location == "" {
			return nil, apperr.InvalidParams("缺少迁移预览", "请先调用 movePlan", "")
		}
	}
	return s.startDiskJob(name, method, emitter, func(ctx context.Context, j *jobs.Job) (any, *apperr.Error) {
		d, e := s.stoppedDisk(ctx, name)
		if e != nil {
			return nil, e
		}
		target := cleanBase(d.BasePath)
		args := []string{"--manage", name}
		if move {
			release, e := s.destinations.exclusive(cleanBase(p.Location))
			if e != nil {
				return nil, e
			}
			defer release()
			plan, e := s.MovePlan(ctx, p)
			if e != nil {
				return nil, e
			}
			if p.GUID != d.GUID || p.GUID != plan["guid"] || p.Source != plan["source"] || p.Location != plan["location"] || p.Source != target {
				return nil, apperr.Conflict("发行版或目标已变更", "请重新预览", "")
			}
			target = p.Location
			args = append(args, "--move", target)
		} else {
			args = append(args, "--compact")
		}
		before := diskUsage(d.BasePath)
		j.Line("stdout", "已检查磁盘，正在执行 WSL 磁盘操作。\n")
		if _, e := s.streamJob(ctx, j, execx.Request{Tool: execx.ToolWSL, Args: args}, j.Line); e != nil || ctx.Err() != nil {
			return nil, e
		}
		_, snap, ok, e := s.lookup(ctx, name)
		if e != nil {
			return nil, e
		}
		afterReg := snap.Registry[strings.ToLower(name)]
		after := diskUsage(afterReg.BasePath)
		if !ok || afterReg.GUID != d.GUID || !strings.EqualFold(cleanBase(afterReg.BasePath), target) || after.Length == 0 {
			return nil, apperr.Conflict("WSL 命令已结束，磁盘位置或标识未核实", "保留现场并刷新检查，勿直接重试", "")
		}
		return map[string]any{"name": name, "before": before, "after": after, "verified": true}, nil
	})
}
