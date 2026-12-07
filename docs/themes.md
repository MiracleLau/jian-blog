# 主题开发规范

本文是主题作者的完整契约。按这里的结构放一个目录，就能被后台扫描、启用，不需要改 Go 代码。

## 1. 安装与目录

1. 在站点根目录的 `themes/` 下新建目录，目录名就是主题 slug，例如 `themes/aurora/`。
2. 放入 `theme.toml` 和至少一个 `templates/*.html`。
3. 打开后台「主题」，点击「重新解析模板」或直接刷新页面；也可以直接上传 zip 主题包。
4. 清单、模板、选项或页面模板有错时，该主题会在后台显示错误，不会影响正在使用的主题。

zip 安装规则：

- 压缩包可以单层目录（`demo/theme.toml`），也可以把 `theme.toml` 放在根目录。
- 必须声明 `theme.slug`，安装目录就是 `themes/<slug>/`。
- 先完整校验清单、模板、父主题、路径和（启用时的）`theme.lua`，通过后才替换；校验失败不会改动现有目录。
- 同名主题会被移到 `themes/.backup-<slug>-<时间>`；后台该主题卡片会出现「回滚」，当前版本会保留为新的备份，可反复回滚。
- 后台「预览」只对当前浏览器生效，1 小时后失效；其他访客仍看到正式主题。

```text
themes/aurora/
├── theme.toml
├── templates/          # 必须：页面模板
│   ├── home.html
│   ├── single.html
│   ├── page.html
│   ├── archive.html
│   ├── search.html
│   ├── taxonomy.html
│   └── 404.html
├── partials/           # 可选：分部模板
│   ├── head.html
│   ├── header.html
│   └── footer.html
├── widgets/            # 可选：覆盖内置小工具
│   └── recent_posts.html
└── assets/             # 可选：CSS / JS / 图片
    ├── css/style.css
    └── js/app.js
```

内置默认主题「简记」嵌在二进制里。`themes/default/` 不存在时使用内置版本；存在时优先磁盘版本。

## 2. theme.toml

最小清单：

```toml
[theme]
name = "晨光"
slug = "aurora"
version = "1.0.0"
```

完整字段：

```toml
[theme]
name = "晨光"
slug = "aurora"              # 必须与目录名一致
version = "1.0.0"            # 必须形如 1.2.3
author = "your name"
description = "一句话介绍"
screenshot = "assets/screenshot.png"
parent = ""                  # 子主题填父主题 slug
requires = ">=0.1.0"         # 最低应用版本，开发版 dev 跳过检查

[supports]                   # 仅声明能力，核心目前统一提供
featured_image = true
excerpt = true
toc = true
reading_time = true
page_templates = true
dark_mode = true

[menus]
primary = "主导航"
footer = "页脚导航"

[widget_areas]
sidebar = "侧边栏"
footer = "页脚小组件"

[page_templates.about]
name = "关于页"
file = "page-about.html"     # 必须在 templates/ 下存在
description = "宽屏、无侧栏"
```

校验规则：

- `slug` 只能是小写字母、数字、`-`、`_`，且必须等于目录名。
- `version` 必须是 `1.2.3` 形式；`requires` 只支持 `>=1.2.3`。
- `name`、`version`、至少一个模板文件必须存在。
- `menus`、`widget_areas` 的键和显示名都不能为空。
- `page_templates.*.file` 必须能在 `templates/` 中找到。
- 父主题必须存在，且不能形成循环。

## 3. 模板层级

按顺序查找，找到第一个存在的模板即停止。子主题先于父主题，最后回退到内置默认主题。

| 页面 | 查找顺序 |
| --- | --- |
| 首页 | `home.html` → `index.html` |
| 文章 | `single-{slug}.html` → `single.html` → `index.html` |
| 页面 | `page-{template}.html`（若已选）→ `page-{slug}.html` → `page.html` → `single-{slug}.html` → `single.html` → `index.html` |
| 分类 | `category-{slug}.html` → `category.html` → `taxonomy.html` → `archive.html` → `index.html` |
| 标签 | `tag-{slug}.html` → `tag.html` → `taxonomy.html` → `archive.html` → `index.html` |
| 归档 | `archive.html` → `index.html` |
| 搜索 | `search.html` → `index.html` |
| 密码文章 | `password.html` → 内置密码页 |
| 404 | `404.html` → 内置错误页 |

- `{slug}` 是内容/分类/标签的 slug，不是完整路径。
- `{template}` 是页面在后台选择的页面模板文件（去掉 `.html`）。
- 页面模板文件不存在时回退到 `page.html`，后台编辑页会提示旧模板已失效。
- 分部模板用 `{{template "partials/head.html" .}}` 引入，文件名就是模板名。

## 4. 模板上下文

所有页面收到同一个对象，未使用的字段为空：

```go
type ThemeData struct {
    SiteTitle    string
    SiteSubtitle string          // 后台「站点副标题」
    Title        string
    Description  string
    Canonical    string
    Year         int
    Version      string
    Content      template.HTML // 文章/页面正文，已清洗
    Post         *Post          // 文章或页面
    Posts        []Post         // 列表页
    Menu         []NavItem      // 主导航
    FooterMenu   []NavItem      // 页脚导航
    Page         int
    TotalPages   int
    PrevURL      string
    NextURL      string
    Query        string         // 搜索关键词
    JSONLD       template.JS    // 文章结构化数据
    Nonce        string         // CSP nonce，供内联脚本/JSON-LD 使用
    CSRF         string         // 表单 CSRF token，密码页使用
    ContentID    uint           // 当前内容 ID，密码页提交使用
    Error        string         // 密码页错误提示
    Options      map[string]any // 主题选项
    Widgets      map[string][]Widget
}
```

`Post`：

```go
type Post struct {
    Title       string
    Path        string
    Summary     string
    Date        string // 2006-01-02
    Kind        string // post / page
    Cover       string // 手动封面 → 正文第一张图片 → 自动生成的封面
    ReadingTime int    // 预计阅读分钟数，0 表示未知
    Category    *TaxItem
    Tags        []TaxItem
    TOC         []TOCItem // 正文 h2–h4 标题
}

type TaxItem struct {
    Name string
    Slug string
}

type TOCItem struct {
    Level int    // 2–4
    ID    string // 标题锚点
    Text  string
}
```

`Post.TOC`、`Category`、`Tags` 只在文章/页面详情页填充，列表页为空。

`NavItem`：

```go
type NavItem struct {
    Title    string
    URL      string
    Active   bool
    Children []NavItem
}
```

`Widget`：

```go
type Widget struct {
    Type  string        // recent_posts / categories / tags / links
    Title string
    HTML  template.HTML // 内置或主题覆盖后的完整内容
    Links []WidgetLink
}

type WidgetLink struct {
    Title string
    URL   string
    Meta  string
}
```

## 5. 模板函数

| 函数 | 说明 |
| --- | --- |
| `{{asset "css/style.css"}}` | 当前主题资源 URL，带内容 hash |
| `{{formatDate .Post.Date "2006-01-02"}}` | 格式化时间；零值返回空 |
| `{{year}}` | 当前年份 |
| `{{themeOption "accent"}}` | 当前主题选项值 |
| `{{widgetArea "sidebar"}}` | 渲染整个区域（已转义的安全 HTML） |
| `{{widgets "sidebar"}}` | 区域数据，可自行 range |

推荐骨架：

```html
<!doctype html>
<html lang="zh-CN">
<head>
{{template "partials/head.html" .}}
</head>
<body style="--accent: {{themeOption "accent"}}">
{{template "partials/header.html" .}}

<main class="wrap">
  {{range .Posts}}
  <article>
    <h2><a href="{{.Path}}">{{.Title}}</a></h2>
    <p>{{.Summary}}</p>
  </article>
  {{end}}
</main>

{{template "partials/footer.html" .}}
</body>
</html>
```

## 6. 子主题

```toml
[theme]
name = "晨光 · 深色"
slug = "aurora-dark"
version = "1.0.0"
parent = "aurora"
```

- 同名模板/分部/资源：子主题覆盖父主题，父主题覆盖默认主题。
- 子主题没放的文件自动继承父主题，再继承默认主题。
- 子主题可以新增模板、页面模板、选项和资源。
- 父主题缺失、父主题清单非法、循环引用都会拒绝启用，并显示错误。
- 父主题更新后，子主题无需改动即可继承新模板。

## 7. 主题选项

```toml
[options.accent]
type = "color"
label = "强调色"
default = "#416B5B"
description = "链接和按钮使用"

[options.layout]
type = "select"
label = "首页布局"
default = "list"
choices = [
  { value = "list", label = "列表" },
  { value = "grid", label = "网格" }
]

[options.count]
type = "number"
label = "每页数量"
default = 6
min = 1
max = 20

[options.show_intro]
type = "checkbox"
label = "显示介绍"
default = true
```

支持类型：`text`、`textarea`、`color`、`select`、`checkbox`、`image`、`number`。

- 后台按 `label` 自动生成表单。
- 颜色只接受 `#RGB` / `#RRGGBB` / `#RRGGBBAA`。
- 数字必须在 `min`/`max` 内；select 必须取声明值。
- 图片字段接受 `/` 开头的站内路径或 `http(s)://` URL。
- 值按 `(theme, key)` 存进 `theme_options`，切换主题不丢，切回仍在。
- 存储值失效时回退到 `default`，不会让页面报错。
- 模板里用 `{{themeOption "key"}}`。

## 8. 菜单

- 主题用 `[menus]` 声明位置，例如 `primary`、`footer`。
- 后台「菜单」用列表编辑：拖动左侧手柄排序，`←` / `→` 调整层级，保存后生效。
- 支持站内路径 `/about` 和 `http(s)://` 外链，其他协议会被拒绝。
- 模板用 `.Menu` 和 `.FooterMenu`，例如：

```html
<nav>
  {{range .Menu}}
  <a href="{{.URL}}" class="{{if .Active}}active{{end}}">{{.Title}}</a>
  {{if .Children}}
  <span class="subnav">
    {{range .Children}}<a href="{{.URL}}">{{.Title}}</a>{{end}}
  </span>
  {{end}}
  {{end}}
</nav>
```

- 菜单按位置 slug 绑定；换主题后同名位置沿用原数据。
- 新主题没有声明某个位置时，该位置不显示，但数据保留。
- 父项下存在当前页面时，父项也会带 `Active`。

## 9. 小工具

- 主题用 `[widget_areas]` 声明区域，例如 `sidebar`、`footer`。
- 后台「小工具」可添加、排序、停用、删除。
- 内置类型：
  - `recent_posts`：最近 5 篇已发布文章
  - `categories`：分类列表
  - `tags`：标签列表
  - `links`：自定义链接，后台按 `标题 | URL` 每行一项
- 默认输出 `<ul class="widget-list">`，可用 CSS 调整。
- 主题可放 `widgets/<type>.html` 覆盖某类小工具，模板收到上面的 `Widget` 对象：

```html
<!-- widgets/links.html -->
<ul class="friend-links">
  {{range .Links}}
  <li><a href="{{.URL}}" rel="noopener">{{.Title}}</a></li>
  {{end}}
</ul>
```

模板里两种用法：

```html
{{widgetArea "sidebar"}}

{{range widgets "sidebar"}}
<section class="widget">
  <h2>{{.Title}}</h2>
  {{.HTML}}
</section>
{{end}}
```

未声明的区域不显示。缺少某个区域时按空处理，不报错。

## 10. 页面模板

```toml
[page_templates.about]
name = "关于页"
file = "page-about.html"
description = "宽屏、无侧栏"
```

- 后台编辑「页面」时出现「页面模板」下拉。
- 前台按 `page-about.html` 解析，其次 `page-{slug}.html`、`page.html`。
- 保存的模板 key 存在内容表里，换主题后仍保留；新主题没有该 key 时回退并提示。

## 11. 资源

- 用 `{{asset "css/style.css"}}` 生成 `/theme-assets/{slug}/css/style.css?v=<hash>`。
- hash 来自文件内容，修改资源后浏览器自动更新。
- 该 URL 返回一年 `immutable` 缓存；无 hash 的普通请求缓存一小时。
- 子主题资源优先，其次父主题、默认主题。
- 只能访问当前主题资源；目录列表、`..`、其他主题 slug 都返回 404。

## 12. Lua 扩展（可选）

默认关闭。设置 `BLOG_LUA_ENABLED=true` 后，主题根目录的 `theme.lua` 会被加载。

```lua
filter("shout", function(value)
  return string.upper(tostring(value))
end)

shortcode("badge", function(text, attrs)
  return '<span class="badge badge-' .. attrs.tone .. '">' .. text .. '</span>'
end)

action("page_start", function(env)
  -- env.path / env.title / env.kind
end)
```

沙箱与限制：

- 只打开 base、table、string、math；`os`、`io`、`package`、`require`、`dofile`、`loadfile`、`load`、`debug`、`print` 都是 `nil`。
- 单次执行 200ms 超时，源码最大 64KB，调用栈 64 层。死循环会被终止。
- 语法或运行错误会让主题加载失败，后台显示错误，当前主题不受影响。
- 子主题只执行自己的 `theme.lua`，不继承父主题脚本。

使用：

- 过滤器在模板里用 `{{ lua_shout .Post.Title }}`。统一加 `lua_` 前缀，避免覆盖 `asset`、`themeOption` 等内置函数。
- 短代码在正文 HTML 里展开：`[badge tone="tip"]新[/badge]` 或 `[note/]`，属性用 `key="value"`。
- `<pre>`、`<code>`、`<script>`、`<style>` 内的短代码不展开。
- 动作在每次页面渲染时执行一次；短代码返回的 HTML 不再经过消毒，主题代码按可信代码对待。
- 每次调用都会重新执行 `theme.lua`，适合小脚本，不要做重计算。

## 13. 从空目录做一个主题

1. 建 `themes/hello/theme.toml`：

```toml
[theme]
name = "Hello"
slug = "hello"
version = "1.0.0"

[menus]
primary = "主导航"

[widget_areas]
sidebar = "侧边栏"
```

2. 建 `templates/home.html`、`single.html`、`page.html`、`archive.html`、`search.html`、`taxonomy.html`、`404.html`。先让每个文件输出一段可辨认的文字。
3. 后台「主题」重新解析并启用。
4. 逐个补齐列表、正文、分页、菜单、404。
5. 加 `assets/css/style.css`，用 `{{asset}}` 引入。
6. 需要可配置项时加 `[options.*]`，模板用 `{{themeOption}}` 读取。
7. 需要小工具时加 `[widget_areas]`，模板用 `{{widgetArea}}`。

## 14. 当前边界

- 主题是 Go `html/template`；Lua 是可选沙箱，不是任意 PHP/Go 运行时。
- 支持 zip 安装和按浏览器预览，但没有实时 Customizer 和在线主题市场。
- 内置小工具只有 `recent_posts`/`categories`/`tags`/`links`。
- 主题选项没有媒体选择器，图片字段填 URL。
- 页面模板 key 与文件是多对一：多个 key 可指向同一个文件。
