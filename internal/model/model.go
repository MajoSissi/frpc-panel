package model

// Group 是实例分组。
type Group struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"createdAt"`
}

// Instance 是 frpc 实例元信息；frpc 配置本身只存放在 TOML 文件中。
type Instance struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	GroupID   int64  `json:"groupId"`
	Autostart bool   `json:"autostart"`
	CreatedAt string `json:"createdAt"`
	UpdatedAt string `json:"updatedAt"`
}

// 实例运行状态。
const (
	StatusRunning  = "running"
	StatusStarting = "starting"
	StatusStopped  = "stopped"
	StatusError    = "error"
)

// Proxy 是 frpc 隧道（代理）状态。
type Proxy struct {
	Name       string `json:"name"`
	Type       string `json:"type"`
	Status     string `json:"status"`
	Err        string `json:"err,omitempty"`
	LocalAddr  string `json:"localAddr,omitempty"`
	RemoteAddr string `json:"remoteAddr,omitempty"`
	Plugin     string `json:"plugin,omitempty"`
}

// RuntimeState 是实例的实时运行状态。
type RuntimeState struct {
	Status    string  `json:"status"`
	PID       int     `json:"pid,omitempty"`
	StartedAt string  `json:"startedAt,omitempty"`
	LastError string  `json:"lastError,omitempty"`
	Proxies   []Proxy `json:"proxies"`
}

// InstanceView 是实例元信息 + 运行状态。
type InstanceView struct {
	Instance
	RuntimeState
}

// Settings 是面板设置。
type Settings struct {
	LogRetentionDays int `json:"logRetentionDays"`
	LogMaxSizeMB     int `json:"logMaxSizeMB"`
}

// DefaultSettings 返回默认设置。
func DefaultSettings() Settings {
	return Settings{
		LogRetentionDays: 7,
		LogMaxSizeMB:     5,
	}
}
