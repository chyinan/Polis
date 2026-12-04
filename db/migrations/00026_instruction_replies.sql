-- +goose Up
CREATE TABLE instruction_replies(
 company_id text NOT NULL, instruction_id text NOT NULL,employee_id text NOT NULL,session_id text NOT NULL,
 reply text NOT NULL, received_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(company_id,instruction_id,employee_id),
 FOREIGN KEY(company_id,instruction_id) REFERENCES operator_instructions(company_id,id),
 FOREIGN KEY(company_id,session_id) REFERENCES worker_sessions(company_id,id)
);
ALTER TABLE notification_intents ADD COLUMN digest_id text;
WITH batches AS (
 INSERT INTO notification_intents(company_id,id,event_kind,subject_id,payload,state)
 SELECT company_id,md5(random()::text),'notification.digest',company_id,
 jsonb_build_object('content','Polis 历史通知汇总 · ' ||company_id||'，共 '||count(*)||' 条。其中成果暂存 '||count(*) FILTER(WHERE event_kind='artifact.stage')||' 条，使命取消 '||count(*) FILTER(WHERE event_kind='mission.cancel')||' 条，员工异常 '||count(*) FILTER(WHERE event_kind LIKE 'provider.%')||' 条。'), 'pending'
 FROM notification_intents WHERE state='pending' AND event_kind<>'notification.test' GROUP BY company_id HAVING count(*)>1 RETURNING company_id,id
)
UPDATE notification_intents i SET digest_id=b.id FROM batches b WHERE i.company_id=b.company_id AND i.state='pending' AND i.event_kind<>'notification.test';
-- +goose Down
ALTER TABLE notification_intents DROP COLUMN digest_id;
DROP TABLE instruction_replies;
