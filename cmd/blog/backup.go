package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"time"

	"myblog/internal/backup"
	"myblog/internal/config"
	"myblog/internal/db"
)

func createBackup(args []string) error {
	fs := flag.NewFlagSet("backup", flag.ContinueOnError)
	out := fs.String("out", "", "输出 zip 路径，默认按时间命名")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	target := *out
	if target == "" {
		target = fmt.Sprintf("blog-backup-%s.zip", time.Now().Format("20060102-150405"))
	}
	if _, err := os.Stat(target); err == nil {
		return fmt.Errorf("%s 已存在，换一个 -out 路径", target)
	}

	gdb, err := db.Open(cfg.DataDir)
	if err != nil {
		return err
	}
	defer db.Close(gdb)

	if err := backup.Create(context.Background(), gdb, cfg.DataDir, target); err != nil {
		return err
	}
	fmt.Println("备份完成:", target)
	fmt.Println("恢复：停止服务，把 zip 里的 blog.db 和 uploads/ 解压回数据目录。")
	return nil
}
