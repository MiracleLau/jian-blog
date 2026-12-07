package web

import (
	"fmt"
	"io/fs"
	"log/slog"
	"net/http"
	"sync"

	"myblog/internal/auth"
	"myblog/internal/config"
	contentstore "myblog/internal/content"
	mediastore "myblog/internal/media"
	menustore "myblog/internal/menu"
	optionstore "myblog/internal/options"
	"myblog/internal/settings"
	"myblog/internal/theme"
	widgetstore "myblog/internal/widget"
	webassets "myblog/web"

	"gorm.io/gorm"
)

type Deps struct {
	Config   config.Config
	DB       *gorm.DB
	Logger   *slog.Logger
	Sessions *auth.Manager
	Limiter  *auth.Limiter
	Themes   *theme.Manager
	Settings *settings.Store
	Content  *contentstore.Store
	Media    *mediastore.Store
	Menus    *menustore.Store
	Options  *optionstore.Store
	Widgets  *widgetstore.Store
}

type Server struct {
	cfg      config.Config
	db       *gorm.DB
	log      *slog.Logger
	sessions *auth.Manager
	limiter  *auth.Limiter
	themes   *theme.Manager
	settings *settings.Store
	content  *contentstore.Store
	media    *mediastore.Store
	menus    *menustore.Store
	options  *optionstore.Store
	widgets  *widgetstore.Store
	admin    *adminRenderer
	handler  http.Handler

	previewMu     sync.RWMutex
	previewThemes map[string]*theme.Theme
}

func New(deps Deps) (*Server, error) {
	if deps.Logger == nil {
		deps.Logger = slog.Default()
	}
	admin, err := newAdminRenderer()
	if err != nil {
		return nil, fmt.Errorf("admin templates: %w", err)
	}
	s := &Server{
		cfg:      deps.Config,
		db:       deps.DB,
		log:      deps.Logger,
		sessions: deps.Sessions,
		limiter:  deps.Limiter,
		themes:   deps.Themes,
		settings: deps.Settings,
		content:  deps.Content,
		media:    deps.Media,
		menus:    deps.Menus,
		options:  deps.Options,
		widgets:  deps.Widgets,
		admin:    admin,
	}
	s.handler = s.buildHandler()
	return s, nil
}

func (s *Server) Handler() http.Handler { return s.handler }

func (s *Server) buildHandler() http.Handler {
	var h http.Handler = s.routes()
	h = s.csrf(h)
	h = s.recoverer(h)
	h = s.accessLog(h)
	h = s.securityHeaders(h)
	h = s.requestID(h)
	return h
}

func (s *Server) routes() http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /{$}", s.handleHome)
	mux.HandleFunc("GET /page/{n}", s.handleHome)
	mux.HandleFunc("GET /search", s.handleSearch)
	mux.HandleFunc("GET /archive", s.handleArchive)
	mux.HandleFunc("GET /category/{slug}", s.handleCategory)
	mux.HandleFunc("GET /tag/{slug}", s.handleTag)
	mux.HandleFunc("GET /preview/{id}", s.handleSignedPreview)
	mux.HandleFunc("GET /healthz", s.handleHealth)
	mux.HandleFunc("POST /unlock/{id}", s.handleUnlock)
	mux.HandleFunc("GET /feed.xml", s.handleFeed)
	mux.HandleFunc("GET /sitemap.xml", s.handleSitemap)
	mux.HandleFunc("GET /robots.txt", s.handleRobots)
	mux.HandleFunc("GET /covers/{seed}", s.handleCover)
	mux.HandleFunc("GET /theme-assets/{slug}/{path...}", s.handleThemeAsset)
	mux.HandleFunc("GET /uploads/{path...}", s.handleUpload)
	mux.Handle("GET /admin/static/", s.adminStatic())

	mux.HandleFunc("GET /admin/setup", s.guestOnly(s.handleSetupGet))
	mux.HandleFunc("POST /admin/setup", s.guestOnly(s.handleSetupPost))
	mux.HandleFunc("GET /admin/login", s.guestOnly(s.handleLoginGet))
	mux.HandleFunc("POST /admin/login", s.guestOnly(s.handleLoginPost))
	mux.HandleFunc("GET /admin/login/totp", s.guestOnly(s.handleTOTPGet))
	mux.HandleFunc("POST /admin/login/totp", s.guestOnly(s.handleTOTPPost))
	mux.HandleFunc("POST /admin/logout", s.requireAuth(s.handleLogout))
	mux.HandleFunc("GET /admin/{$}", s.requireAuth(s.handleDashboard))
	mux.HandleFunc("GET /admin/settings", s.requireAuth(s.handleSettingsPage))
	mux.HandleFunc("POST /admin/settings", s.requireAuth(s.handleSettingsSave))
	mux.HandleFunc("POST /admin/settings/totp/start", s.requireAuth(s.handleTOTPStart))
	mux.HandleFunc("POST /admin/settings/totp/enable", s.requireAuth(s.handleTOTPEnable))
	mux.HandleFunc("POST /admin/settings/totp/disable", s.requireAuth(s.handleTOTPDisable))
	mux.HandleFunc("POST /admin/settings/totp/cancel", s.requireAuth(s.handleTOTPCancel))
	mux.HandleFunc("GET /admin/backup", s.requireAuth(s.handleBackupPage))
	mux.HandleFunc("GET /admin/backup/download", s.requireAuth(s.handleBackupDownload))
	mux.HandleFunc("GET /admin/backup/export", s.requireAuth(s.handleMarkdownExport))
	mux.HandleFunc("GET /admin/theme", s.requireAuth(s.handleThemePage))
	mux.HandleFunc("POST /admin/theme/activate", s.requireAuth(s.handleThemeActivate))
	mux.HandleFunc("POST /admin/theme/options", s.requireAuth(s.handleThemeOptions))
	mux.HandleFunc("POST /admin/theme/reload", s.requireAuth(s.handleThemeReload))
	mux.HandleFunc("POST /admin/theme/install", s.requireAuth(s.handleThemeInstall))
	mux.HandleFunc("POST /admin/theme/preview", s.requireAuth(s.handleThemePreview))
	mux.HandleFunc("POST /admin/theme/preview/stop", s.requireAuth(s.handleThemePreviewStop))
	mux.HandleFunc("POST /admin/theme/rollback", s.requireAuth(s.handleThemeRollback))
	mux.HandleFunc("GET /admin/categories", s.requireAuth(s.handleCategories))
	mux.HandleFunc("POST /admin/categories", s.requireAuth(s.handleCategoryCreate))
	mux.HandleFunc("POST /admin/categories/{id}", s.requireAuth(s.handleCategoryUpdate))
	mux.HandleFunc("POST /admin/categories/{id}/delete", s.requireAuth(s.handleCategoryDelete))
	mux.HandleFunc("GET /admin/contents", s.requireAuth(s.handleContents))
	mux.HandleFunc("GET /admin/media", s.requireAuth(s.handleMediaLibrary))
	mux.HandleFunc("POST /admin/media/orphans/delete", s.requireAuth(s.handleMediaOrphansDelete))
	mux.HandleFunc("POST /admin/media/{id}/delete", s.requireAuth(s.handleMediaDelete))
	mux.HandleFunc("GET /admin/widgets", s.requireAuth(s.handleWidgets))
	mux.HandleFunc("POST /admin/widgets", s.requireAuth(s.handleWidgetCreate))
	mux.HandleFunc("POST /admin/widgets/toggle", s.requireAuth(s.handleWidgetToggle))
	mux.HandleFunc("POST /admin/widgets/update", s.requireAuth(s.handleWidgetUpdate))
	mux.HandleFunc("POST /admin/widgets/move", s.requireAuth(s.handleWidgetMove))
	mux.HandleFunc("POST /admin/widgets/delete", s.requireAuth(s.handleWidgetDelete))
	mux.HandleFunc("GET /admin/menus", s.requireAuth(s.handleMenus))
	mux.HandleFunc("POST /admin/menus", s.requireAuth(s.handleMenusSave))
	mux.HandleFunc("GET /admin/contents/new", s.requireAuth(s.handleContentNew))
	mux.HandleFunc("POST /admin/contents", s.requireAuth(s.handleContentCreate))
	mux.HandleFunc("GET /admin/contents/{id}/edit", s.requireAuth(s.handleContentEdit))
	mux.HandleFunc("GET /admin/contents/{id}/preview", s.requireAuth(s.handleContentPreview))
	mux.HandleFunc("POST /admin/contents/{id}/autosave", s.requireAuth(s.handleContentAutosave))
	mux.HandleFunc("POST /admin/contents/{id}/revisions/{revision}/restore", s.requireAuth(s.handleRevisionRestore))
	mux.HandleFunc("POST /admin/contents/{id}", s.requireAuth(s.handleContentUpdate))
	mux.HandleFunc("POST /admin/contents/{id}/delete", s.requireAuth(s.handleContentDelete))
	mux.HandleFunc("POST /admin/contents/bulk", s.requireAuth(s.handleContentsBulk))
	mux.HandleFunc("GET /admin/api/media", s.requireAuth(s.handleMediaList))
	mux.HandleFunc("POST /admin/api/media", s.requireAuth(s.handleMediaUpload))
	mux.HandleFunc("GET /admin/", s.requireAuth(s.handleAdminCatchAll))

	mux.HandleFunc("GET /{path...}", s.handleCatchAll)
	return mux
}

func (s *Server) adminStatic() http.Handler {
	static, err := fs.Sub(webassets.FS, "admin/static")
	if err != nil {
		// The embed is checked at build time; this should be unreachable.
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, "static assets unavailable", http.StatusInternalServerError)
		})
	}
	fileServer := http.StripPrefix("/admin/static/", http.FileServer(http.FS(static)))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/admin/static/" || len(r.URL.Path) == len("/admin/static") {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Cache-Control", "no-cache")
		fileServer.ServeHTTP(w, r)
	})
}
