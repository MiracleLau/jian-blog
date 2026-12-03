# 发布检查表

## 1. 版本

`Makefile` 默认从 git tag/commit 生成版本；正式发布显式指定：

```bash
VERSION=1.0.0 make build
./blog version
```

镜像：

```bash
VERSION=1.0.0 docker compose -f deploy/docker-compose.yml build
```

## 2. 必备命令

```bash
make check
go test -race ./...
go vet ./...
CGO_ENABLED=0 go build ./cmd/blog
govulncheck ./...
```

要求：全部通过；`govulncheck` 无 high/critical。

## 3. 功能回归

- 空目录安装 → 登录 → 写一篇 Markdown、一篇块文章 → 发布。
- 修改已发布路径 → 旧地址 301。
- 上传图片 → 文章显示 → 媒体库复制 URL。
- 默认主题 ↔ 晨光 ↔ 子主题切换，选项/菜单/小工具/页面模板保留。
- 导出 Markdown → 空实例导入 → 标题/日期/标签/分类/图片一致。
- 备份 → 空目录 `blog restore` → 启站核对。
- 签名预览过期/篡改返回 403；搜索页 noindex。
- 360px 宽度无横向滚动；键盘可完成登录、写作、发布。

## 4. 文档

- README、`docs/deploy.md`、`docs/backup.md`、`docs/import.md`、`docs/themes.md` 与实际行为一致。
- CHANGELOG 写明新增、变更、已知限制。
- 部署示例中的镜像、端口、路径可直接执行。

## 5. 打 tag

```bash
git add -A
git commit -m "release: v1.0.0"
git tag -a v1.0.0 -m "myblog v1.0.0"
git push origin main --tags
```

发布后保留上一版本二进制和一份数据库备份，便于回滚。
