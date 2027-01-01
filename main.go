package main

import (
	"context"
	"embed"
	"errors"
	"io/fs"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"frpc-panel/internal/api"
	"frpc-panel/internal/binary"
	"frpc-panel/internal/logs"
	"frpc-panel/internal/runner"
	"frpc-panel/internal/store"
)

//go:embed all:web/dist
var webDist embed.FS

func main() {
	log.SetFlags(log.LstdFlags | log.Lmsgprefix)
	log.SetPrefix("[frpc-panel] ")

	dataDir := "data"
	binDir := "bin"
	port := envOr("PORT", "15656")
	addr := ":" + port

	for _, dir := range []string{filepath.Join(dataDir, "configs"), filepath.Join(dataDir, "logs"), binDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			log.Fatalf("创建目录失败: %v", err)
		}
	}

	st, err := store.Open(filepath.Join(dataDir, "panel.db"))
	if err != nil {
		log.Fatalf("打开数据库失败: %v", err)
	}
	defer st.Close()

	settings, err := st.GetSettings()
	if err != nil {
		log.Fatalf("读取设置失败: %v", err)
	}
	logMgr := logs.New(dataDir, settings.LogMaxSizeMB, 5, settings.LogRetentionDays)
	binMgr := binary.NewManager(binDir)
	logRunner := runner.New(dataDir, logMgr, binMgr.BinPath())

	sub, err := fs.Sub(webDist, "web/dist")
	if err != nil {
		log.Fatalf("加载内嵌前端失败: %v", err)
	}

	srv := api.New(api.Options{
		Store:   st,
		Runner:  logRunner,
		Logs:    logMgr,
		Binary:  binMgr,
		DataDir: dataDir,
		WebFS:   sub,
	})

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 后台：确保 frpc 二进制存在（失败时重试），就绪后启动自启动实例
	go ensureBinaryAndAutostart(ctx, st, binMgr, logRunner)

	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		log.Printf("监听 %s，数据目录 %s，二进制目录 %s", addr, dataDir, binDir)
		if err := httpSrv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("HTTP 服务错误: %v", err)
		}
	}()

	<-ctx.Done()
	log.Printf("正在关闭...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	_ = httpSrv.Shutdown(shutdownCtx)
	logRunner.StopAll()
	log.Printf("已停止")
}

// ensureBinaryAndAutostart 确保 frpc 二进制可用并在就绪后启动自启动实例。
// 容器重建后 bin/ 会丢失，下载可能因网络抖动失败，因此失败后按退避间隔无限重试。
func ensureBinaryAndAutostart(ctx context.Context, st *store.Store, binMgr *binary.Manager, r *runner.Runner) {
	delay := 5 * time.Second
	for {
		if _, err := os.Stat(binMgr.BinPath()); err == nil {
			// 已存在则直接启动自启动实例
			logRunnerReady(binMgr, r)
			startAutostartInstances(st, r)
			return
		}
		c, cancel := context.WithTimeout(ctx, 5*time.Minute)
		err := binMgr.EnsureInstalled(c)
		cancel()
		if err == nil {
			logRunnerReady(binMgr, r)
			startAutostartInstances(st, r)
			return
		}
		if ctx.Err() != nil {
			return
		}
		log.Printf("自动安装 frpc 二进制失败: %v（%s 后重试）", err, delay)
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay):
		}
		if delay < time.Minute {
			delay *= 2
			if delay > time.Minute {
				delay = time.Minute
			}
		}
	}
}

func logRunnerReady(binMgr *binary.Manager, r *runner.Runner) {
	if p := binMgr.BinPath(); p != "" {
		r.SetBinaryPath(p)
	}
	if info := binMgr.Info(); info.Installed {
		log.Printf("frpc 二进制就绪: %s (%s)", info.Path, info.Version)
	}
}

// startAutostartInstances 启动开启了自启动的实例。
func startAutostartInstances(st *store.Store, r *runner.Runner) {
	list, err := st.ListInstances()
	if err != nil {
		log.Printf("读取实例列表失败: %v", err)
		return
	}
	for _, inst := range list {
		if !inst.Autostart {
			continue
		}
		if err := r.Start(inst.ID); err != nil {
			log.Printf("实例 %s(%s) 自启动失败: %v", inst.Name, inst.ID, err)
		} else {
			log.Printf("实例 %s(%s) 已自启动", inst.Name, inst.ID)
		}
	}
}

func envOr(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}
