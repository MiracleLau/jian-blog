# 简记

单管理员、单二进制的个人博客系统。Go + GORM + SQLite，纯 Go、无 CGO，前端资源全部内嵌，部署只需要一个可执行文件或一个容器。

当前版本：**v1.0.0**。变更记录见 [CHANGELOG.md](./CHANGELOG.md)。

## 特性

- **写作**：Markdown 实时渲染（Vditor IR）、自动保存、版本历史与恢复、草稿预览、定时发布、置顶、摘要、自定义路径。
- **内容组织**：分类（支持父子层级）、标签、搜索、归档、分页、批量操作。
- **媒体**：媒体库上传与分页、封面选择器、被引用文件删除保护、无主文件清理。
- **主题**：完整模板包与模板层级、主题选项表单、多级菜单、小工具区域、子主题、zip 安装与回滚、浏览器内预览、可选沙箱 Lua。
- **导入导出**：Markdown 目录/zip 导入（front matter、媒体本地化）、Markdown 导出、全站备份与恢复。
- **安全**：argon2id 密码、数据库会话、登录限流、CSRF、CSP nonce、上传校验、TOTP 两步验证、签名预览链接。
- **SEO 与分发**：canonical、RSS、sitemap、robots.txt、Open Graph 元数据、封面自动回退。
- **运维**：启动自动迁移、健康检查、结构化日志、Docker（nonroot）、systemd、Caddy/Nginx 示例。

## 快速开始

### Docker（推荐）

镜像发布在 `ghcr.io/miraclelau/jian-blog`，提供 `linux/amd64` 与 `linux/arm64`。

```bash
mkdir -p data themes
sudo chown -R 65532:65532 data themes   # 容器以 nonroot(65532) 运行

export BLOG_SECRET="$(openssl rand -base64 32)"
docker run -d --name jian-blog \
  -p 127.0.0.1:8917:8917 \
  -v "$PWD/data:/data" \
  -v "$PWD/themes:/themes" \
  -e BLOG_BASE_URL=https://blog.example.com \
  -e BLOG_ENV=production \
  -e BLOG_SECRET="$BLOG_SECRET" \
  ghcr.io/miraclelau/jian-blog:latest
```

也可以使用仓库内的 Compose 文件，按注释修改域名后启动：

```bash
docker compose -f deploy/docker-compose.yml up -d
```

首次访问 `/admin/setup` 创建管理员，之后从 `/admin/login` 登录。反向代理、systemd、私有 GHCR 包登录等完整说明见 [docs/deploy.md](./docs/deploy.md)。

### 从源码构建

需要 Go 1.27.4+（`go.mod` 的 toolchain 会在需要时自动下载）。

```bash
make build
./blog serve        # 默认监听 127.0.0.1:8917
```

开发时直接运行：

```bash
go run ./cmd/blog serve
```

## 命令

```bash
./blog serve [-addr 127.0.0.1:8917]    # 启动服务，自动迁移数据库
./blog migrate                         # 只执行数据库迁移
./blog reset-password [-user admin]    # 重置密码并清理旧会话
./blog backup [-out blog-backup.zip]   # 备份数据库与 uploads
./blog restore [-force] <备份.zip>      # 停止服务后恢复
./blog import [-overwrite] <目录或 zip> # 导入 Markdown
./blog version                         # 版本、commit、构建时间
```

## 配置

全部通过环境变量：

| 变量 | 默认值 | 说明 |
| --- | --- | --- |
| `BLOG_ADDR` | `127.0.0.1:8917` | 监听地址；容器内使用 `0.0.0.0:8917` |
| `BLOG_BASE_URL` | `http://localhost:8917` | 对外地址；HTTPS 时启用 Secure Cookie 与 HSTS |
| `BLOG_DATA_DIR` | `data` | 数据库、上传、备份、密钥目录 |
| `BLOG_THEMES_DIR` | `themes` | 磁盘主题目录 |
| `BLOG_ENV` | `dev` | `production` 时输出 JSON 日志并启用生产行为 |
| `BLOG_SECRET` | 自动生成 | 会话与签名密钥；生产建议显式固定 |
| `BLOG_SESSION_TTL` | `720h` | 后台会话有效期 |
| `BLOG_LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `BLOG_LUA_ENABLED` | `false` | 允许主题 `theme.lua` 在沙箱中运行 |

`BLOG_SECRET` 变化会让已有登录和签名预览链接失效，但不会丢数据。生产环境务必设置固定的 `BLOG_BASE_URL`。

## 数据目录

```text
data/
  blog.db       # SQLite，权限 0600
  secret        # 会话/签名密钥，权限 0600
  uploads/      # 媒体文件
  backups/      # 备份文件
themes/         # 可选：磁盘主题，覆盖内置主题
```

数据库和密钥不在 Web 静态目录下。内置主题嵌在二进制中；`themes/<slug>/` 存在时优先使用磁盘版本。

## 升级与备份

- 源码部署：替换二进制后重启，启动时自动迁移数据库。
- Docker 部署：`VERSION=v1.0.0 docker compose -f deploy/docker-compose.yml pull && docker compose -f deploy/docker-compose.yml up -d`。
- 备份：后台下载备份 zip，或执行 `./blog backup`；恢复使用 `./blog restore`。详见 [docs/backup.md](./docs/backup.md)。

## 开发与检查

```bash
make check      # gofmt + go vet + go test
make race       # go test -race ./...
```

测试使用临时目录和临时 SQLite，不会读写真实 `data/`。

## 文档

- [部署](./docs/deploy.md)：Docker、systemd、Caddy/Nginx、备份 cron
- [主题系统](./docs/themes.md)：模板层级、主题选项、菜单、小工具、子主题
- [Markdown 导入](./docs/import.md)：front matter、媒体本地化、冲突策略
- [备份与恢复](./docs/backup.md)
- [发布检查表](./docs/release.md)
- [UI 设计规范](./docs/design.md)
- [技术方案](./docs/plan.md)

## 已知限制

- 单管理员、无评论系统。
- SQLite 单机部署，不支持多实例共享写库。
- 主题通过目录或 zip 安装，没有在线主题市场。
- Markdown 导入不恢复封面、置顶、摘要、页面模板与修订历史。
