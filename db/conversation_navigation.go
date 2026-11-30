package db

import "context"

// ConversationTaskIDs resolves task navigation from persisted relationships.
// Titles and prompts are editable text, so they cannot establish task ownership.
func (d *DB) ConversationTaskIDs(ctx context.Context) (map[int64]int64, error) {
	rows, err := d.QueryContext(ctx, `SELECT r.conversation_id, t.id
		FROM finding_retests r JOIN findings f ON f.id=r.finding_id
		JOIN tasks t ON t.id=f.task_id WHERE r.conversation_id IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := make(map[int64]int64)
	for rows.Next() {
		var conversationID, taskID int64
		if err := rows.Scan(&conversationID, &taskID); err != nil {
			return nil, err
		}
		items[conversationID] = taskID
	}
	return items, rows.Err()
}
