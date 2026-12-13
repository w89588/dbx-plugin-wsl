package handler

import (
	"reflect"
	"runtime"
	"strings"
)

// Descriptions augment the existing wire contract; service validation remains authoritative.
func describeMethod(m mcpMethod) map[string]any {
	schema := mcpSchema(reflect.TypeOf(m.Params))
	props := schema["properties"].(map[string]any)
	field := func(key string, attributes map[string]any) {
		if p, ok := props[key].(map[string]any); ok {
			for k, v := range attributes {
				p[k] = v
			}
		}
	}
	required := func(keys ...string) { schema["required"] = keys }
	d := map[string]any{"method": m.Method, "readOnly": m.ReadOnly, "inputSchema": schema, "description": "当前 Windows 用户的 " + m.Method + " 操作；字段类型来自服务参数。", "preconditions": []string{"使用当前用户可见的资源名称或 ID；服务仍会验证参数及运行时状态"}, "sideEffects": []string{}, "retrySafety": "read-only", "completion": "返回值代表本次调用结果；若包含 jobId，必须继续查询 jobs/get，completed 才表示任务成功。"}
	access, tool := "read", "wsl_read"
	if !m.ReadOnly {
		access, tool = "full", "wsl_write"
		if mcpOrdinaryWrite(m.Method) {
			access, tool = "write", "wsl_manage"
		}
	}
	d["access"] = access
	d["tool"] = tool
	if !m.ReadOnly {
		d["retrySafety"] = "inspect-before-retry"
		d["sideEffects"] = []string{"可能修改本机资源或创建后台任务；超时或断线后先检查实际状态"}
	}
	if strings.Contains(m.Method, "/exec") || m.Method == "console/run" {
		d["sideEffects"] = []string{"执行任意命令，可读写文件、访问网络或删除数据"}
		d["retrySafety"] = "never-automatic"
	}
	if strings.Contains(m.Method, "/remove") || strings.Contains(m.Method, "/prune") || m.Method == "wsl/distros/unregister" {
		d["sideEffects"] = []string{"删除资源，可能永久删除数据；先确认具体目标和备份"}
		d["retrySafety"] = "never-automatic"
	}
	// Include the constraints that cannot be inferred from Go field types.
	switch m.Method {
	case "system/project/open":
		required("target")
	case "wsl/distros/start", "wsl/distros/terminate", "wsl/distros/setDefault", "wsl/distros/info", "wsl/distros/wslconf", "wsl/distros/unregister", "wsl/distros/compact", "wsl/distros/compactJob", "wsl/distros/openTerminal", "wsl/distros/openExplorer", "wsl/distros/install", "backups/plan", "wslc/networks/create", "wslc/networks/inspect", "wslc/volumes/inspect":
		required("name")
	case "wsl/distros/exec":
		required("name", "command")
		d["description"] = "在指定发行版中用 sh -lc 执行命令，command 为字符串。"
		field("timeoutMs", map[string]any{"description": "毫秒，默认 60000，最大 300000"})
	case "wsl/distros/import":
		required("name", "location", "path")
	case "wsl/distros/export":
		required("name", "path")
		field("format", map[string]any{"enum": []string{"tar", "tar.gz", "tar.xz", "vhd"}})
	case "wsl/distros/setVersion":
		required("name", "version")
	case "wsl/distros/sparse":
		required("name", "sparse")
	case "wsl/distros/defaultUser":
		required("name", "user")
	case "wsl/distros/resize":
		required("name", "size")
	case "wsl/distros/manage":
		required("name", "operation")
	case "wslc/containers/start", "wslc/containers/stop", "wslc/containers/restart", "wslc/containers/kill", "wslc/containers/inspect", "wslc/containers/logs", "wslc/containers/remove":
		required("id")
	case "wslc/containers/exec":
		required("id", "command")
		field("command", map[string]any{"minItems": 1, "description": "容器内可执行文件和参数组成的数组"})
	case "wslc/containers/run":
		required("image")
		field("restart", map[string]any{"enum": []string{"no", "always", "unless-stopped", "on-failure"}})
		field("gpus", map[string]any{"enum": []string{"all"}})
		field("healthRetries", map[string]any{"minimum": 0, "maximum": 1000})
		field("healthInterval", map[string]any{"description": "正时长，如 30s，需提供 healthCmd"})
		field("healthTimeout", map[string]any{"description": "正时长，如 5s，需提供 healthCmd"})
	case "wslc/images/inspect", "wslc/images/pull":
		required("ref")
	case "wslc/images/load":
		required("path")
	case "wslc/images/save":
		required("path", "refs")
	case "wslc/images/remove":
		required("refs")
	case "wslc/images/tag":
		required("source", "target")
	case "wslc/images/build":
		required("path", "tag")
	case "wslc/volumes/remove", "wslc/networks/remove":
		required("names")
	case "wslc/networks/connect", "wslc/networks/disconnect":
		required("network", "container")
	case "wslc/registry/login":
		required("username", "password")
		field("password", map[string]any{"writeOnly": true})
	case "console/run":
		required("tool")
		field("tool", map[string]any{"enum": []string{"wsl", "wslc"}})
	}
	switch m.Method {
	case "wsl/distros/movePlan":
		required("name", "location")
		d["description"] = "预检已停止的 WSL 2 发行版与本机新目录，返回迁移所需 guid、source、location。"
		d["sideEffects"] = []string{"访问指定路径，不迁移文件"}
	case "wsl/distros/move":
		required("name", "location", "guid", "source")
		d["description"] = "按 movePlan 结果迁移已停止的发行版，完成后复核路径和 GUID。"
		d["sideEffects"] = []string{"移动发行版磁盘，请先确认备份、源位置及目标。中断后检查实际位置。"}
		d["retrySafety"] = "never-automatic"
	case "wsl/distros/compactJob":
		d["description"] = "异步压缩已停止的 WSL 2 发行版，返回前后磁盘信息。"
	case "backups/plan":
		d["description"] = "检查指定目录剩余空间，按最近归档或磁盘文件长度估算，不保证足够。"
		d["sideEffects"] = []string{"访问指定目录，不创建备份"}
	case "backups/relink":
		required("id", "path")
		d["description"] = "异步核对文件大小、SHA-256，匹配后修改记录中的归档路径。"
	case "backups/forget":
		required("id")
		d["description"] = "移除备份记录，保留文件。"
		d["retrySafety"] = "never-automatic"
	case "system/config/history", "system/config/compare":
		required("target")
		field("target", map[string]any{"enum": []string{"wslconfig", "wslc"}})
		d["description"] = "列出自动保存的配置备份。"
		if m.Method == "system/config/compare" {
			required("target", "filename")
			d["description"] = "比较当前文件和所选备份，返回 before、after 和当前 revision。"
		}
	case "wslc/containers/connections":
		required("id")
		d["description"] = "只读获取 PostgreSQL 与 Redis 映射地址和健康状态，不返回密码。"
	case "wslc/containers/copy":
		required("id", "direction", "localPath", "containerPath")
		field("direction", map[string]any{"enum": []string{"upload", "download"}})
		d["description"] = "使用 Windows 与容器的绝对路径复制文件。"
		d["sideEffects"] = []string{"上传可能覆盖容器目标；下载要求新路径。"}
		d["retrySafety"] = "never-automatic"
	case "wslc/images/push":
		required("ref")
		d["description"] = "推送显式指定的单个带标签镜像，例如 registry.example.com/team/app:v1。"
		d["sideEffects"] = []string{"向远端仓库上传镜像，可能更新已有标签。需明确授权仓库和标签。"}
		d["retrySafety"] = "never-automatic"
	case "templates/catalog":
		d["description"] = "列出 PostgreSQL/Redis 模板及本机创建记录。记录不代表运行或就绪，使用 templates/status 检查。"
	case "templates/plan", "templates/create":
		required("kind", "name", "port")
		field("kind", map[string]any{"enum": []string{"postgres", "redis"}})
		field("name", map[string]any{"pattern": "^[a-z][a-z0-9-]{2,30}$", "description": "唯一环境名称；创建后保留记录，重建使用新名称"})
		field("port", map[string]any{"minimum": 1, "maximum": 65535, "description": "必填本机端口；推荐 PostgreSQL 5432、Redis 6379，仅绑定 127.0.0.1"})
		d["description"] = "预览本机开发环境的固定镜像、数据卷、端口及副作用；不访问网络或写入资源。"
		if m.Method == "templates/create" {
			required("kind", "name", "port", "password")
			field("password", map[string]any{"writeOnly": true, "description": "12–128 UTF-8 字节，无 CR/LF/NUL；不保存在记录或任务输出。容器 inspect 和宿主输入可能包含凭据。"})
			d["description"] = "创建带密码认证和持久化卷的开发容器，等待健康检查；不创建 DBX 数据库连接。"
			d["preconditions"] = []string{"已预览并获得具体创建授权；WSLC 可用，注册表可访问，本机端口可用", "同名容器或数据卷不得属于其他资源；已有记录只可复用完全匹配且健康的环境"}
			d["sideEffects"] = []string{"拉取镜像、保存不含密码的环境记录、创建数据卷和后台容器", "临时环境文件传递密码并在正常退出/取消时清理；进程被强制结束可能遗留文件", "失败保留已创建资源；同名重试不修改密码，不自动重新初始化"}
			d["completion"] = "新建返回 jobId，查询 jobs/get 至 completed，再查询 templates/status。复用返回 reused=true 和 ready=true，无 jobId。失败/取消可能已有资源。"
		}
	case "templates/status":
		required("name")
		d["description"] = "按本地记录检查资源归属、容器运行与健康状态，返回不含密码的连接信息。"
	case "system/resources/read":
		d["description"] = "读取当前用户 .wslconfig 的资源限制和 revision；不会修改配置或启动 WSL。"
	case "system/resources/preview", "system/resources/apply":
		required("expectedRevision")
		field("memoryMB", map[string]any{"minimum": 256, "maximum": 1048576, "description": "单位 MiB；省略恢复默认"})
		field("swapMB", map[string]any{"minimum": 0, "maximum": 1048576, "description": "单位 MiB；0 禁用，省略恢复默认"})
		field("processors", map[string]any{"minimum": 1, "maximum": runtime.NumCPU(), "description": "逻辑 CPU 数量；省略恢复默认"})
		d["description"] = "基于最新 revision 预览或保存内存、CPU、交换空间配置，保留其他配置与注释。"
		d["preconditions"] = []string{"先调用 system/resources/read，传回其 expectedRevision；冲突时重新读取并重新确认差异"}
		if m.Method == "system/resources/apply" {
			d["sideEffects"] = []string{"备份并修改当前用户 .wslconfig，影响其全部 WSL 2 发行版", "不会自动关闭 WSL；须另行重启才能应用"}
		}
	case "system/config/write", "system/wsl/idle/write":
		required("expectedRevision")
		d["preconditions"] = []string{"先读取对应配置及 revision；不能在冲突后用新 revision 直接覆盖旧草稿"}
		d["sideEffects"] = []string{"备份并修改配置文件；不自动关闭 WSL"}
		if m.Method == "system/config/write" {
			required("target", "content", "expectedRevision")
			field("target", map[string]any{"enum": []string{"wslconfig", "wslc"}})
		} else {
			required("mode", "expectedRevision")
			field("mode", map[string]any{"enum": []string{"default", "keepAlive", "custom"}})
		}
	case "backups/create":
		required("name")
		field("stopBeforeBackup", map[string]any{"default": false, "description": "运行中必须显式同意停止所选发行版；会中断其中的进程"})
		d["sideEffects"] = []string{"写入 tar 备份和 SHA-256 记录；选择 stopBeforeBackup 时停止源发行版，不自动重新启动"}
		d["preconditions"] = []string{"源发行版存在，备份盘空间足够；运行中数据库先做应用级备份"}
	case "backups/verify":
		required("id")
		d["description"] = "异步检查备份文件大小和 SHA-256；返回 jobId，不代表校验通过。"
	case "backups/restore":
		required("id", "name", "location")
		d["preconditions"] = []string{"备份完整；目标发行版名和安装目录均为新值"}
		d["sideEffects"] = []string{"校验备份、导入新 WSL 2 发行版并检查启动；失败保留新资源供检查，不覆盖原发行版"}
	case "diagnostics/run":
		field("ports", map[string]any{"maxItems": 16, "items": map[string]any{"type": "integer", "minimum": 1, "maximum": 65535}})
		field("registry", map[string]any{"description": "可选主机名或主机:端口，不含协议、路径或凭据；GET HTTPS /v2/ 不跟随重定向"})
		d["description"] = "脱敏诊断 WSL/WSLC、用户盘空间、回环端口和可选注册表；通过 MCP 使用 wsl_manage 或 wsl_write，只代表检查时刻。"
		d["preconditions"] = []string{"先取得用户对具体诊断目标和端口的授权；MCP 只读工具不可调用，包括未指定 registry 或 ports 时"}
		d["sideEffects"] = []string{"临时绑定后释放指定回环端口；可选匿名 HTTPS 请求；不自动修复"}
	case "wsl/distros/info", "wsl/distros/wslconf":
		d["sideEffects"] = []string{"可能启动已停止的发行版，执行其启动流程"}
	case "jobs/get", "jobs/cancel", "wslc/events/stop":
		required("jobId")
		d["preconditions"] = []string{"jobId 必须来自当前 sidecar；结束任务最多保留 32 个且最长 24 小时，重启会清空"}
	case "wslc/containers/logs":
		d["retrySafety"] = "read-only-if-follow-false"
		d["accessWhenFollowTrue"] = "full"
		d["toolWhenFollowTrue"] = "wsl_write"
		d["completion"] = "follow=false 同步返回；follow=true 必须用 wsl_write 并返回 jobId，结束后 jobs/cancel。"
	}
	return d
}
