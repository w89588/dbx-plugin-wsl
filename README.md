# WSL 管理器（DBX 插件）

简体中文 | [English documentation](README.en.md)

一个 [DBX](https://dbxio.com/) 插件，为 Windows Subsystem for Linux 提供可视化管理界面：
WSL 发行版（`wsl`）与 WSL 容器（`wslc`）。

插件是 DBX 包（`.dbxp`），由沙箱工作台 UI 和原生 Go Sidecar 组成。Sidecar 以当前用户权限运行，调用本机的
WSL 工具与 Windows 辅助程序，详见下方权限披露。

## 功能

**WSL 发行版（`wsl`）**

- 发行版列表：实时状态、WSL 版本、VHD 磁盘占用。
- 启动、终止、设为默认、切换 WSL 版本。
- 默认用户、稀疏 VHD、压缩磁盘、调整容量。
- 空闲退出与保活：关闭终端后保持发行版运行、恢复默认或自定义超时，自动备份配置并提示重启生效。详见[保活设置](docs/idle-policy.md)。
- 导出、导入、卸载发行版（二次确认）。
- 查看 OS 版本、内核、磁盘、IP、`/etc/wsl.conf`。
- 打开终端 / 资源管理器，在发行版内执行命令。

**WSL 容器（`wslc`）**

- 容器列表与生命周期：运行、启动、停止、重启、终止、删除、清理。
- 日志（支持跟随）、`exec`、实时资源占用。
- 镜像：列表、拉取（实时进度）、构建、标记、保存/加载、删除、清理。
- 数据卷与网络：创建、检查、删除、连接/断开、清理。
- 实时 `wslc events` 事件流。

**注册表凭据**

- 在插件内登录/登出容器注册表（等价 `docker login`），支持 Docker Hub、GHCR、阿里云 ACR 及私有 `host:port`。
- 私有镜像或 Docker Hub 限流导致拉取/构建失败时，会给出分类原因与一键“去登录”入口，并预填 registry。
- 密码通过 stdin 传给 `wslc`，不持久化、不写日志、不出现在 RPC 错误中。

**其他**

- 命令控制台：以 argv 方式执行任意 `wsl` / `wslc` 命令（不经过 shell），显示 stdout/stderr 与退出码。
- 设置：可视化编辑 `.wslconfig` 与 wslc `settings.yaml`，自动备份。
- 资源实时更新：通过宿主事件流接收变化，原位更新列表、状态和统计，保留滚动位置、搜索焦点与弹窗草稿。支持断线重连，页面隐藏时暂停采集。
- 概览仪表盘、明暗主题、中英文界面、带实时日志与取消功能的任务面板。任务终态可补偿查询；当前 Sidecar 内保留最近 32 个已结束任务，最长 24 小时。
- 配置保存携带修订号，检测外部修改，冲突时保留草稿并拒绝覆盖。
- 侧栏与“设置 → 关于”提供 GitHub 仓库和 Issues 入口；BUG 与建议统一在 GitHub Issues 中提交。

## AI 与 MCP 接入

提供 `wsl_connections`、`wsl_describe`、`wsl_read`、`wsl_manage`、`wsl_write` 五个工具，覆盖插件 96 个管理接口（资源订阅和文件、目录选择器仅供工作台使用）。AI 可以查询本机 WSL 连接（发行版）及 WSLC 容器，执行生命周期管理、命令与文件读写，管理镜像、卷、网络、配置、注册表和后台任务。

通过 DBX 的外部 MCP 服务接入，工具名为 `dbx_wsl__wsl_connections` 等；本版需要 **DBX 0.6.59 或更新版本**以解析工具权限声明，详见[兼容性验证](docs/compatibility.md)。工具分别声明只读、普通写入和完全权限，按需在 DBX 中授权；具体操作仍须取得用户同意。当前 DBX 内置 AI 仅发现已打开的连接型插件，本插件为工作台型插件，因此本版本通过**外部 DBX MCP**使用这些能力。详见[接入与调用示例](docs/mcp.md)。

## 磁盘管理与迁移

在设置里显示高级操作后，打开「发行版 → 管理」。磁盘卡片分别显示 VHD 文件长度、在 Windows 上的实际占用和所在盘可用空间。无法读取的数值显示为未知。已停止的发行版可先查看本机登记信息，点击启动后再读取内部系统详情。

迁移和后台压缩仅支持可识别磁盘的已停止 WSL 2 发行版。建议先校验备份。迁移时选择现有父目录，确认自动填入的新目录尚不存在。核对预览中的源目录、目标目录、容量和最近备份后再提交。插件在命令完成后复核发行版 GUID、新位置和磁盘文件。操作期间请勿关闭 DBX 或从其他程序启动该发行版。中断后先核实磁盘位置，避免直接重试。

## 容器开发

- 「数据库连接」识别 postgres 和 redis 镜像已发布的 5432/tcp 与 6379/tcp，按映射分别列出连接参数。可复制不含密码的 JSON。健康状态取自容器，插件不会测试数据库登录或新建 DBX 连接。容器详情默认隐藏环境变量值，主动勾选显示后复制的详情可能包含密码。
- 在容器管理中上传本机文件或将容器文件下载到新路径。上传可能覆盖容器内的同名文件。创建容器时可指定网络、重启策略、健康检查及 GPU 访问。
- 镜像页支持推送单个带标签的镜像，确认前请核对仓库和标签。切换容器会话前请先停止事件流。已经启动的任务继续使用原会话。

## 备份与恢复

在「备份与恢复」选择发行版和 Windows 备份目录，可使用目录选择器。运行中的发行版需先停止，或勾选停止后备份。备份文件与 SHA-256 记录持久保存；恢复前重新校验，必须使用新名称和不存在的新目录，导入后验证 `/bin/sh` 能否启动。失败时保留文件和新发行版供检查，不删除原发行版。空间预检至少要求 512 MiB 可用空间，但不能保证足以存放整个发行版；备份前应按实际数据量预留空间。

备份前可查看可用空间和预估大小。估算优先参考最近一次成功归档，否则参考 VHD 文件长度。移动过的归档可重新关联，只有大小和 SHA-256 匹配才更新记录。「移除记录」保留归档文件。

## 诊断与资源配置

在「设置」中可以比较和恢复 .wslconfig 或 settings.yaml 的自动备份。恢复时会备份当前文件并校验修订号。外部修改引起冲突时，可对照磁盘内容处理自己的草稿。保存后需自行决定何时重启。

「诊断中心」检查 WSL/WSLC 可执行性、用户盘空间、指定回环端口和可选注册表 HTTPS 连通性，提供依据、时间与建议，支持复制脱敏 JSON 报告。不上传日志，不自动修复。通过 MCP 调用诊断必须使用 `wsl_manage` 或 `wsl_write` 并取得具体探测目标的授权，`wsl_read` 不允许执行诊断。

「资源配置助手」设置内存上限、CPU 数量和交换空间，留空恢复默认；预览前后内容再保存。保留其他配置、注释和换行，使用修订号检测冲突；保存不会关闭 WSL，需另行重启后生效。

## 后台开发环境模板

PostgreSQL 与 Redis 模板仅通过后台 RPC/MCP 提供，不提供页面入口或创建弹窗。模板使用本机回环端口、密码认证和命名数据卷。

## 截图

| 概览 | 发行版 |
| --- | --- |
| ![概览](docs/screenshots/overview.webp) | ![发行版](docs/screenshots/distributions.webp) |

| 容器 | 镜像 |
| --- | --- |
| ![容器](docs/screenshots/containers.webp) | ![镜像](docs/screenshots/images.webp) |

| 注册表凭据 | 拉取认证失败引导 |
| --- | --- |
| ![注册表凭据](docs/screenshots/registry-credentials.webp) | ![认证失败引导](docs/screenshots/registry-auth-error.webp) |

| 命令控制台 | 设置 |
| --- | --- |
| ![命令控制台](docs/screenshots/command-console.webp) | ![设置](docs/screenshots/settings.webp) |

暗色主题：[overview-dark.png](docs/screenshots/overview-dark.webp)。

## 环境要求

| 项 | 要求 |
| --- | --- |
| 操作系统 | Windows 11 + WSL 2（已验证 WSL 3.0.3 / 3.0.4） |
| DBX | 需要 DBX 0.6.59 或更新版本，以支持 MCP 工具权限声明，参见[验证边界](docs/compatibility.md) |
| WSL 容器 | `wslc` 可选；本插件已验证 WSL 3.0.3 / 3.0.4，缺失时发行版功能仍可用 |
| 构建工具 | Go 1.22+、Node.js 22+、`@dbx-app/plugin-cli` |

## 安装

### 官方商店

DBX → 插件中心 → 搜索 **WSL Manager** → 安装。

### GitHub Release（未签名候选）

1. 从 [Releases](https://github.com/w89588/dbx-plugin-wsl/releases) 下载 `com.dbx.wsl-<version>-windows-x64.dbxp`。
2. DBX → 插件中心 → 设置，开启 **允许安装未签名开发包**。
3. 安装本地 `.dbxp`。
4. 从插件快捷入口、命令面板或插件中心打开 **WSL Manager**。

### 从源码构建

```powershell
npm install --no-audit --no-fund @dbx-app/plugin-cli
node node_modules\@dbx-app\plugin-cli\bin\dbx-plugin.js package .
```

产物在 `dist/`。安装与排障见 [docs/installation.md](docs/installation.md)。

## 使用

- **概览**：WSL/wslc 版本、默认发行版、运行数量、快捷操作、最近容器事件。
- **发行版**：管理已安装发行版；详情抽屉包含 OS/内核/磁盘/IP/`wsl.conf`。
- **容器**：运行容器、跟随日志、执行命令、实时统计。
- **镜像**：拉取/构建/删除镜像；私有镜像或限流时打开 **注册表凭据** 登录。
- **数据卷 / 网络**：管理容器存储与网络。
- **命令控制台**：逐参数执行 `wsl` / `wslc` 命令。
- **事件**：容器运行时实时事件。
- **设置**：`.wslconfig` / `settings.yaml` 编辑器、资源采集间隔、危险操作开关。

## 架构

```
DBX 宿主（沙箱 iframe）
  │  window.dbxPlugin.invoke / onEvent        Host API 1
  ▼
ui/index.html（单文件 UI，无外部资源）
  │  Sidecar Protocol v1（stdio，JSON-RPC 2.0）
  ▼
Go Sidecar（backend/）
  ├── wsl.exe   发行版
  └── wslc.exe  WSL 容器
```

- 资源通过 `resources/subscribe` 与 `resources/update` 使用现有 stdio/宿主事件桥持续推送，不是 HTTP SSE，不新增监听端口或网络权限。后台定期采集，内容变化才推送；系统版本信息最多每分钟采集一次。
- 长任务使用 job + `job/output` / `job/end` 事件，可取消。
- 命令以 argv 数组传递，不拼接 shell 字符串。
- UI 为单文件内联 CSS/JS，偏好通过 `dbxPlugin.storage` 持久化。

## 开发

```powershell
# 浏览器开发宿主（会构建 Go Sidecar，无需启动 DBX）
node ..\node_modules\@dbx-app\plugin-cli\bin\dbx-plugin.js dev --path . --port 5190

# 后端测试
cd backend
go vet ./...; go test ./...

# Manifest 安装期规则预检
cd ..
node tools/manifest-check.mjs

# 浏览器交互回归（模拟宿主，不修改真实 WSL 设置）
node tests/ui-smoke.mjs
```

UI 与 Sidecar 的 RPC 契约见 [docs/rpc-contract.md](docs/rpc-contract.md)；发布与商店提交流程见
[docs/releasing.md](docs/releasing.md)。

## 权限与安全

Manifest 只申请：

- `host.workbench`：打开插件工作台、设置标题。
- `host.events`：接收 Sidecar 任务/事件通知。
- `host.binary`：通过原生 Sidecar 执行本地 WSL 工具和 Windows 辅助程序。
- `host.storage`：保存少量 UI 偏好（当前页签、刷新间隔、最近 registry server/username）。

不申请网络、文件系统、剪贴板、数据库、连接或 AI 权限。沙箱 UI 无直接网络访问。原生 Sidecar 以当前用户权限运行，
调用 `wsl.exe` / `wslc.exe`、`wt.exe`（终端回退为 `cmd.exe`）、`explorer.exe`，并通过 `taskkill` 取消进程树；注册表密码通过 `wslc login --password-stdin` 传入，不进入 argv、日志、事件或错误信息。

空闲策略写入当前用户的 `.wslconfig`，已有文件先备份。项目与反馈入口通过 Windows `ShellExecuteW` 调用默认浏览器，打开固定的项目或微软文档 HTTPS 地址，不自动上传日志或提交 Issue。

## 已知限制

- 仅支持 Windows（`windows-x64`）。
- WSL 1 需要启用 Windows 可选组件；否则版本切换只提供 WSL 2。
- `wslc` 功能取决于本机 WSL 版本。
- 文件和目录选择器依赖 Windows PowerShell 与 Windows Forms。无法弹出时可直接填写 Windows 绝对路径。
- `wslc` 3.0.3/3.0.4 无法列出已登录注册表，是否登录以拉取结果为准。

## 贡献

源码：[w89588/dbx-plugin-wsl](https://github.com/w89588/dbx-plugin-wsl)。
功能 BUG 与建议请到[本仓库 Issues](https://github.com/w89588/dbx-plugin-wsl/issues)，先搜索已有记录，再选择 BUG 或建议表单。
请附版本、复现步骤、预期与实际结果和脱敏日志，不要提交密码或令牌。插件中的反馈按钮只打开网页，不自动提交信息。

欢迎反馈问题与建议。构建、测试与贡献要求见 [CONTRIBUTING.md](CONTRIBUTING.md)。

## 许可证

[Apache-2.0](LICENSE)。`backend/sdk/dbx-plugin-sdk` 为 DBX 官方 Apache-2.0 SDK。
