package conf

import (
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	_ "modernc.org/sqlite"
)

func isSQLitePath(p string) bool {
	ext := strings.ToLower(filepath.Ext(p))
	return ext == ".db" || ext == ".sqlite" || ext == ".sqlite3"
}

func openSQLite(path string) (*sql.DB, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	if _, err := db.Exec(`
		PRAGMA journal_mode=WAL;
		PRAGMA busy_timeout=5000;
		CREATE TABLE IF NOT EXISTS config_kv (
			key   TEXT PRIMARY KEY,
			value TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS channels (
			id         TEXT PRIMARY KEY,
			sort_order INTEGER NOT NULL,
			data       TEXT NOT NULL
		);
		CREATE TABLE IF NOT EXISTS uplinks (
			port       TEXT PRIMARY KEY,
			sort_order INTEGER NOT NULL,
			data       TEXT NOT NULL
		);
	`); err != nil {
		_ = db.Close()
		return nil, err
	}
	return db, nil
}

func loadSQLite(path string) (*Config, error) {
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		return Default(), nil
	}
	db, err := openSQLite(path)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	c := Default()

	var setRaw string
	if err := db.QueryRow(`SELECT value FROM config_kv WHERE key='settings'`).Scan(&setRaw); err == nil {
		if err := json.Unmarshal([]byte(setRaw), &c.Settings); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	var grpRaw string
	if err := db.QueryRow(`SELECT value FROM config_kv WHERE key='groups'`).Scan(&grpRaw); err == nil {
		if err := json.Unmarshal([]byte(grpRaw), &c.Groups); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	var epgRaw string
	if err := db.QueryRow(`SELECT value FROM config_kv WHERE key='epg'`).Scan(&epgRaw); err == nil {
		if err := json.Unmarshal([]byte(epgRaw), &c.EPG); err != nil {
			return nil, err
		}
	} else if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}

	_ = db.QueryRow(`SELECT value FROM config_kv WHERE key='uplink_mode'`).Scan(&c.UplinkMode)

	rows, err := db.Query(`SELECT data FROM channels ORDER BY sort_order ASC`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			rows.Close()
			return nil, err
		}
		var ch Channel
		if err := json.Unmarshal([]byte(raw), &ch); err != nil {
			rows.Close()
			return nil, err
		}
		c.Channels = append(c.Channels, ch)
	}
	rows.Close()

	urows, err := db.Query(`SELECT data FROM uplinks ORDER BY sort_order ASC`)
	if err != nil {
		return nil, err
	}
	for urows.Next() {
		var raw string
		if err := urows.Scan(&raw); err != nil {
			urows.Close()
			return nil, err
		}
		var up Uplink
		if err := json.Unmarshal([]byte(raw), &up); err != nil {
			urows.Close()
			return nil, err
		}
		c.Uplinks = append(c.Uplinks, up)
	}
	urows.Close()

	normalizeConfig(c)
	return c, nil
}

func saveSQLite(path string, c *Config) error {
	db, err := openSQLite(path)
	if err != nil {
		return err
	}
	defer db.Close()

	tx, err := db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	kvPairs := []struct {
		k string
		v any
	}{
		{"settings", c.Settings},
		{"groups", c.Groups},
		{"epg", c.EPG},
		{"uplink_mode", c.UplinkMode},
	}
	for _, kv := range kvPairs {
		var raw string
		if s, ok := kv.v.(string); ok {
			raw = s
		} else {
			b, err := json.Marshal(kv.v)
			if err != nil {
				return err
			}
			raw = string(b)
		}
		if _, err := tx.Exec(`INSERT INTO config_kv(key, value) VALUES(?, ?) ON CONFLICT(key) DO UPDATE SET value=excluded.value`, kv.k, raw); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`DELETE FROM channels`); err != nil {
		return err
	}
	for i, ch := range c.Channels {
		b, err := json.Marshal(ch)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO channels(id, sort_order, data) VALUES(?, ?, ?)`, ch.ID, i, string(b)); err != nil {
			return err
		}
	}

	if _, err := tx.Exec(`DELETE FROM uplinks`); err != nil {
		return err
	}
	for i, up := range c.Uplinks {
		b, err := json.Marshal(up)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(`INSERT INTO uplinks(port, sort_order, data) VALUES(?, ?, ?)`, up.Port, i, string(b)); err != nil {
			return err
		}
	}

	return tx.Commit()
}
