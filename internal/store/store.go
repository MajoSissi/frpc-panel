package store

import (
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"frpc-panel/internal/model"
)

// ErrNotFound 表示记录不存在。
var ErrNotFound = errors.New("not found")

// ErrDuplicate 表示名称冲突（如分组重名）。
var ErrDuplicate = errors.New("duplicate")

// Store 封装 SQLite 持久化：分组、实例元信息、设置。
type Store struct {
	db *sql.DB
}

// Open 打开（必要时创建）数据库并执行迁移。
func Open(path string) (*Store, error) {
	dsn := "file:" + strings.ReplaceAll(path, "\\", "/") +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	s := &Store{db: db}
	if err := s.migrate(); err != nil {
		db.Close()
		return nil, err
	}
	return s, nil
}

// Close 关闭数据库。
func (s *Store) Close() error { return s.db.Close() }

func (s *Store) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS groups (
	id INTEGER PRIMARY KEY AUTOINCREMENT,
	name TEXT NOT NULL UNIQUE,
	created_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS instances (
	id TEXT PRIMARY KEY,
	name TEXT NOT NULL,
	group_id INTEGER NOT NULL DEFAULT 0,
	autostart INTEGER NOT NULL DEFAULT 0,
	created_at TEXT NOT NULL,
	updated_at TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS settings (
	key TEXT PRIMARY KEY,
	value TEXT NOT NULL
);
CREATE TABLE IF NOT EXISTS config_views (
	instance_id TEXT PRIMARY KEY,
	format TEXT NOT NULL,
	raw TEXT NOT NULL,
	toml_hash TEXT NOT NULL
);`
	if _, err := s.db.Exec(schema); err != nil {
		return err
	}
	// 兼容旧数据库：补充 autostart 字段
	has, err := s.hasColumn("instances", "autostart")
	if err != nil {
		return err
	}
	if !has {
		_, err = s.db.Exec(`ALTER TABLE instances ADD COLUMN autostart INTEGER NOT NULL DEFAULT 0`)
	}
	return err
}

func (s *Store) hasColumn(table, column string) (bool, error) {
	rows, err := s.db.Query(`PRAGMA table_info(` + table + `)`)
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var cid int
		var name, typ string
		var notnull, pk int
		var dflt sql.NullString
		if err := rows.Scan(&cid, &name, &typ, &notnull, &dflt, &pk); err != nil {
			return false, err
		}
		if name == column {
			return true, nil
		}
	}
	return false, rows.Err()
}

func now() string { return time.Now().UTC().Format(time.RFC3339) }

// ---- 分组 ----

func (s *Store) ListGroups() ([]model.Group, error) {
	rows, err := s.db.Query(`SELECT id, name, created_at FROM groups ORDER BY id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Group{}
	for rows.Next() {
		var g model.Group
		if err := rows.Scan(&g.ID, &g.Name, &g.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

func (s *Store) CreateGroup(name string) (model.Group, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.Group{}, fmt.Errorf("分组名称不能为空")
	}
	g := model.Group{Name: name, CreatedAt: now()}
	res, err := s.db.Exec(`INSERT INTO groups(name, created_at) VALUES(?, ?)`, g.Name, g.CreatedAt)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return model.Group{}, fmt.Errorf("分组 %q 已存在: %w", name, ErrDuplicate)
		}
		return model.Group{}, err
	}
	g.ID, _ = res.LastInsertId()
	return g, nil
}

func (s *Store) UpdateGroup(id int64, name string) (model.Group, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.Group{}, fmt.Errorf("分组名称不能为空")
	}
	res, err := s.db.Exec(`UPDATE groups SET name = ? WHERE id = ?`, name, id)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			return model.Group{}, fmt.Errorf("分组 %q 已存在: %w", name, ErrDuplicate)
		}
		return model.Group{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.Group{}, ErrNotFound
	}
	var g model.Group
	err = s.db.QueryRow(`SELECT id, name, created_at FROM groups WHERE id = ?`, id).
		Scan(&g.ID, &g.Name, &g.CreatedAt)
	return g, err
}

func (s *Store) DeleteGroup(id int64) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`UPDATE instances SET group_id = 0 WHERE group_id = ?`, id); err != nil {
		return err
	}
	res, err := tx.Exec(`DELETE FROM groups WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return tx.Commit()
}

// ---- 实例 ----

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func (s *Store) ListInstances() ([]model.Instance, error) {
	rows, err := s.db.Query(`SELECT id, name, group_id, autostart, created_at, updated_at FROM instances ORDER BY created_at, id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []model.Instance{}
	for rows.Next() {
		var i model.Instance
		var autostart int
		if err := rows.Scan(&i.ID, &i.Name, &i.GroupID, &autostart, &i.CreatedAt, &i.UpdatedAt); err != nil {
			return nil, err
		}
		i.Autostart = autostart != 0
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *Store) GetInstance(id string) (model.Instance, error) {
	var i model.Instance
	var autostart int
	err := s.db.QueryRow(`SELECT id, name, group_id, autostart, created_at, updated_at FROM instances WHERE id = ?`, id).
		Scan(&i.ID, &i.Name, &i.GroupID, &autostart, &i.CreatedAt, &i.UpdatedAt)
	i.Autostart = autostart != 0
	if errors.Is(err, sql.ErrNoRows) {
		return i, ErrNotFound
	}
	return i, err
}

func (s *Store) CreateInstance(i model.Instance) (model.Instance, error) {
	t := now()
	if i.CreatedAt == "" {
		i.CreatedAt = t
	}
	i.UpdatedAt = t
	_, err := s.db.Exec(`INSERT INTO instances(id, name, group_id, autostart, created_at, updated_at) VALUES(?, ?, ?, ?, ?, ?)`,
		i.ID, i.Name, i.GroupID, boolInt(i.Autostart), i.CreatedAt, i.UpdatedAt)
	return i, err
}

func (s *Store) UpdateInstance(id, name string, groupID int64, autostart bool) (model.Instance, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return model.Instance{}, fmt.Errorf("实例名称不能为空")
	}
	res, err := s.db.Exec(`UPDATE instances SET name = ?, group_id = ?, autostart = ?, updated_at = ? WHERE id = ?`,
		name, groupID, boolInt(autostart), now(), id)
	if err != nil {
		return model.Instance{}, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return model.Instance{}, ErrNotFound
	}
	return s.GetInstance(id)
}

func (s *Store) DeleteInstance(id string) error {
	_, _ = s.db.Exec(`DELETE FROM config_views WHERE instance_id = ?`, id)
	res, err := s.db.Exec(`DELETE FROM instances WHERE id = ?`, id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// ---- 配置编辑视图（非 TOML 格式的用户原文缓存，仅用于编辑器展示；TOML 仍是配置唯一真源） ----

func (s *Store) SaveConfigView(instanceID, format, raw, tomlHash string) error {
	_, err := s.db.Exec(`INSERT INTO config_views(instance_id, format, raw, toml_hash) VALUES(?, ?, ?, ?)
		ON CONFLICT(instance_id) DO UPDATE SET format = excluded.format, raw = excluded.raw, toml_hash = excluded.toml_hash`,
		instanceID, format, raw, tomlHash)
	return err
}

func (s *Store) GetConfigView(instanceID string) (format, raw, tomlHash string, ok bool, err error) {
	row := s.db.QueryRow(`SELECT format, raw, toml_hash FROM config_views WHERE instance_id = ?`, instanceID)
	err = row.Scan(&format, &raw, &tomlHash)
	if errors.Is(err, sql.ErrNoRows) {
		return "", "", "", false, nil
	}
	if err != nil {
		return "", "", "", false, err
	}
	return format, raw, tomlHash, true, nil
}

func (s *Store) DeleteConfigView(instanceID string) error {
	_, err := s.db.Exec(`DELETE FROM config_views WHERE instance_id = ?`, instanceID)
	return err
}

// ---- 设置 ----

// GetSettings 读取设置，缺失项使用默认值。
func (s *Store) GetSettings() (model.Settings, error) {
	st := model.DefaultSettings()
	rows, err := s.db.Query(`SELECT key, value FROM settings`)
	if err != nil {
		return st, err
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if err := rows.Scan(&k, &v); err != nil {
			return st, err
		}
		switch k {
		case "logRetentionDays":
			fmt.Sscanf(v, "%d", &st.LogRetentionDays)
		case "logMaxSizeMB":
			fmt.Sscanf(v, "%d", &st.LogMaxSizeMB)
		}
	}
	if st.LogRetentionDays <= 0 {
		st.LogRetentionDays = 7
	}
	if st.LogMaxSizeMB <= 0 {
		st.LogMaxSizeMB = 5
	}
	return st, rows.Err()
}

// SetSettings 保存设置。
func (s *Store) SetSettings(st model.Settings) error {
	if st.LogRetentionDays <= 0 {
		st.LogRetentionDays = 7
	}
	if st.LogMaxSizeMB <= 0 {
		st.LogMaxSizeMB = 5
	}
	pairs := map[string]string{
		"logRetentionDays": fmt.Sprintf("%d", st.LogRetentionDays),
		"logMaxSizeMB":     fmt.Sprintf("%d", st.LogMaxSizeMB),
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for k, v := range pairs {
		if _, err := tx.Exec(`INSERT INTO settings(key, value) VALUES(?, ?)
			ON CONFLICT(key) DO UPDATE SET value = excluded.value`, k, v); err != nil {
			return err
		}
	}
	return tx.Commit()
}
