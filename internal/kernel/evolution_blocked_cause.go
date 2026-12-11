package kernel

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/jackc/pgx/v5"
)

// evolutionFailureLabel turns the failure_kind / stop_reason recorded by the
// provider terminal observation into a short, credential-free label. Only the
// classification code is kept; anything unexpected becomes "unknown".
func evolutionFailureLabel(kind, stopReason string) string {
	kind = evolutionSafeCode(kind)
	if kind == "" {
		return "unknown"
	}
	if kind == "stop_reason" {
		if sr := evolutionSafeCode(stopReason); sr != "" {
			return "stop_reason(" + sr + ")"
		}
	}
	return kind
}

// evolutionSafeCode accepts only short identifier-like codes.
func evolutionSafeCode(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 40 {
		return ""
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return ""
		}
	}
	return s
}

// evolutionFailureCauses counts failure labels and renders them by descending
// count, then ascending name, e.g. "timeout×2, stop_reason(max_tokens)×1".
// Empty labels count as unknown; no input yields an empty string.
func evolutionFailureCauses(kinds []string) string {
	if len(kinds) == 0 {
		return ""
	}
	counts := map[string]int{}
	for _, k := range kinds {
		if k = strings.TrimSpace(k); k == "" {
			k = "unknown"
		}
		counts[k]++
	}
	names := make([]string, 0, len(counts))
	for k := range counts {
		names = append(names, k)
	}
	sort.Slice(names, func(i, j int) bool {
		if counts[names[i]] != counts[names[j]] {
			return counts[names[i]] > counts[names[j]]
		}
		return names[i] < names[j]
	})
	parts := make([]string, len(names))
	for i, k := range names {
		parts[i] = fmt.Sprintf("%s×%d", k, counts[k])
	}
	return strings.Join(parts, ", ")
}

// evolutionBlockedSummaryWithCause extends evolutionBlockedSummary with the
// failure classification. An empty causes string leaves the summary unchanged.
func evolutionBlockedSummaryWithCause(n, limit int, causes string) string {
	base := evolutionBlockedSummary(n, limit)
	if causes == "" {
		return base
	}
	return base + "；失败原因：" + causes
}

// evolutionBlockedCauses is the best-effort rendering used when closing a
// round: a lookup failure yields an empty string and never changes the outcome.
func evolutionBlockedCauses(ctx context.Context, tx pgx.Tx, s Scope, mission string) string {
	kinds, err := blockedEvolutionFailureKinds(ctx, tx, s, mission)
	if err != nil {
		return ""
	}
	return evolutionFailureCauses(kinds)
}

// blockedEvolutionFailureKinds lists the failure labels recorded by failed
// provider turns of the mission. worker_observations has no timestamp column,
// so rows are ordered by id only; callers aggregate counts, which do not depend
// on order. It runs in a savepoint so a query failure never poisons the
// enclosing transaction.
func blockedEvolutionFailureKinds(ctx context.Context, tx pgx.Tx, s Scope, mission string) ([]string, error) {
	sub, err := tx.Begin(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := sub.Query(ctx, `SELECT COALESCE(o.data->'usage'->>'failure_kind',''),COALESCE(o.data->'usage'->>'stop_reason','')
FROM worker_observations o
JOIN worker_sessions w ON w.company_id=o.company_id AND w.id=o.session_id
JOIN tasks t ON t.company_id=w.company_id AND t.id=w.task_id
WHERE o.company_id=$1 AND t.mission_id=$2 AND o.reason='provider_terminal'
AND o.data->>'state' IN ('failed','inconclusive') AND o.data->>'outcome'<>'cancelled'
ORDER BY o.id`, s.company, mission)
	if err != nil {
		_ = sub.Rollback(ctx)
		return nil, err
	}
	var kinds []string
	for rows.Next() {
		var kind, stop string
		if err = rows.Scan(&kind, &stop); err != nil {
			rows.Close()
			_ = sub.Rollback(ctx)
			return nil, err
		}
		kinds = append(kinds, evolutionFailureLabel(kind, stop))
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		_ = sub.Rollback(ctx)
		return nil, err
	}
	return kinds, sub.Commit(ctx)
}
