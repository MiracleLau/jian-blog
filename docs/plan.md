# 技术方案

> 状态：方案 v0.2  
> 技术栈：Go + GORM + SQLite  
> UI 规范：[design.md](./design.md)  
> 主题规范：[themes.md](./themes.md)

## 0. 已确定的产品决策

| 项 | 决策 |
| --- | --- |
| Markdown | 唯一写作格式，默认即时渲染（Vditor IR） |
| 主题 | WordPress 式完整主题包：模板层级、主题选项、菜单、小工具区域、页面模板、子主题；不是配色预设 |
| 「模块」 | 独立页面 + 导航菜单 + 小工具（侧栏/页脚） |
| 评论 | 不做 |
| 多用户 | 不做，单管理员 |
| 部署 | 单二进制 + 一个数据目录，无 Node 运行时 |

## 1. 目标与非目标

**目标**

- 个人写作、发布、归档、搜索、订阅，一个二进制跑起来。
- 一种写作方式：Markdown（默认即时渲染（Vditor IR））。
- 主题可以完全控制公开站点的 HTML/CSS/布局，接近 WordPress 主题体验。
- 链接可自定义，改路径后旧链接 301 不失效。
- 数据可备份、可导出，不锁死在数据库里。

**非目标**

- 多用户/角色/权限系统。
- 插件市场、主题市场、可视化页面搭建器。
- 评论区、邮件订阅、多语言。
- WordPress 级别的 PHP 主题生态。
- 集群、读写分离、对象存储（后续可加）。

## 2. 技术栈

| 层 | 选型 | 说明 |
| --- | --- | --- |
| 语言 | Go 1.24+ | 单二进制 |
| 路由 | 标准库 `net/http` | Go 1.22+ 的 method + wildcard 已够用；不引框架 |
| ORM | GORM | CRUD + 关联 |
| 数据库 | SQLite | WAL、busy_timeout、外键开启 |
| 驱动 | `github.com/glebarez/sqlite` | 纯 Go，免 CGO；若必须 FTS5 再评估 mattn |
| 迁移 | 版本化 SQL + 内嵌 | 不用 AutoMigrate 上线；迁移可回滚/可检查 |
| 模板 | `html/template` | 主题运行时模板 |
| Markdown | goldmark + Chroma | GFM、代码高亮 |
| HTML 清洗 | bluemonday | 正文 HTML 入库前清洗 |
| 主题清单 | `github.com/BurntSushi/toml` | `theme.toml` |
| 脚本层（可选） | gopher-lua | P3，沙箱内做 hooks/shortcodes |
| 图片 | `disintegration/imaging` | 缩放、缩略图、EXIF 方向 |
| 密码 | argon2id | `golang.org/x/crypto/argon2` |
| 日志 | `log/slog` | JSON/文本可切 |
| 前端 | 原生 JS + CSS，无构建 | Vditor 资源本地化 |

**为什么不用 PHP/Go 插件做主题**

- PHP 无法在 Go 进程内安全执行；Go `plugin` 需要同版本编译、CGO、平台绑定，破坏单二进制和跨平台分发。
- 主题是**受信任的服务器端代码**，v1 用 `html/template` + 受控 API 提供完整布局能力；需要逻辑时再加沙箱 Lua（P3）。
- 如果确实需要任意服务端代码，只能走 Go 插件，不建议作为默认能力。

## 3. 总体架构

```text
Browser
  │
  ▼
net/http router
  ├── 公共路由 ──► 内容服务 ──► 主题引擎 ──► html/template
  ├── 后台路由 ──► 内容/媒体/主题/设置服务
  ├── 预览路由 ──► 草稿 + 主题渲染
  └── API ──────► 上传、自动保存、路径检查
                       │
                       ▼
                 GORM ──► SQLite（WAL）
                       │
                 data/uploads/、themes/
```

- 公共站点：服务端渲染，SEO 友好，无 SPA。
- 后台：服务端渲染页面 + 少量原生 JS；编辑器是唯一较重的客户端模块。
- 单进程；模板、主题选项、设置可缓存；SQLite 单写者。
- 默认主题与后台静态资源 `embed` 进二进制；用户主题和上传文件在磁盘。

## 4. 目录结构

```text
myblog/
  cmd/blog/main.go
  internal/
    app/          # 组装、配置、生命周期
    db/           # 连接、迁移
    model/        # GORM 模型
    auth/         # 登录、会话、CSRF、限流
    content/      # 文章/页面、路径、重定向、分类、标签
    editor/       # Markdown 派生字段
    render/       # 主题加载、模板解析、上下文、资源
    media/        # 上传、校验、缩放、缩略图
    feed/         # RSS、sitemap、robots
    admin/        # 后台 handler
    public/       # 公共 handler
    backup/       # 备份、导出、导入
    web/          # 中间件、响应、错误页
  migrations/
  web/
    admin/        # 后台模板/CSS/JS
    editor/       # Vditor 本地资源
    themes/default/
  data/           # 运行时：blog.db、uploads、backups
  themes/         # 用户主题
  docs/
```

## 5. 内容模型与编辑流程

### 5.1 只有 Markdown

`contents.format` 固定为 `markdown`：Markdown 文本是唯一源数据。编辑器默认即时渲染（Vditor IR），不再提供块编辑或格式切换。

### 5.2 派生字段

保存时统一生成：

| 字段 | 说明 |
| --- | --- |
| `markdown` | Markdown 源 |
| `html` | 服务端渲染并清洗后的 HTML，主题/RSS/预览直接使用 |
| `text` | 纯文本，搜索、摘要、字数、阅读时长 |
| `toc_json` | 标题目录，按需缓存 |

原则：**源数据只保留一份，派生字段可重建**。

- Markdown：goldmark → HTML；同时生成纯文本。
- Markdown 文章的 `html` 过 bluemonday；自定义页面（`format=html`）与自定义小工具按管理员选择原样输出，公开页 CSP 相应放宽。主题拿到的 `ContentHTML` 是 `template.HTML`。
- 保存/发布是事务：源字段 + 派生字段 + 版本快照一起写。

### 5.3 旧块数据

旧库里的 `format = blocks` 行不再被编辑器展示；保存时自动改写为 `markdown`。`blocks_json` 列保留但不再读写。

### 5.5 版本与自动保存

- 客户端每 20–30 秒自动保存一次（脏检查）。
- 服务端按 `updated_at` 做乐观并发；冲突返回 409，前端提示。
- 显式保存/发布/切换格式时生成 revision；自动保存按 5 分钟节流生成。
- 每个内容保留最近 50 个版本；可查看差异/恢复。
- 草稿预览：登录后台直接预览；分享链接用 HMAC 签名，带过期时间。

## 6. 数据模型

### 6.1 表

**users / sessions**

- 单管理员；`password_hash` 用 argon2id；`totp_secret` 可选。
- session 只存 token hash，`expires_at`、`ip`、`ua`。

**settings**

- key/value：站点名、副标题、描述、base URL、时区、每页数量、默认路径规则、当前主题、首页模式、RSS 全文/摘要等。

**contents**

- `id`
- `kind`：post / page
- `title`
- `path`：全站唯一，带前导 `/`
- `format`：固定 markdown
- `markdown`、`html`、`text`、`toc_json`（旧 `blocks_json` 列保留但不再使用）
- `summary`、`cover`
- `status`：draft / published / scheduled
- `visibility`：public / password / private
- `password_hash`：密码文章的 argon2id 哈希，可空
- `published_at`、`created_at`、`updated_at`、`deleted_at`
- `pinned`、`views`
- `category_id`（可空）
- `template`：页面模板名，可空
- `meta_json`：主题/自定义字段逃生口，可空
- `author_id`

索引：`path` 唯一、`status + published_at`、`category_id`、`deleted_at`。

**categories**

- 单选分类，可层级：`id`、`parent_id`、`name`、`slug`、`description`。
- 路径：`/category/{slug}`。
- 选择单选是为了主题和 URL 简单；标签承担多选归类。

**tags / content_tags**

- 标签多选；`slug` 唯一；路径 `/tag/{slug}`。

**redirects**

- `from_path` 唯一、`to_path`、`code`（默认 301）、`created_at`。
- 内容路径变更、分类/标签 slug 变更时自动写入；链式重定向解析到最终目标。

**revisions**

- `content_id`、`title`、`format`、`markdown`、`html`、`note`、`created_at`。

**media**

- `path`、`thumb_path`、`mime`、`size`、`width`、`height`、`original_name`、`hash`、`created_at`。

**menus / menu_items / menu_locations**

- 菜单项支持站内内容或任意 URL；`parent_id` 支持一级/多级。
- `menu_locations(location, menu_id)`：主题声明的导航位置与菜单的绑定；位置名全局生效，换主题后同名位置自动沿用。

**widgets**

- `area`（主题声明的区域名）、`type`、`title`、`config_json`、`sort`、`enabled`。
- 内置类型：rich_text、links（友链）、recent_posts、categories、tag_cloud、archive。

**theme_options**

- `(theme, key)` 主键，`value` 为 JSON/字符串；主题切换后各自保留。

**view_daily**

- 可选：`content_id`、`date`、`count`；用于热门文章和简单统计。

## 7. 路由与链接

### 7.1 公共路由

| 路径 | 说明 |
| --- | --- |
| `/` | 首页；可配置为最新文章或静态页面 |
| `/page/{n}` | 首页分页 |
| `/category/{slug}` | 分类 |
| `/tag/{slug}` | 标签 |
| `/tags` | 标签索引 |
| `/archive` | 按年月归档 |
| `/search` | 搜索 |
| `/feed.xml` | RSS |
| `/sitemap.xml` | sitemap |
| `/robots.txt` | robots |
| `/uploads/...` | 媒体 |
| `/theme-assets/...` | 当前主题资源 |
| `/preview/{token}` | 草稿预览 |
| `/{path...}` | 兜底：内容路径 / 重定向 |

### 7.2 后台路由

`/admin` 下：登录、文章、页面、媒体、分类、标签、菜单、小工具、主题、重定向、设置、备份、个人资料。  
`/admin/api` 下：上传、自动保存、路径检查、预览 token、主题扫描。

### 7.3 路径规则

- 新文章默认 `/{slug}`；可在设置里改默认 pattern（只影响新内容，不批量改旧文）。
- 单篇可覆盖为任意路径，如 `/notes/go/gorm`；页面支持多级。
- slug 规范化：去空白、NFC、ASCII 小写、空格转 `-`；中文允许，输出时 URL 编码。
- 保留前缀：`admin`、`api`、`assets`、`uploads`、`theme-assets`、`preview`、`search`、`tags`、`tag`、`category`、`archive`、`page`、`feed.xml`、`sitemap.xml`、`robots.txt`、`healthz`。
- 冲突检查：内容 path、保留前缀、重定向来源三者互斥。
- 已发布内容改 path：写 301；旧 path 被新内容占用时，先提示/阻止。
- 标签/分类改 slug：同样写 301。

### 7.4 菜单与小工具

- 菜单项 = 自定义 URL 或站内内容；支持排序、层级、新窗口。
- 主题声明位置（如 `primary`、`footer`），后台分配菜单。
- 小工具区域由主题声明；后台把 widget 拖入区域。
- 友链/自定义链接是 `links` widget，配置项为名称、URL、描述、头像。

## 8. 主题系统

完整规范见 [themes.md](./themes.md)。这里只列核心结论：

- 主题目录 = 清单 + 模板 + 分部模板 + 资源 + 可选脚本。
- **模板层级**：home / single / page / category / tag / archive / search / 404，支持 `page-{slug}`、`page-{template}`、`category-{slug}` 等变体。
- **主题选项**：主题在 `theme.toml` 声明字段，后台自动生成表单。
- **菜单/小工具区域**：主题声明位置和区域，后台分配。
- **页面模板**：主题声明，页面编辑时选择。
- **子主题**：`parent` 指向父主题，模板/资源按「子 → 父 → 内置兜底」查找。
- **主题逻辑**：Go 模板 + 受控 API；P3 可选沙箱 Lua 做 hooks/filters/shortcodes。
- **安全边界**：主题不能执行任意 PHP/Go，不能直接访问数据库/文件系统/网络；主题是管理员安装的受信任代码，但不是无沙箱插件。
- **安装**：v1 放到 `themes/` 目录，后台扫描并启用；不做在线传 zip/在线编辑代码。

默认主题 `themes/default` 只用同一套 API，不享受私有能力。

## 9. 后台功能

- 首次运行安装向导：创建管理员、站点名、Base URL、时区、默认主题。
- 登录：会话、CSRF、登录限流；可选 TOTP；忘记密码用 CLI。
- 仪表盘：文章数、草稿数、媒体占用、最近更新、浏览量。
- 文章/页面：列表筛选、搜索、批量操作、草稿/发布/定时、置顶、回收站。
- 编辑器：Markdown（默认即时渲染（Vditor IR））、自动保存、版本、预览、封面、摘要、分类、标签、路径、页面模板。
- 媒体：上传、列表、复制 URL、删除、缩略图、孤儿清理。
- 分类/标签：增删改、slug、层级（分类）。
- 菜单/小工具：分配、排序、自定义链接。
- 主题：启用、主题选项、模板清单、菜单位置、小工具区域、子主题、错误详情。
- 重定向：列表、手动添加、404 日志辅助生成（P3）。
- 设置：站点、阅读、固定链接、RSS、时区、代码注入（head/footer，管理员信任）。
- 备份：一键下载、CLI 备份、导出 Markdown。
- 无评论模块。

## 10. SEO、搜索与订阅

- 每篇内容：canonical、OG、Twitter Card、JSON-LD BlogPosting、published/modified。
- 首页/归档：canonical 分页；搜索页 noindex。
- RSS：摘要或全文可配置；只含已发布。
- sitemap：首页、文章、页面、分类、标签；含 lastmod。
- robots.txt：屏蔽 `/admin`、`/preview`、`/search`。
- 301：路径变更自动维护。
- 搜索：标题 + 纯文本 `LIKE`，按标题权重排序；个人博客规模足够。中文无需分词；数据量大再上 FTS5 trigram。
- 404：主题的 404 模板。

## 11. 媒体

- 保存到 `data/uploads/YYYY/MM/<random>.<ext>`。
- 上传校验：大小限制（默认 10MB）、`http.DetectContentType` + 图片解码双重校验。
- 支持 JPEG/PNG/GIF/WebP；**禁止 SVG**。
- JPEG/PNG 生成缩略图，最大宽度限制；GIF 保留原图，避免破坏动画。
- 文件名随机；原文件名只存 DB。
- 删除先软删；提供孤儿清理命令。
- 编辑器粘贴/拖拽直接上传，返回 URL。

## 12. 备份、导出与导入

**备份**

- `VACUUM INTO` 生成一致性 SQLite 快照。
- zip 包含：数据库、uploads、manifest（版本、时间）。
- 后台一键下载；CLI `blog backup` 供 cron；保留最近 N 份。
- 恢复：停服 → 替换数据目录 → 启动迁移。

**导出**

- 每篇内容导出 Markdown + front matter（title、path、date、status、category、tags、format）。
- 媒体按原目录打包。

**导入（P3）**

- 支持 front matter 的 Markdown 批量导入（Hugo/Hexo/Jekyll 风格）。
- 图片本地化；路径冲突策略：跳过/加后缀/覆盖。

## 13. 安全

- 单管理员；安装向导创建后锁定。
- argon2id；会话 token 只存 hash；Cookie `HttpOnly`、`Secure`、`SameSite=Lax`。
- CSRF token；登录/上传/自动保存限流。
- Markdown 文章正文过 bluemonday；自定义页面与自定义小工具本质上是有意的存储型 HTML/脚本能力，只允许单管理员可信输入；后台 CSP 保持严格。
- 上传类型嗅探、大小限制、路径穿越防护。
- 后台 CSP 严格；公开站点 CSP 兼顾主题内联资源，需在文档中说明取舍。
- 主题只从磁盘安装；不提供在线上传/编辑代码，降低 RCE 面。
- 预览 token HMAC + 过期；sitemap/RSS 不含草稿。
- 备份文件不暴露在公共静态目录。
- SQLite 文件权限 0600；数据目录不放 Web 根。

## 14. 部署

- 单二进制；`embed` 后台静态资源和默认主题。
- 配置：`BLOG_ADDR`、`BLOG_DATA_DIR`、`BLOG_BASE_URL`、`BLOG_ENV`、`BLOG_SECRET`。
- 启动时执行迁移；优雅关闭。
- SQLite：WAL、`busy_timeout=5000`、`foreign_keys=ON`；写操作串行化/小连接池。
- 反向代理：Caddy/Nginx 终止 TLS；只信任代理来的 `X-Forwarded-*`。
- 备份 cron：`blog backup --keep 7`。
- Docker：多阶段构建、非 root、数据卷挂载 `data/` 和 `themes/`。

## 15. 里程碑

> 细化任务、验收标准与阶段门禁见 [roadmap.md](./roadmap.md)；可执行清单见 [todo.md](./todo.md)。

### P0 骨架

- 仓库、配置、日志、迁移、SQLite 连接。
- 安装向导、登录、会话、CSRF、中间件。
- 基础主题加载器 + 内嵌默认主题骨架。
- CLI：`serve`、`migrate`、`reset-password`。

**完成标准**：能启动、能登录、能渲染一个占位首页。

### P1 核心闭环

- 文章/页面 CRUD、Markdown 编辑与渲染、派生字段。
- 路径、保留前缀、301、分类、标签。
- 媒体上传/库。
- 基础菜单（primary/footer、自定义链接）与页面。
- 主题加载、基础模板层级、内嵌默认主题完整：首页、文章、页面、分类、标签、归档、搜索、404。
- RSS、sitemap、robots、SEO 基础。
- 发布/定时/草稿/预览。

**完成标准**：可以真实写一篇 Markdown 文章并发布，旧链接能 301。

### P2 完整主题系统

- 主题选项、菜单位置、小工具区域、页面模板、子主题、分部模板覆盖。
- 主题后台：扫描、启用、选项表单、模板清单、错误隔离。
- 自动保存、版本历史、预览分享。
- 搜索、归档、分页完善。
- 备份、Markdown 导出。

**完成标准**：不改核心代码，能做一个和默认主题完全不同的主题并启用。

### P3 打磨

- Markdown 导入、媒体本地化。
- 简单浏览统计/热门文章。
- 可选 Lua hooks/shortcodes。
- 主题在线预览、zip 安装（评估后）。
- 安全加固、性能、测试、Docker/部署文档。

## 16. 测试

- 路径：规范化、保留前缀、冲突、301 链、中文路径。
- 编辑器：Markdown → HTML、清洗、标题目录、空内容。
- 主题：模板层级、子主题覆盖、选项默认值、模板解析失败回退。
- 内容：草稿/定时/分页/搜索/分类/标签。
- 认证：会话、CSRF、限流、密码重置。
- 媒体：类型嗅探、大小、路径穿越、缩略图。
- 备份：快照一致性、恢复。
- 集成：httptest 覆盖公共/后台/上传/预览。
- 关键主题用 golden HTML 测试。

## 17. 风险与取舍

- **主题复杂度**：完整主题系统是项目最大工程；先做模板层级和选项，Lua 后置。
- **双格式转换有损**：不承诺无损；各自保留源，切换前生成版本。
- **SQLite 单写者**：个人博客足够；写操作串行 + busy_timeout，备份纪律必须跟上。
- **主题安全**：模板不能执行任意代码；如需逻辑，用沙箱 Lua；不把主题当插件。
- **不是 WordPress**：不追求插件生态、自定义文章类型、主题市场。
- **中文搜索**：v1 用 LIKE；FTS5 需要驱动支持，后置。
- **评论不做**：少一个反垃圾和审核负担，也少一个攻击面。

## 18. 待确认

1. 分类采用「单分类 + 多标签」是否可以接受？
2. 主题逻辑层用沙箱 Lua（P3）是否接受，还是先只做纯模板？
3. 主题安装 v1 只支持放目录，是否可以？
4. 首页是否需要「静态页面作为首页 + 文章列表另设路径」？
