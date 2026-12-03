# Markdown 导入

导入与「备份 → 导出 Markdown」使用同一种格式：一个目录，或包含该目录的 zip。

## 命令

```bash
./blog import ./myblog-markdown.zip
./blog import ./export-dir -report import-report.json
./blog import ./export-dir -overwrite
```

- 默认策略：同一路径已存在 → 跳过，并在报告里计数。
- `-overwrite`：同一路径已存在 → 用导入文件更新。
- `-report`：把新增/跳过/失败/媒体数量和失败原因写成 JSON。
- 有文件失败时命令返回非零，但其余文件仍会导入。

导入前需要至少一个后台用户（作者）；空数据库请先完成安装向导。

## 文件结构

```text
export/
├── notes/
│   └── first.md
├── about.md
└── uploads/
    └── 2026/01/pic.png
```

Markdown 文件：

```markdown
---
title: "第一篇文章"
path: "/notes/first"
kind: post
status: published
date: 2026-01-02T03:04:05Z
format: markdown
category: "随笔"
tags: ["Go", "笔记"]
---

正文。
```

支持字段：

| 字段 | 说明 |
| --- | --- |
| `title` | 标题；缺省用文件名 |
| `path` | 完整路径；缺省用文件相对路径 |
| `kind` | `post` / `page` |
| `status` | `draft` / `published` / `scheduled` |
| `date` | RFC3339 发布时间 |
| `format` | 固定为 `markdown`（旧 `blocks` 值也按 Markdown 处理） |
| `category` | 分类名，自动创建 |
| `tags` | 行内数组 `["a", "b"]`，自动创建 |

## 媒体

- `uploads/` 下的文件按原相对路径复制到数据目录，正文里的 `/uploads/...` 引用不需要改写。
- 合法图片（JPEG/PNG/GIF，≤10MB）会登记到媒体库；重复路径跳过。
- 非图片或不存在的文件会记入报告的「媒体跳过」原因，不影响文章导入。

## 已知有损项

- front matter 只解析上述标量字段和行内 tags，不支持嵌套 YAML/多行字符串。
- 只导入 Markdown 正文；旧的 `.blocks.json` 文件会被忽略。
- 封面、置顶、摘要、自定义页面模板、修订历史不会从 Markdown 恢复；需要时在后台补。
- 旧路径 301 不导入。
