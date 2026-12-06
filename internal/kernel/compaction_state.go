// Current task facts for a worker returning from context compaction.
package kernel

import (
	"context"
	"encoding/json"
)

// One PostgreSQL snapshot. Ordering uses committed company event sequences,
// not random checkpoint IDs. Reading peer mail here never acknowledges it.
func (k *Kernel) CompactionState(ctx context.Context, b Binding) (json.RawMessage, error) {
	var snapshot []byte
	err := k.pool.QueryRow(ctx, `SELECT jsonb_build_object(
 'task_id',t.id,'task_state',t.state,'employee_id',s.employee_id,'mission_id',m.id,
 'snapshot_at',statement_timestamp(),'original_goal',m.goal,
 'original_goal_recorded_at',(SELECT e.payload->>'occurred_at' FROM events e WHERE e.company_id=t.company_id AND e.kind IN ('mission.create','mission.draft') AND e.payload->>'id'=m.id ORDER BY e.company_seq LIMIT 1),'assigned_at',(SELECT e.payload->>'occurred_at' FROM events e WHERE e.company_id=t.company_id AND e.kind='mission.task.prepare' AND e.payload->>'id'=t.id ORDER BY e.company_seq DESC LIMIT 1),
 'workspace_revision',w.revision,'workspace_digest',w.digest,
 'last_checkpoint',(SELECT jsonb_build_object('id',c.id,'sequence',e.company_seq,'at',e.payload->>'occurred_at','summary',c.data->>'summary','next_action',c.data->>'next_action')
 FROM worker_checkpoints c JOIN worker_sessions cs ON cs.company_id=c.company_id AND cs.id=c.session_id
 JOIN events e ON e.company_id=c.company_id AND e.kind='work.checkpoint' AND e.payload->>'id'=c.id
 WHERE c.company_id=t.company_id AND cs.task_id=t.id ORDER BY e.company_seq DESC LIMIT 1),
 'recent_operator_instructions',COALESCE((SELECT jsonb_agg(to_jsonb(i) ORDER BY i.created_at,i.id) FROM
 (SELECT id,created_at,content,state FROM operator_instructions WHERE company_id=t.company_id AND (mission_id=m.id OR (task_id IS NULL AND EXISTS(SELECT 1 FROM companies co WHERE co.id=t.company_id AND co.self_evolution))) AND (task_id IS NULL OR task_id=t.id) AND (employee_id IS NULL OR employee_id=s.employee_id) ORDER BY created_at DESC,id DESC LIMIT 4)i),'[]'::jsonb),
 'recent_peer_messages',COALESCE((SELECT jsonb_agg(to_jsonb(p) ORDER BY p.sequence) FROM
 (SELECT msg.id,msg.sender,msg.body,msg.delivery_state,e.company_seq AS sequence,e.payload->>'occurred_at' AS sent_at FROM messages msg JOIN events e ON e.company_id=msg.company_id AND e.kind='mission.peer.sent' AND e.payload->>'id'=msg.id
 WHERE msg.company_id=t.company_id AND msg.task_id=t.id AND msg.recipient=s.employee_id ORDER BY e.company_seq DESC LIMIT 4)p),'[]'::jsonb))
 FROM worker_sessions s JOIN employees emp ON emp.company_id=s.company_id AND emp.id=s.employee_id AND emp.epoch=s.epoch AND emp.enabled JOIN tasks t ON t.company_id=s.company_id AND t.id=s.task_id
 JOIN missions m ON m.company_id=t.company_id AND m.id=t.mission_id JOIN worker_workspaces w ON w.company_id=t.company_id AND w.task_id=t.id
 WHERE s.company_id=$1 AND s.id=$2 AND s.employee_id=$3 AND s.task_id=$4 AND s.epoch=$5 AND s.incarnation=$6 AND s.state='active'`, b.scope.company, b.session, b.employee, b.task, b.epoch, b.incarnation).Scan(&snapshot)
	return snapshot, err
}
