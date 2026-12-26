package store

// SessionInfo is the bounded session-list projection.
type SessionInfo struct {
	ID              string
	Title           string
	Type            string
	Ward            string
	Agent           string
	CreatedAt       string
	UpdatedAt       string
	HasMessages     bool
	ExecutionStatus string
}

// ListSessions returns up to limit sessions, most recently active first.
func (s *Store) ListSessions(limit int) ([]SessionInfo, error) {
	rows, err := s.db.Query(`SELECT id, COALESCE(title,''), COALESCE(type,'chat'), COALESCE(ward,''), COALESCE(agent,''), created_at,
		COALESCE((SELECT MAX(created_at) FROM messages WHERE session_id = sessions.id), created_at) AS updated_at,
		EXISTS(SELECT 1 FROM messages WHERE session_id = sessions.id) AS has_messages,
		COALESCE((SELECT status FROM executions WHERE id = 'exec-root-' || sessions.id), '')
		FROM sessions ORDER BY updated_at DESC LIMIT ?`, limit)
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []SessionInfo
	for rows.Next() {
		var info SessionInfo
		if err := rows.Scan(&info.ID, &info.Title, &info.Type, &info.Ward, &info.Agent, &info.CreatedAt, &info.UpdatedAt, &info.HasMessages, &info.ExecutionStatus); err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return out, rows.Err()
}
