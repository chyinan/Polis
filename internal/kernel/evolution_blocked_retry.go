package kernel

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// evolutionBlockedRetryLimit is how many worker sessions a blocked task of an
// autonomous mission may already have used and still be released for another
// attempt. A single runtime interruption must not void the whole round.
const evolutionBlockedRetryLimit = 2

// evolutionBlockedAction decides what to do with a blocked task that already
// has the given number of worker sessions: "retry" while within the limit,
// otherwise "close". A non-positive session count is treated as a retry.
func evolutionBlockedAction(sessions int, limit int) string {
	if sessions <= 0 || sessions <= limit {
		return "retry"
	}
	return "close"
}

// evolutionBlockedSummary is the Chinese inspection summary recorded when a
// round is closed because the worker was interrupted too many times.
func evolutionBlockedSummary(n, limit int) string {
	return fmt.Sprintf("员工回合连续中断 %d 次（上限 %d），本轮关闭", n, limit)
}

// releaseBlockedEvolutionTasks releases every blocked task of the mission back
// to ready when all of them are still within the retry limit. It reports
// whether it did so, and otherwise the largest session count seen.
func releaseBlockedEvolutionTasks(ctx context.Context, tx pgx.Tx, s Scope, mission string) (bool, int, error) {
	rows, err := tx.Query(ctx, `SELECT t.id,count(w.id) FROM tasks t
LEFT JOIN worker_sessions w ON w.company_id=t.company_id AND w.task_id=t.id
WHERE t.company_id=$1 AND t.mission_id=$2 AND t.state='blocked' GROUP BY t.id`, s.company, mission)
	if err != nil {
		return false, 0, err
	}
	defer rows.Close()
	found, retry, most := false, true, 0
	for rows.Next() {
		var id string
		var n int64
		if err = rows.Scan(&id, &n); err != nil {
			return false, 0, err
		}
		found = true
		if int(n) > most {
			most = int(n)
		}
		if evolutionBlockedAction(int(n), evolutionBlockedRetryLimit) != "retry" {
			retry = false
		}
	}
	if err = rows.Err(); err != nil {
		return false, 0, err
	}
	rows.Close()
	if !found || !retry {
		return false, most, nil
	}
	_, err = tx.Exec(ctx, `UPDATE tasks SET state='ready' WHERE company_id=$1 AND mission_id=$2 AND state='blocked'`, s.company, mission)
	return err == nil, most, err
}
