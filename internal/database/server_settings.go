package database

import "fmt"

// ServerSettings returns the settings changed in the web interface as JSON
// values by name. Configuration is resolved before schema migrations run, so a
// database that predates the table simply has none.
func (s *Store) ServerSettings() (map[string]string, error) {
	var tables int
	if err := s.QueryRow(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'server_settings'`).Scan(&tables); err != nil {
		return nil, fmt.Errorf("find stored settings: %w", err)
	}
	values := make(map[string]string)
	if tables == 0 {
		return values, nil
	}
	rows, err := s.Query(`SELECT name, value FROM server_settings`)
	if err != nil {
		return nil, fmt.Errorf("read stored settings: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var name, value string
		if err := rows.Scan(&name, &value); err != nil {
			return nil, fmt.Errorf("read stored settings: %w", err)
		}
		values[name] = value
	}
	return values, rows.Err()
}

// UpdateServerSettings stores and removes settings in one transaction. Rows it
// is not asked about are kept, including ones only a newer version understands.
func (s *Store) UpdateServerSettings(set map[string]string, unset []string) error {
	tx, err := s.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, name := range unset {
		if _, err := tx.Exec(`DELETE FROM server_settings WHERE name = ?`, name); err != nil {
			return fmt.Errorf("remove stored setting: %w", err)
		}
	}
	for name, value := range set {
		if _, err := tx.Exec(`INSERT INTO server_settings(name, value) VALUES (?, ?) ON CONFLICT(name) DO UPDATE SET value = excluded.value`, name, value); err != nil {
			return fmt.Errorf("store setting: %w", err)
		}
	}
	return tx.Commit()
}
