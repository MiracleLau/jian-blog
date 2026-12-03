package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"time"

	"myblog/internal/auth"
	"myblog/internal/backup"
	"myblog/internal/config"
	"myblog/internal/content"
	"myblog/internal/db"
	"myblog/internal/importer"
	"myblog/internal/media"
	"myblog/internal/menu"
	"myblog/internal/model"
	"myblog/internal/options"
	"myblog/internal/settings"
	"myblog/internal/theme"
	"myblog/internal/version"
	"myblog/internal/web"
	"myblog/internal/widget"

	"golang.org/x/term"
	"gorm.io/gorm"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "错误:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	command := "serve"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		command = args[0]
		args = args[1:]
	}
	switch command {
	case "serve":
		return serve(args)
	case "migrate":
		return migrate(args)
	case "reset-password":
		return resetPassword(args)
	case "backup":
		return createBackup(args)
	case "restore":
		return restoreBackup(args)
	case "import":
		return importMarkdown(args)
	case "version":
		return printVersion()
	case "help", "-h", "--help":
		usage()
		return nil
	default:
		usage()
		return fmt.Errorf("未知命令 %q", command)
	}
}

func usage() {
	fmt.Fprint(os.Stderr, `用法: blog <命令> [参数]

命令:
  serve           启动 HTTP 服务（默认）
  migrate         执行数据库迁移
  reset-password  重置管理员密码
  backup          备份数据库和上传文件为 zip
  restore         从备份 zip 恢复（先停止服务）
  import          导入 Markdown 目录或 zip
  version         输出版本信息

配置使用 BLOG_* 环境变量，详见 README.md。
`)
}

func serve(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", "", "监听地址，覆盖 BLOG_ADDR")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if *addr != "" {
		cfg.Addr = *addr
	}
	logger := newLogger(cfg)
	slog.SetDefault(logger)

	gdb, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer db.Close(gdb)

	if err := db.Migrate(gdb); err != nil {
		return fmt.Errorf("数据库迁移失败: %w", err)
	}

	themes, err := theme.NewManager(cfg.ThemesDir, logger, theme.WithLua(cfg.LuaEnabled))
	if err != nil {
		return fmt.Errorf("加载主题失败: %w", err)
	}

	settingsStore := settings.New(gdb)
	if slug, err := settingsStore.Get(context.Background(), "active_theme", "default"); err != nil {
		logger.Warn("read active theme", "error", err)
	} else if slug != themes.Current().Slug {
		if err := themes.Activate(slug); err != nil {
			logger.Warn("activate saved theme", "error", err, "slug", slug)
		}
	}

	srv, err := web.New(web.Deps{
		Config:   cfg,
		DB:       gdb,
		Logger:   logger,
		Sessions: auth.NewManager(gdb, cfg.SessionTTL, cfg.SecureCookies()),
		Limiter:  auth.NewLimiter(5, 15*time.Minute),
		Themes:   themes,
		Settings: settingsStore,
		Content:  content.New(gdb),
		Media:    media.New(gdb, filepath.Join(cfg.DataDir, "uploads")),
		Menus:    menu.New(gdb),
		Options:  options.New(gdb),
		Widgets:  widget.New(gdb),
	})
	if err != nil {
		return err
	}

	httpServer := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	errCh := make(chan error, 1)
	go func() {
		logger.Info("server_start",
			"addr", cfg.Addr,
			"base_url", cfg.BaseURL,
			"env", cfg.Env,
			"data_dir", cfg.DataDir,
			"theme", themes.Current().Slug,
			"version", version.Version,
		)
		if err := httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errCh <- err
		}
	}()

	select {
	case err := <-errCh:
		return err
	case <-ctx.Done():
	}

	logger.Info("server_stopping")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := httpServer.Shutdown(shutdownCtx); err != nil {
		return fmt.Errorf("关闭服务: %w", err)
	}
	logger.Info("server_stopped")
	return nil
}

func migrate(args []string) error {
	fs := flag.NewFlagSet("migrate", flag.ContinueOnError)
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	gdb, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer db.Close(gdb)
	if err := db.Migrate(gdb); err != nil {
		return err
	}
	fmt.Println("迁移完成:", cfg.DataDir)
	return nil
}

func resetPassword(args []string) error {
	fs := flag.NewFlagSet("reset-password", flag.ContinueOnError)
	username := fs.String("user", "admin", "管理员用户名")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	gdb, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer db.Close(gdb)
	if err := db.Migrate(gdb); err != nil {
		return err
	}

	var user model.User
	if err := gdb.Where("username = ? COLLATE NOCASE", *username).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("用户 %q 不存在", *username)
		}
		return err
	}

	reader := bufio.NewReader(os.Stdin)
	password, err := readPassword(reader, "新密码: ")
	if err != nil {
		return err
	}
	confirm, err := readPassword(reader, "确认新密码: ")
	if err != nil {
		return err
	}
	if password != confirm {
		return errors.New("两次输入的密码不一致")
	}
	if err := auth.ValidatePassword(password); err != nil {
		return err
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}

	now := time.Now().UTC()
	err = gdb.Transaction(func(tx *gorm.DB) error {
		if err := tx.Model(&model.User{}).Where("id = ?", user.ID).
			Updates(map[string]any{"password_hash": hash, "updated_at": now}).Error; err != nil {
			return err
		}
		return tx.Where("user_id = ?", user.ID).Delete(&model.Session{}).Error
	})
	if err != nil {
		return err
	}
	fmt.Println("密码已重置，旧会话已失效。")
	return nil
}

func printVersion() error {
	fmt.Printf("myblog %s\n", version.Version)
	fmt.Printf("commit: %s\n", version.Commit)
	fmt.Printf("built:  %s\n", version.Date)
	fmt.Printf("go:     %s\n", runtime.Version())
	return nil
}

func readPassword(in *bufio.Reader, prompt string) (string, error) {
	fmt.Fprint(os.Stderr, prompt)
	if term.IsTerminal(int(os.Stdin.Fd())) {
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return "", err
		}
		return string(b), nil
	}
	line, err := in.ReadString('\n')
	if err != nil && !errors.Is(err, io.EOF) {
		return "", err
	}
	return strings.TrimRight(line, "\r\n"), nil
}

func newLogger(cfg config.Config) *slog.Logger {
	opts := &slog.HandlerOptions{Level: cfg.LogLevel}
	if cfg.IsProduction() {
		return slog.New(slog.NewJSONHandler(os.Stdout, opts))
	}
	return slog.New(slog.NewTextHandler(os.Stdout, opts))
}

func restoreBackup(args []string) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	defaultData := os.Getenv("BLOG_DATA_DIR")
	if defaultData == "" {
		defaultData = "data"
	}
	dataDir := fs.String("data-dir", defaultData, "数据目录")
	force := fs.Bool("force", false, "覆盖已有数据库")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("用法: blog restore [-force] <备份.zip>")
	}
	if err := backup.Restore(fs.Arg(0), *dataDir, *force); err != nil {
		return err
	}
	fmt.Println("已恢复到", *dataDir)
	return nil
}

func importMarkdown(args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	overwrite := fs.Bool("overwrite", false, "覆盖同路径的已有内容")
	reportPath := fs.String("report", "", "把导入报告写成 JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("用法: blog import [-overwrite] [-report out.json] <目录或 zip>")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	gdb, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer db.Close(gdb)
	if err := db.Migrate(gdb); err != nil {
		return fmt.Errorf("数据库迁移失败: %w", err)
	}
	result, err := importer.FromSource(context.Background(), gdb, cfg.DataDir, fs.Arg(0), *overwrite)
	if err != nil {
		return err
	}
	fmt.Printf("导入完成：新增 %d，跳过 %d，失败 %d，媒体 %d\n",
		result.Imported, result.Skipped, result.Failed, result.Media)
	for reason, count := range result.Reasons {
		fmt.Printf("  %s: %d\n", reason, count)
	}
	for _, failure := range result.Failures {
		fmt.Println("  失败:", failure)
	}
	if *reportPath != "" {
		body, err := json.MarshalIndent(result, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(*reportPath, body, 0o600); err != nil {
			return err
		}
		fmt.Println("报告写入", *reportPath)
	}
	if result.Failed > 0 {
		return fmt.Errorf("有 %d 个文件导入失败", result.Failed)
	}
	return nil
}
