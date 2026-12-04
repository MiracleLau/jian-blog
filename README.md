# myblog

轻量个人博客系统，工作名「简记」。技术栈：Go + GORM + SQLite，单二进制、纯 Go、无 CGO。

当前状态：**P3 已完成（v1.0.0）**。在 P2 完整主题系统之上，补齐 Markdown 导入、安全审计、1,000 篇性能基线、可访问性修正、Docker/systemd/反向代理/备份 cron 部署示例、升级与空环境恢复演练，以及可选的沙箱 Lua 与主题 zip 安装/预览。验收记录见 [docs/roadmap.md](docs/roadmap.md)。

## 快速开始

需要 Go 1.27.4+（`go.mod` 的 toolchain 会在需要时自动下载）。

```bash
make build          # 生成 ./blog
./blog serve        # 默认监听 127.0.0.1:8917
```

打开 <http://localhost:8917/admin/setup> 创建管理员，之后从 `/admin/login` 登录。

开发时也可以：

```bash
go run ./cmd/blog serve
```

## 命令

```bash
./blog serve [-addr 127.0.0.1:8917]   # 启动服务，启动时自动迁移
./blog migrate                        # 只执行数据库迁移
./blog reset-password [-user admin]   # 重置密码；非终端下从 stdin 读两行
./blog backup [-out blog-backup.zip]  # 备份数据库与 uploads
./blog restore [-force] <备份.zip>     # 停止服务后从备份恢复
./blog import [-overwrite] <目录或 zip> # 导入 Markdown 导出
./blog version                        # 版本、commit、构建时间、Go 版本
```

`reset-password` 会同时删除该用户的全部旧会话。备份与恢复步骤见 [docs/backup.md](docs/backup.md)。

## 配置

全部通过环境变量：

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `BLOG_ADDR` | `127.0.0.1:8917` | 监听地址 |
| `BLOG_BASE_URL` | `http://localhost:8917` | 对外地址；HTTPS 时自动启用 Secure Cookie 和 HSTS |
| `BLOG_DATA_DIR` | `data` | 数据库、上传、备份、密钥目录 |
| `BLOG_THEMES_DIR` | `themes` | 磁盘主题目录 |
| `BLOG_ENV` | `dev` | `production` 时输出 JSON 日志并启用生产行为 |
| `BLOG_SECRET` | 自动生成 | 未设置时在 `data/secret` 生成 |
| `BLOG_SESSION_TTL` | `720h` | 会话有效期 |
| `BLOG_LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `BLOG_LUA_ENABLED` | `false` | 允许主题 `theme.lua` 在沙箱中注册过滤器/动作/短代码 |

`BLOG_DATA_DIR` 会自动创建 `uploads/`、`backups/` 并设为仅当前用户可访问；数据库文件权限为 `0600`，启用 WAL 和外键。

## 数据目录

```text
data/
  blog.db       # SQLite，权限 0600
  secret        # 会话/签名密钥，权限 0600
  uploads/      # 后续媒体文件
  backups/      # 后续备份
themes/
  default/      # 可选：覆盖内置默认主题
```

数据库和密钥不在 Web 静态目录下。内置默认主题「简记」嵌在二进制里；`themes/default/` 存在时优先使用磁盘版本。

## 测试与检查

```bash
make check      # gofmt + go vet + go test
make race       # go test -race ./...
make build
```

测试使用临时目录和临时 SQLite，不会碰真实 `data/`。

## 文档

- [UI 设计规范](./docs/design.md)：默认主题、后台、编辑器的视觉与交互规则
- [技术方案](./docs/plan.md)：架构、数据模型、内容流程、路由、里程碑
- [部署](./docs/deploy.md)：Docker（GHCR 镜像）、systemd、Caddy/Nginx、备份 cron
- [发布检查表](./docs/release.md)：版本、回归、tag
- [Markdown 导入](./docs/import.md)：front matter、媒体本地化、冲突策略与报告
- [主题系统规范](./docs/themes.md)：WordPress 式完整主题包、模板层级、主题选项、菜单、小工具、子主题
- [分阶段开发路线与验收](./docs/roadmap.md)：P0–P3 的范围、验收标准、阶段门禁
- [开发 TODO](./docs/todo.md)：可勾选的任务清单，按阶段和依赖排列

## 关键决策

- 只保留 Markdown 编辑，默认即时渲染（Vditor IR）；正文源数据即 Markdown。
- 主题是完整模板包，不只是配色：模板层级、主题选项、菜单、小工具区域、页面模板、子主题。
- 主题逻辑边界：Go `html/template` + 受控 API；可选沙箱 Lua（`BLOG_LUA_ENABLED`），不执行任意 PHP/Go 代码。
- 后台可直接上传 zip 主题包，并按浏览器预览候选主题；预览不影响线上访客。
- 分类可在后台创建、改名、删除和设置父分类；写文章时用下拉选择分类，父分类归档页会包含子分类文章。
- 页面功能暂时从后台下线：列表、新建与导航只保留文章；已有页面数据、URL 和主题模板能力保留，之后可恢复。
- 模块 = 独立页面 + 导航菜单 + 小工具。
- 不做评论、多用户、插件市场、可视化页面搭建。
