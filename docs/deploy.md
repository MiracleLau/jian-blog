# 部署

单二进制、纯 Go、无 CGO。数据目录和主题目录必须可写/可读，其他文件只读即可。

## 配置

| 环境变量 | 默认 | 说明 |
| --- | --- | --- |
| `BLOG_ADDR` | `127.0.0.1:8917` | 监听地址；容器内用 `0.0.0.0:8917` |
| `BLOG_DATA_DIR` | `data` | SQLite、密钥、上传、备份临时文件 |
| `BLOG_THEMES_DIR` | `themes` | 磁盘主题目录 |
| `BLOG_BASE_URL` | `http://localhost:8917` | 生成 canonical、RSS、预览链接；生产必须是对外 https 地址 |
| `BLOG_ENV` | `dev` | `production` 时启用更严格的 Cookie 行为 |
| `BLOG_SECRET` | 自动生成到数据目录 | 会话/预览签名密钥；生产建议显式固定 |
| `BLOG_SESSION_TTL` | `720h` | 后台会话有效期 |
| `BLOG_LOG_LEVEL` | `info` | `debug` / `info` / `warn` / `error` |
| `BLOG_LUA_ENABLED` | `false` | 允许主题 `theme.lua` 在沙箱中注册过滤器/动作/短代码 |

`BLOG_SECRET` 变化会让现有登录失效、已发出的签名预览链接失效，但不会丢数据。备份时连同数据目录一起备份即可保留自动生成的密钥。

## Docker

镜像发布在 `ghcr.io/miraclelau/jian-blog`，支持 `linux/amd64` 和 `linux/arm64`。推送 `v*` 标签会触发 `.github/workflows/release.yml` 自动构建，`latest` 跟随最新正式版本。

```bash
# 首次准备可写目录（distroless nonroot 的 uid/gid 是 65532）
mkdir -p data themes
sudo chown -R 65532:65532 data themes

export BLOG_SECRET="$(openssl rand -base64 32)"
docker compose -f deploy/docker-compose.yml pull
docker compose -f deploy/docker-compose.yml up -d
```

如果 GHCR 包还是私有的，先登录，或在包设置里把可见性改为 public：

```bash
echo "$GITHUB_TOKEN" | docker login ghcr.io -u <你的 GitHub 用户名> --password-stdin
```

指定版本或升级：

```bash
VERSION=v1.0.0 docker compose -f deploy/docker-compose.yml pull
VERSION=v1.0.0 docker compose -f deploy/docker-compose.yml up -d
```

从源码本地构建（不拉取镜像）：

```bash
docker compose -f deploy/docker-compose.yml up -d --build
```

镜像以 `nonroot` 运行，挂载：

- `/data`：数据库、上传、密钥；
- `/themes`：自定义主题（可只读）。

健康检查：

```bash
curl -fsS http://127.0.0.1:8917/healthz
```

## systemd

```bash
sudo useradd --system --home /opt/myblog --shell /usr/sbin/nologin myblog
sudo mkdir -p /opt/myblog /var/lib/myblog /etc/myblog
sudo cp blog /opt/myblog/
sudo chown -R myblog:myblog /opt/myblog /var/lib/myblog
sudo install -m 0600 /dev/null /etc/myblog/env
# 写入 BLOG_SECRET=... 后：
sudo cp deploy/myblog.service /etc/systemd/system/
sudo systemctl daemon-reload
sudo systemctl enable --now myblog
```

`BLOG_THEMES_DIR` 指向 `/opt/myblog/themes`；该目录只读即可。升级时替换二进制并重启，`serve` 启动会自动迁移数据库。

## 反向代理

Caddy（自动 HTTPS）：

```bash
sudo cp deploy/Caddyfile /etc/caddy/Caddyfile
sudo systemctl reload caddy
```

Nginx：

```bash
sudo cp deploy/nginx.conf /etc/nginx/conf.d/myblog.conf
sudo nginx -t && sudo systemctl reload nginx
```

应用自身设置 CSP、`X-Frame-Options`、`nosniff`、Referrer/Permissions Policy；生产 https 下还设置 HSTS。代理层只需转发 `Host` 和 `X-Forwarded-*`。

## 备份 cron

```bash
sudo install -m 0755 deploy/backup.sh /usr/local/bin/myblog-backup
sudo crontab -e
```

```cron
17 3 * * * /usr/local/bin/myblog-backup >>/var/log/myblog-backup.log 2>&1
```

脚本默认保留最近 14 份。重要站点建议再同步到异地存储。

## 升级

1. 备份：`./blog backup -out /var/backups/before-upgrade.zip`
2. 停止服务或准备短暂停机。
3. 替换二进制（Docker 则拉新镜像）。
4. 启动；`serve` 自动执行迁移。
5. 检查首页、文章页、后台、上传图片、主题、RSS。

迁移只向前执行；回滚需要同时回滚二进制和数据库备份。

## 恢复演练

在空环境做一次，不要只看备份文件存在：

```bash
mkdir -p /tmp/restore-data
./blog restore -data-dir /tmp/restore-data backup.zip
BLOG_DATA_DIR=/tmp/restore-data BLOG_BASE_URL=https://example.com ./blog serve -addr 127.0.0.1:18080
```

核对：文章数、更新时间、分类/标签、上传图片、主题选项、菜单、小工具、页面模板选择。

## 运行注意

- SQLite 已启用 WAL、外键和 busy timeout；仍建议单实例运行，不要把数据库放到不稳定的网络文件系统。
- 上传限制 10MB，仅 JPEG/PNG/GIF；反向代理的请求体上限不要低于 12MB。
- 定时任务依赖进程时区；需要固定时区时在 systemd 设置 `Environment=TZ=Asia/Shanghai`。
- 日志不记录密码、会话 token、CSRF token；反向代理也不要记录请求体。
