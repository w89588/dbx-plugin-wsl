package wslc

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	sdk "github.com/t8y2/dbx/plugins/sdk/go/dbx-plugin-sdk"
	"github.com/w89588/dbx-plugin-wsl/internal/apperr"
	"github.com/w89588/dbx-plugin-wsl/internal/jobs"
	"github.com/w89588/dbx-plugin-wsl/internal/targetname"
)

func runOptions(p RunParams) ([]string, *apperr.Error) {
	var args []string
	if p.Network != "" {
		if targetname.IsOption(p.Network) || strings.ContainsAny(p.Network, " \r\n\t\x00") {
			return nil, apperr.InvalidParams("网络名称无效", "", "")
		}
		args = append(args, "--network", p.Network)
	}
	switch p.Restart {
	case "", "no":
	case "always", "unless-stopped", "on-failure":
		if p.Rm {
			return nil, apperr.InvalidParams("自动删除与重启策略冲突", "请取消自动删除", "")
		}
		args = append(args, "--restart", p.Restart)
	default:
		return nil, apperr.InvalidParams("重启策略无效", "", "")
	}
	if p.GPUs != "" {
		if p.GPUs != "all" {
			return nil, apperr.InvalidParams("gpus 仅支持 all", "", "")
		}
		args = append(args, "--gpus", "all")
	}
	if p.HealthCmd != "" {
		cmd, e := requireText("healthCmd", p.HealthCmd)
		if e != nil {
			return nil, e
		}
		args = append(args, "--health-cmd", cmd)
	} else if p.HealthInterval != "" || p.HealthTimeout != "" || p.HealthRetries != 0 {
		return nil, apperr.InvalidParams("请填写健康检查命令", "", "")
	}
	for _, arg := range [][2]string{{"--health-interval", p.HealthInterval}, {"--health-timeout", p.HealthTimeout}} {
		if arg[1] == "" {
			continue
		}
		if d, err := time.ParseDuration(arg[1]); err != nil || d <= 0 {
			return nil, apperr.InvalidParams("健康检查时间无效", "请提供正时长，如 10s", "")
		}
		args = append(args, arg[0], arg[1])
	}
	if p.HealthRetries < 0 || p.HealthRetries > 1000 {
		return nil, apperr.InvalidParams("健康检查重试次数无效", "请输入 1 到 1000", "")
	}
	if p.HealthRetries > 0 {
		args = append(args, "--health-retries", strconv.Itoa(p.HealthRetries))
	}
	return args, nil
}

type CopyParams struct {
	ID            string `json:"id"`
	Direction     string `json:"direction"`
	LocalPath     string `json:"localPath"`
	ContainerPath string `json:"containerPath"`
}

func (s *Service) ContainersCopy(emitter *sdk.Emitter, p CopyParams) (any, *apperr.Error) {
	id, e := requireID(p.ID)
	if e != nil {
		return nil, e
	}
	if strings.ContainsAny(id, ":/\\ ") || !strings.HasPrefix(p.ContainerPath, "/") || strings.ContainsAny(p.ContainerPath+p.LocalPath, "\r\n\x00") || !filepath.IsAbs(p.LocalPath) {
		return nil, apperr.InvalidParams("复制路径无效", "请使用本机绝对路径与容器内绝对路径", "")
	}
	local := filepath.Clean(p.LocalPath)
	remote := id + ":" + p.ContainerPath
	args := []string{"cp"}
	switch p.Direction {
	case "upload":
		if st, err := os.Lstat(local); err != nil || !st.Mode().IsRegular() {
			return nil, apperr.InvalidParams("请选择本机普通文件", "", "")
		}
		args = append(args, local, remote)
	case "download":
		if _, err := os.Lstat(local); !os.IsNotExist(err) {
			return nil, apperr.Conflict("本机目标已存在或不可访问", "请选择新的文件名", "")
		}
		if st, err := os.Stat(filepath.Dir(local)); err != nil || !st.IsDir() {
			return nil, apperr.InvalidParams("请选择已存在的父目录", "", "")
		}
		args = append(args, remote, local)
	default:
		return nil, apperr.InvalidParams("复制方向无效", "使用 upload 或 download", "")
	}
	return s.startJob("wslc/containers/copy", emitter, func(ctx context.Context, j *jobs.Job) (any, *apperr.Error) {
		if _, e := s.streamJob(ctx, j, args, j.Line); e != nil || ctx.Err() != nil {
			return nil, e
		}
		return map[string]any{"id": id, "direction": p.Direction}, nil
	})
}

var taggedImage = regexp.MustCompile(`^[a-z0-9][a-z0-9._/-]*(:[0-9]+/[a-z0-9][a-z0-9._/-]*)?:[A-Za-z0-9_][A-Za-z0-9_.-]{0,127}$`)

func (s *Service) ImagesPush(emitter *sdk.Emitter, p ImageInspectParams) (any, *apperr.Error) {
	ref := strings.TrimSpace(p.Ref)
	if !taggedImage.MatchString(ref) || strings.Contains(ref, "//") {
		return nil, apperr.InvalidParams("请指定单个带标签的镜像", "例如 registry.example.com/team/app:v1", "")
	}
	return s.startJob("wslc/images/push", emitter, func(ctx context.Context, j *jobs.Job) (any, *apperr.Error) {
		if _, e := s.streamJobWith(ctx, j, []string{"push", ref}, j.Line, classifyRegistryFailure); e != nil || ctx.Err() != nil {
			return nil, e
		}
		return map[string]any{"ref": ref}, nil
	})
}
