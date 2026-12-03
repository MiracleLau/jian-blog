# 备份与恢复

## 备份

在项目目录执行：

```bash
./blog backup -out blog-backup.zip
```

不写 `-out` 时会生成 `blog-backup-YYYYMMDD-HHMMSS.zip`。

备份包内容：

- `blog.db`：用 SQLite `VACUUM INTO` 生成的数据库快照，包含文章、页面、设置、菜单等。
- `uploads/...`：上传的图片和缩略图。

建议先停服务再备份，或至少确认没有正在进行的写作/上传；命令本身会生成一致快照，但上传目录是逐个文件复制。

后台「备份」页也提供 Markdown 导出：每篇内容一个 `.md` 文件，带 `title`、`path`、`kind`、`status`、`date`、`category`、`tags`、`format` front matter；图片保持在 `uploads/` 路径。

## 恢复

后台「备份」页可直接下载备份 zip；恢复必须在停止服务后执行：

```bash
# 空环境
./blog restore blog-backup.zip

# 覆盖已有数据（会替换 blog.db 和 uploads/）
./blog restore -force -data-dir ./data blog-backup.zip

./blog migrate
./blog serve
```

`restore` 会先校验压缩包只包含 `blog.db` 和 `uploads/` 下的安全路径，再解压到临时目录并移动到数据目录；目标数据库已存在且没有 `-force` 时会拒绝。

也可以手工解压：

1. 停止正在运行的服务。
2. 备份当前数据目录（可选，但推荐）。
3. 进入数据目录（默认 `./data`，由 `BLOG_DATA_DIR` 控制）。
4. 解压备份包，让 `blog.db` 和 `uploads/` 覆盖原文件。
5. 启动服务，检查文章、媒体、设置、菜单是否完整。

```bash
unzip -o blog-backup.zip -d ./data
./blog migrate
./blog serve
```

`./blog migrate` 会把旧版本的数据库升级到当前结构。恢复后如果需要检查：

- 打开首页和任意文章；
- 打开后台「内容」「媒体」「菜单」；
- 确认设置里的站点名称正确。
