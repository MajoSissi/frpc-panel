// Package logs 管理每个实例的日志文件：收集、轮转、读取、筛选与导出。
package logs

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"gopkg.in/natefinch/lumberjack.v2"
)

// Options 是日志读取/筛选参数。
type Options struct {
	Level   string `json:"level"`   // "", "debug", "info", "warn", "error"
	Keyword string `json:"keyword"` // 关键字（不区分大小写）
	Limit   int    `json:"limit"`   // 最多返回多少行（从尾部取）；0 表示不限
	File    string `json:"file"`    // 指定日志文件名；空表示全部（按时间排序合并）
	Offset  int64  `json:"offset"`  // 文件偏移（用于跟随）
}

// Line 是一条日志。
type Line struct {
	Time  string `json:"time"`
	Level string `json:"level"`
	Msg   string `json:"msg"`
	Raw   string `json:"raw"`
}

// LogFile 描述一个日志文件。
type LogFile struct {
	Name    string `json:"name"`
	Size    int64  `json:"size"`
	ModTime string `json:"modTime"`
}

// Manager 管理日志目录与轮转写入。
type Manager struct {
	baseDir    string
	maxSizeMB  int
	maxBackups int
	maxAgeDays int
	mu         sync.Mutex
	writers    map[string]*lumberjack.Logger
}

// New 创建日志管理器。baseDir 为数据目录，日志位于 baseDir/logs/<id>/。
func New(baseDir string, maxSizeMB, maxBackups, maxAgeDays int) *Manager {
	if maxSizeMB <= 0 {
		maxSizeMB = 5
	}
	if maxBackups <= 0 {
		maxBackups = 5
	}
	if maxAgeDays <= 0 {
		maxAgeDays = 30
	}
	return &Manager{
		baseDir:    baseDir,
		maxSizeMB:  maxSizeMB,
		maxBackups: maxBackups,
		maxAgeDays: maxAgeDays,
		writers:    map[string]*lumberjack.Logger{},
	}
}

// Configure 动态更新日志限制；已打开的写入器同步新阈值。
func (m *Manager) Configure(maxSizeMB, maxBackups, maxAgeDays int) {
	if maxSizeMB <= 0 {
		maxSizeMB = 5
	}
	if maxBackups <= 0 {
		maxBackups = 5
	}
	if maxAgeDays <= 0 {
		maxAgeDays = 30
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.maxSizeMB = maxSizeMB
	m.maxBackups = maxBackups
	m.maxAgeDays = maxAgeDays
	for _, w := range m.writers {
		w.MaxSize = maxSizeMB
		w.MaxBackups = maxBackups
		w.MaxAge = maxAgeDays
	}
}

// Dir 返回实例日志目录。
func (m *Manager) Dir(id string) string {
	return filepath.Join(m.baseDir, "logs", id)
}

func (m *Manager) file(id string) string {
	return filepath.Join(m.Dir(id), "frpc.log")
}

// Writer 返回实例的日志写入器（带轮转），stdout/stderr 都写入这里。
func (m *Manager) Writer(id string) io.Writer {
	m.mu.Lock()
	defer m.mu.Unlock()
	if w, ok := m.writers[id]; ok {
		return w
	}
	_ = os.MkdirAll(m.Dir(id), 0o755)
	w := &lumberjack.Logger{
		Filename:   m.file(id),
		MaxSize:    m.maxSizeMB,
		MaxBackups: m.maxBackups,
		MaxAge:     m.maxAgeDays,
		LocalTime:  true,
	}
	m.writers[id] = w
	return w
}

// Close 关闭实例日志写入器（实例停止时调用）。
func (m *Manager) Close(id string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if w, ok := m.writers[id]; ok {
		_ = w.Close()
		delete(m.writers, id)
	}
}

// Remove 删除实例日志目录。
func (m *Manager) Remove(id string) error {
	m.Close(id)
	return os.RemoveAll(m.Dir(id))
}

// Files 列出实例的日志文件，按修改时间从旧到新。
func (m *Manager) Files(id string) ([]LogFile, error) {
	entries, err := os.ReadDir(m.Dir(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []LogFile{}, nil
		}
		return nil, err
	}
	files := make([]LogFile, 0, len(entries))
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		if !strings.HasPrefix(name, "frpc") {
			continue
		}
		info, err := e.Info()
		if err != nil {
			continue
		}
		files = append(files, LogFile{
			Name:    name,
			Size:    info.Size(),
			ModTime: info.ModTime().UTC().Format(time.RFC3339),
		})
	}
	sort.Slice(files, func(i, j int) bool {
		ti, _ := time.Parse(time.RFC3339, files[i].ModTime)
		tj, _ := time.Parse(time.RFC3339, files[j].ModTime)
		if ti.Equal(tj) {
			return files[i].Name < files[j].Name
		}
		return ti.Before(tj)
	})
	return files, nil
}

var ansiRe = strings.NewReplacer(
	"\x1b[0m", "", "\x1b[1;34m", "", "\x1b[1;33m", "", "\x1b[1;31m", "",
	"\x1b[1;32m", "", "\x1b[1;36m", "", "\x1b[1;35m", "", "\x1b[1m", "", "\x1b[0;37m", "",
)

func stripANSI(s string) string {
	if !strings.ContainsRune(s, 0x1b) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == 0x1b {
			// skip ESC [ ... letter
			j := i + 1
			if j < len(s) && s[j] == '[' {
				j++
				for j < len(s) && !(s[j] >= '@' && s[j] <= '~') {
					j++
				}
				i = j
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

// parseLine 解析 frpc 日志行：`2026-12-30 21:07:16.100 [I] [file:line] msg`。
func parseLine(raw string) Line {
	clean := stripANSI(raw)
	clean = strings.TrimRight(clean, "\r\n")
	l := Line{Raw: clean}
	rest := clean
	// 时间
	if len(rest) >= 23 && rest[4] == '-' && rest[7] == '-' && rest[13] == ':' {
		l.Time = rest[:23]
		rest = strings.TrimSpace(rest[23:])
	}
	if strings.HasPrefix(rest, "[") {
		if end := strings.IndexByte(rest, ']'); end > 1 {
			tag := rest[1:end]
			switch strings.ToUpper(tag) {
			case "I", "INFO":
				l.Level = "info"
			case "W", "WARN", "WARNING":
				l.Level = "warn"
			case "E", "ERROR":
				l.Level = "error"
			case "D", "DEBUG":
				l.Level = "debug"
			case "T", "TRACE":
				l.Level = "trace"
			}
			if l.Level != "" {
				rest = strings.TrimSpace(rest[end+1:])
			}
		}
	}
	l.Msg = rest
	if l.Level == "" {
		l.Level = "info"
	}
	return l
}

func matchLevel(lineLevel, want string) bool {
	if want == "" {
		return true
	}
	want = strings.ToLower(want)
	if want == "warning" {
		want = "warn"
	}
	// 选择 warn 时也显示 error
	if want == "warn" && lineLevel == "error" {
		return true
	}
	return strings.EqualFold(lineLevel, want)
}

// Read 读取并筛选日志。Limit 从尾部取。
func (m *Manager) Read(id string, opt Options) ([]Line, int64, error) {
	files, err := m.Files(id)
	if err != nil {
		return nil, 0, err
	}
	var paths []string
	if opt.File != "" {
		p := filepath.Join(m.Dir(id), filepath.Base(opt.File))
		if _, err := os.Stat(p); err != nil {
			return nil, 0, fmt.Errorf("日志文件不存在: %s", opt.File)
		}
		paths = []string{p}
	} else {
		for _, f := range files {
			paths = append(paths, filepath.Join(m.Dir(id), f.Name))
		}
	}
	out := []Line{}
	var size int64
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		info, _ := f.Stat()
		if info != nil {
			size += info.Size()
		}
		sc := bufio.NewScanner(f)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			if strings.TrimSpace(sc.Text()) == "" {
				continue
			}
			l := parseLine(sc.Text())
			if strings.TrimSpace(l.Msg) == "" && l.Time == "" {
				continue
			}
			if !matchLevel(l.Level, opt.Level) {
				continue
			}
			if opt.Keyword != "" && !strings.Contains(strings.ToLower(l.Raw), strings.ToLower(opt.Keyword)) {
				continue
			}
			out = append(out, l)
		}
		f.Close()
	}
	if opt.Limit > 0 && len(out) > opt.Limit {
		out = out[len(out)-opt.Limit:]
	}
	return out, size, nil
}

// ReadFromOffset 从指定文件偏移读取追加的新行（用于跟随），按文件大小变化检测。
func (m *Manager) ReadFromOffset(id, file string, offset int64) ([]Line, int64, error) {
	p := m.file(id)
	if file != "" {
		p = filepath.Join(m.Dir(id), filepath.Base(file))
	}
	f, err := os.Open(p)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, 0, nil
		}
		return nil, 0, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	if info.Size() < offset {
		offset = 0
	}
	if info.Size() == offset {
		return nil, offset, nil
	}
	if _, err := f.Seek(offset, io.SeekStart); err != nil {
		return nil, 0, err
	}
	var out []Line
	r := bufio.NewReader(f)
	var consumed int64
	for {
		raw, err := r.ReadString('\n')
		if len(raw) > 0 {
			if !strings.HasSuffix(raw, "\n") {
				// 不完整的一行，等下次
				break
			}
			consumed += int64(len(raw))
			if strings.TrimSpace(stripANSI(raw)) == "" {
				continue
			}
			out = append(out, parseLine(raw))
		}
		if err != nil {
			break
		}
	}
	return out, offset + consumed, nil
}

// Export 导出日志为文本。
func (m *Manager) Export(id string, opt Options) (string, error) {
	lines, _, err := m.Read(id, opt)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(l.Raw)
		b.WriteByte('\n')
	}
	return b.String(), nil
}

// Clean 清空实例日志。
func (m *Manager) Clean(id string) error {
	m.Close(id)
	entries, err := os.ReadDir(m.Dir(id))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, e := range entries {
		_ = os.Remove(filepath.Join(m.Dir(id), e.Name()))
	}
	return nil
}

var _ = utf8.RuneLen
