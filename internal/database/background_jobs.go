package database

import "fmt"

// BackgroundWork is what a long job is doing. Unlike the progress of an
// operation, which counts tasks, it counts what the user cares about.
type BackgroundWork struct {
	Stage  string // such as "Indexing"
	Unit   string // "files" or "bytes"
	Done   int64
	Total  int64 // 0 if it is not known yet
	Failed int64
}

// SetBackgroundWork reports whether the operation is still active. The work of a
// finished operation does not change.
func (s *Store) SetBackgroundWork(operationID string, work BackgroundWork) (bool, error) {
	result, err := s.Exec(`UPDATE background_operations
		SET work_stage = ?, work_unit = ?, work_done = ?, work_total = ?, work_failed = ?
		WHERE id = ? AND status IN ('pending', 'running')`,
		work.Stage, work.Unit, work.Done, work.Total, work.Failed, operationID)
	if err != nil {
		return false, fmt.Errorf("set background work: %w", err)
	}
	rows, err := result.RowsAffected()
	return rows > 0, err
}

// SetBackgroundJobStopped says whether jobs of a kind may start by themselves.
func (s *Store) SetBackgroundJobStopped(q Querier, kind string, stopped bool) error {
	statement := `DELETE FROM stopped_background_jobs WHERE kind = ?`
	if stopped {
		statement = `INSERT OR IGNORE INTO stopped_background_jobs (kind) VALUES (?)`
	}
	if _, err := q.Exec(statement, kind); err != nil {
		return fmt.Errorf("stop or allow background job: %w", err)
	}
	return nil
}

func (s *Store) BackgroundJobStopped(q Querier, kind string) (stopped bool, err error) {
	err = q.QueryRow(`SELECT EXISTS (SELECT 1 FROM stopped_background_jobs WHERE kind = ?)`, kind).Scan(&stopped)
	if err != nil {
		return false, fmt.Errorf("read stopped background jobs: %w", err)
	}
	return stopped, nil
}

// DeleteHiddenFinishedBackgroundOperations forgets finished operations of a kind
// that were never shown.
func (s *Store) DeleteHiddenFinishedBackgroundOperations(kind string) error {
	tx, err := s.Begin()
	if err != nil {
		return fmt.Errorf("begin deleting hidden background operations: %w", err)
	}
	defer func() { _ = tx.Rollback() }()
	const hidden = `SELECT o.id FROM background_operations o
		WHERE o.kind = ? AND o.visible = 0 AND o.status IN ('completed', 'failed', 'canceled')
		AND NOT EXISTS (SELECT 1 FROM background_tasks t WHERE t.operation_id = o.id AND t.status IN ('pending', 'running'))`
	if _, err := tx.Exec(`DELETE FROM background_tasks WHERE operation_id IN (`+hidden+`)`, kind); err != nil {
		return fmt.Errorf("delete tasks of hidden background operations: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM background_operations WHERE id IN (`+hidden+`)`, kind); err != nil {
		return fmt.Errorf("delete hidden background operations: %w", err)
	}
	return tx.Commit()
}
