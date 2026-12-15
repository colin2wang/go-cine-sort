# Cine Sort — AI 代理项目指令

Wails v3.1.0 Windows 桌面应用（Go 1.27 后端 + Vue 3.5/TS/pnpm 前端），产物为单个便携式 exe。

## 命令

**不要主动编译、测试和打包，用户会自己做这些事情**；以下命令仅在用户明确要求时执行。

- Go 测试与检查：`go test ./...`、`go vet ./...`（仓库根执行）
- 前端类型检查：`pnpm -C frontend exec vue-tsc --noEmit`
- 完整构建：`.\build.ps1`（可 `-SkipInstall`），产出 `build/bin/cine-sort.exe`；图标单独由 `.\generate-icon.ps1` 生成，构建只校验其存在。
- 前端开发：`wails3 dev`（前后端联动）或 `pnpm -C frontend run dev`

## 架构

`app.go`（Wails 绑定）→ `internal/service` 流水线 → `scanner` 扫描清洗 → `douban` 抓取 → `organizer` 建目录/归档 → `store` SQLite 持久化；IMDb 评分经 `internal/imdb` 调用免 key 的 Agregarr IMDb Ratings API（`https://api.agregarr.org/api/ratings`，IMDb 官方数据集来源；IMDb 自家 GraphQL 端点被 CloudFront/WAF 403 拦截，勿再使用）；`internal/thumb` 是独立的缩略图 SQLite 库（`thumbs.db` 与 cine_sort.db 同目录，以海报图片名称如 `p2638827823` 为主键，JPEG 有损压缩、最大高度由 `thumb_height` 控制默认 200，懒生成；原图一律从网络下载，不读本地已归档海报文件），供「历史记录」海报归档与「缩略图库」管理页（`/thumbs`）使用，「历史记录」详情头部海报优先选竖图（按缩略图库宽高判断）；`internal/youtube` 提供「YouTube 归档」页的按上传者分类移动（`PlanYouTubeSort`/`StartYouTubeSort` 绑定，后台任务 + 进度事件）。`internal/netclient` 是所有外部 HTTP 的统一出口，经 `internal/cache`（go-cache，TTL 1h）记录并回放响应；`internal/model` 是前后端 JSON 契约的唯一来源；`frontend/bindings` 由 `wails3 generate bindings` 生成且已提交，修改 Go 绑定后必须同步更新。

## 项目特有注意事项

- 数据库 `cine_sort.db`、日志生成在**可执行程序同目录**（便携式，`config.Dir()` 基于 `os.Executable()`），不是 AppData；不要改回 `os.UserConfigDir()`。
- 配置拆分为 `configs/` 目录（exe 同目录）下的 `movie.yml`、`video.yml`、`youtube.yml`，`config.ConfigsDir()` 解析；`ConfigPath` 指向 configs 目录。`movie.yml` 含电影归档设置及扫描器的 `extensions`/`cleanup_patterns`/`tech_patterns`/`language_patterns` 清洗规则；`video.yml` 仅存视频批量整理页的 `media_extensions`（旧版 video.yml 的扫描规则键在加载时自动并入电影配置）；`youtube.yml` 存 YouTube 归档配置。首次运行自动生成；存在旧版单文件 `config.yml` 时自动迁移后写入三个文件（旧文件保留不删除）。
- 默认值与首次运行模板都在 `internal/config/templates/` 下（`movie.yml.tmpl`、`video.yml.tmpl`、`youtube.yml.tmpl`，go:embed）：`Defaults()` 从 movie 模板解析扫描规则，首启无配置时 `seedFromTemplates` 直接把模板写入 configs/（已存在的文件不覆盖），`Save` 用 `templateHeader` 提取模板头部注释。新增/修改默认规则只改模板文件，不要另建 defaults.yml。Go 用 RE2：`\b`、`\w` 只识别 ASCII，涉及中文片段的规则已改写为 Unicode 等价形式，不得照搬 Python 正则。视频整理页的扫描扩展名由 `service.collectVideoFiles` 读取 `media_extensions`（默认 `config.DefaultMediaVideoExtensions`，与 video 模板一致，`TestTemplateConsistency` 守护）。
- 新增配置字段需同步四处：`internal/config`（struct + defaults）、`frontend/src/types/index.ts`、`frontend/src/views/SettingsView.vue`（开关与 toggle 联合类型）、`frontend/bindings`（`wails3 generate bindings` 重新生成）。
- `ConfigPath`/`DataDir` 为运行时解析（`yaml:"-"`），永不信任前端传来的路径。
- SQLite 用纯 Go 的 modernc.org/sqlite（无 CGO），Windows 可直接 `go build`。
- 全仓库 LF，`*.ps1` 强制 CRLF（.gitattributes）；`build.ps1` 调用 `pnpm.cmd` 而非 pnpm.ps1 shim（PowerShell 5.1 的 stderr 问题）。Wails CLI 固定 v3.1.0；构建系统为 Taskfile（根 `Taskfile.yml` + `build/` 下平台 Taskfile），`wails3 build` 等价 `wails3 task build`。

## 维护规则

项目结构、构建测试命令、架构边界、开发约定或本文件记录的事实发生变化时，必须在同一次改动中同步更新本文件，用当前事实替换过期表述；不逐次追加变更历史。事故复盘、性能对比、实验过程等详细材料放独立文档并在此留链接，仅在任务相关时读取。
