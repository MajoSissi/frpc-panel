// Package runner 监管 frpc 子进程：启动/停止/重启、日志收集、状态与隧道状态采集。
package runner

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/pelletier/go-toml/v2"

	"frpc-panel/internal/logs"
	"frpc-panel/internal/model"
)

// ErrAlreadyRunning / ErrNotRunning 等。
var (
	ErrAlreadyRunning = errors.New("实例已在运行")
	ErrNotRunning     = errors.New("实例未在运行")
	ErrBinaryMissing  = errors.New("frpc 二进制不存在，请先下载或更新二进制")
)

// Runner 监管所有实例进程。
type Runner struct {
	dataDir string
	logs    *logs.Manager
	binPath string

	mu   sync.Mutex
	proc map[string]*process
}

type process struct {
	cmd       *exec.Cmd
	status    string
	pid       int
	startedAt string
	lastError string
	stopping  bool
	done      chan struct{}
}

// New 创建 Runner。
func New(dataDir string, logMgr *logs.Manager, binPath string) *Runner {
	return &Runner{
		dataDir: dataDir,
		logs:    logMgr,
		binPath: binPath,
		proc:    map[string]*process{},
	}
}

// SetBinaryPath 更新二进制路径（下载完成后）。
func (r *Runner) SetBinaryPath(p string) {
	r.mu.Lock()
	r.binPath = p
	r.mu.Unlock()
}

// BinaryPath 返回当前二进制路径。
func (r *Runner) BinaryPath() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.binPath
}

// ConfigPath 返回实例配置路径。
func (r *Runner) ConfigPath(id string) string {
	return filepath.Join(r.dataDir, "configs", id+".toml")
}

// ProcessAlive 判断实例进程是否在运行。
func (r *Runner) ProcessAlive(id string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	p, ok := r.proc[id]
	return ok && p.status == model.StatusRunning
}

// Start 启动实例。
func (r *Runner) Start(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if p, ok := r.proc[id]; ok && (p.status == model.StatusRunning || p.status == model.StatusStarting) {
		return ErrAlreadyRunning
	}
	cfgPath := r.ConfigPath(id)
	if abs, err := filepath.Abs(cfgPath); err == nil {
		cfgPath = abs
	}
	if _, err := os.Stat(cfgPath); err != nil {
		return fmt.Errorf("配置文件不存在: %s", cfgPath)
	}
	bin := r.binPath
	if bin == "" {
		return ErrBinaryMissing
	}
	if abs, err := filepath.Abs(bin); err == nil {
		bin = abs
	}
	if _, err := os.Stat(bin); err != nil {
		return ErrBinaryMissing
	}
	// 清理旧日志写入器，重新打开
	r.logs.Close(id)
	w := r.logs.Writer(id)

	cmd := exec.Command(bin, "-c", cfgPath)
	cmd.Dir = filepath.Dir(cfgPath)
	cmd.Stdout = w
	cmd.Stderr = w
	cmd.Env = append(os.Environ(), "NO_COLOR=1")
	configureProcAttr(cmd)

	p := &process{
		cmd:       cmd,
		status:    model.StatusStarting,
		startedAt: time.Now().UTC().Format(time.RFC3339),
		done:      make(chan struct{}),
	}
	r.proc[id] = p

	if err := cmd.Start(); err != nil {
		p.status = model.StatusError
		p.lastError = err.Error()
		close(p.done)
		return fmt.Errorf("启动 frpc 失败: %w", err)
	}
	p.pid = cmd.Process.Pid
	p.status = model.StatusRunning

	go r.wait(id, p)
	return nil
}

func (r *Runner) wait(id string, p *process) {
	err := p.cmd.Wait()
	r.logs.Close(id)
	r.mu.Lock()
	defer r.mu.Unlock()
	// 如果已被重启替换，不覆盖新进程状态
	if cur, ok := r.proc[id]; !ok || cur != p {
		close(p.done)
		return
	}
	if p.stopping {
		p.status = model.StatusStopped
		p.pid = 0
	} else {
		p.status = model.StatusError
		p.pid = 0
		if err != nil {
			p.lastError = "进程退出: " + err.Error()
		} else {
			p.lastError = "进程退出（退出码 0）"
		}
	}
	close(p.done)
}

// Stop 停止实例（优雅终止，超时后强制结束）。
func (r *Runner) Stop(id string) error {
	r.mu.Lock()
	p, ok := r.proc[id]
	if !ok || p.status == model.StatusStopped || p.status == model.StatusError {
		r.mu.Unlock()
		return ErrNotRunning
	}
	if p.status == model.StatusStarting {
		r.mu.Unlock()
		return ErrNotRunning
	}
	p.stopping = true
	cmd := p.cmd
	done := p.done
	r.mu.Unlock()

	terminate(cmd)
	select {
	case <-done:
	case <-time.After(8 * time.Second):
		_ = cmd.Process.Kill()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
	return nil
}

// Restart 重启实例。
func (r *Runner) Restart(id string) error {
	_ = r.Stop(id)
	// 等待旧进程结束
	r.mu.Lock()
	if p, ok := r.proc[id]; ok {
		done := p.done
		r.mu.Unlock()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
		}
	} else {
		r.mu.Unlock()
	}
	return r.Start(id)
}

// StopAll 停止所有运行中的实例。
func (r *Runner) StopAll() {
	r.mu.Lock()
	ids := make([]string, 0, len(r.proc))
	for id, p := range r.proc {
		if p.status == model.StatusRunning {
			ids = append(ids, id)
		}
	}
	r.mu.Unlock()
	var wg sync.WaitGroup
	for _, id := range ids {
		wg.Add(1)
		go func(id string) {
			defer wg.Done()
			_ = r.Stop(id)
		}(id)
	}
	wg.Wait()
}

// Remove 停止并删除进程记录。
func (r *Runner) Remove(id string) {
	_ = r.Stop(id)
	r.mu.Lock()
	delete(r.proc, id)
	r.mu.Unlock()
	r.logs.Close(id)
}

// State 返回实例运行状态（含 frpc 代理状态）。
func (r *Runner) State(id string) model.RuntimeState {
	r.mu.Lock()
	p, ok := r.proc[id]
	st := model.RuntimeState{Status: model.StatusStopped, Proxies: []model.Proxy{}}
	if ok {
		st.Status = p.status
		st.PID = p.pid
		st.StartedAt = p.startedAt
		st.LastError = p.lastError
	}
	r.mu.Unlock()
	if st.Status == model.StatusRunning {
		st.Proxies = r.fetchProxies(id)
	}
	return st
}

// ---- 隧道状态采集（frpc webServer API）----

type adminConfig struct {
	Addr     string
	Port     int
	User     string
	Password string
}

func (r *Runner) adminConfig(id string) (adminConfig, bool) {
	data, err := os.ReadFile(r.ConfigPath(id))
	if err != nil {
		return adminConfig{}, false
	}
	var cfg struct {
		WebServer struct {
			Addr     string `toml:"addr"`
			Port     int    `toml:"port"`
			User     string `toml:"user"`
			Password string `toml:"password"`
		} `toml:"webServer"`
	}
	if err := toml.Unmarshal(data, &cfg); err != nil {
		return adminConfig{}, false
	}
	if cfg.WebServer.Port == 0 {
		return adminConfig{}, false
	}
	addr := cfg.WebServer.Addr
	if addr == "" || addr == "0.0.0.0" || addr == "::" {
		addr = "127.0.0.1"
	}
	return adminConfig{
		Addr:     addr,
		Port:     cfg.WebServer.Port,
		User:     cfg.WebServer.User,
		Password: cfg.WebServer.Password,
	}, true
}

type adminStatusResp map[string][]struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Status     string `json:"status"`
	Err        string `json:"err"`
	LocalAddr  string `json:"local_addr"`
	RemoteAddr string `json:"remote_addr"`
	Plugin     string `json:"plugin"`
}

var adminClient = &http.Client{Timeout: 2 * time.Second}

func (r *Runner) fetchProxies(id string) []model.Proxy {
	ac, ok := r.adminConfig(id)
	if !ok {
		return []model.Proxy{}
	}
	url := fmt.Sprintf("http://%s:%d/api/status", ac.Addr, ac.Port)
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return []model.Proxy{}
	}
	if ac.User != "" || ac.Password != "" {
		req.SetBasicAuth(ac.User, ac.Password)
	}
	resp, err := adminClient.Do(req)
	if err != nil {
		return []model.Proxy{}
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return []model.Proxy{}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return []model.Proxy{}
	}
	var st adminStatusResp
	if err := json.Unmarshal(body, &st); err != nil {
		return []model.Proxy{}
	}
	out := []model.Proxy{}
	for typ, list := range st {
		for _, p := range list {
			t := p.Type
			if t == "" {
				t = typ
			}
			out = append(out, model.Proxy{
				Name:       p.Name,
				Type:       t,
				Status:     p.Status,
				Err:        p.Err,
				LocalAddr:  p.LocalAddr,
				RemoteAddr: p.RemoteAddr,
				Plugin:     p.Plugin,
			})
		}
	}
	return out
}

// HasActiveTunnels 检查是否存在正在活动的隧道（任一实例有 status=running 的 proxy）。
func (r *Runner) HasActiveTunnels() bool {
	r.mu.Lock()
	ids := make([]string, 0, len(r.proc))
	for id, p := range r.proc {
		if p.status == model.StatusRunning {
			ids = append(ids, id)
		}
	}
	r.mu.Unlock()
	for _, id := range ids {
		for _, px := range r.fetchProxies(id) {
			if px.Status == "running" {
				return true
			}
		}
	}
	return false
}

// RunningIDs 返回所有运行中的实例 ID。
func (r *Runner) RunningIDs() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []string{}
	for id, p := range r.proc {
		if p.status == model.StatusRunning {
			out = append(out, id)
		}
	}
	return out
}

// OSBinaryName 返回当前平台的 frpc 可执行文件名。
func OSBinaryName() string {
	if runtime.GOOS == "windows" {
		return "frpc.exe"
	}
	return "frpc"
}

// ValidateConfig 使用 frpc verify 校验配置文件（二进制存在时）。
func (r *Runner) ValidateConfig(cfgPath string) error {
	bin := r.BinaryPath()
	if bin == "" {
		return ErrBinaryMissing
	}
	if abs, err := filepath.Abs(bin); err == nil {
		bin = abs
	}
	if _, err := os.Stat(bin); err != nil {
		return ErrBinaryMissing
	}
	cmd := exec.Command(bin, "verify", "-c", cfgPath)
	configureProcAttr(cmd)
	out, err := cmd.CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(msg)
	}
	return nil
}
