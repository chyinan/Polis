// pattern: Imperative Shell

import {useState} from 'react';
import {ChevronDown} from 'lucide-react';
import type {ActivityEvent, EmployeeSummary} from '../../domain/workbench';
import {getActivityPresentation} from '../../domain/activity-presentation';
import {labelActivityKind, labelActivityText} from '../../domain/display-labels';
import {StatusBadge} from '../status-badge/StatusBadge';
import {EmployeeAvatar} from '../employee-avatar/EmployeeAvatar';
import styles from './ActivityTimeline.module.css';

type ActivityTimelineProps = Readonly<{
  events: ReadonlyArray<ActivityEvent>;
  /** Lets employee events show the person's avatar and display name. */
  employees?: ReadonlyMap<string, EmployeeSummary>;
  compact?: boolean;
}>;

const TIME_ZONE = 'Asia/Shanghai';

function dayKey(iso: string): string {
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? 'unknown' : new Intl.DateTimeFormat('en-CA', {timeZone: TIME_ZONE}).format(date);
}

function dayLabel(key: string): string {
  if (key === 'unknown') return '时间未知';
  const today = dayKey(new Date().toISOString());
  const yesterday = dayKey(new Date(Date.now() - 86_400_000).toISOString());
  if (key === today) return '今天';
  if (key === yesterday) return '昨天';
  const [year, month, day] = key.split('-');
  return `${year} 年 ${Number(month)} 月 ${Number(day)} 日`;
}

function timeOfDay(iso: string): string {
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? '--:--' : new Intl.DateTimeFormat('zh-CN', {hour: '2-digit', minute: '2-digit', hour12: false, timeZone: TIME_ZONE}).format(date);
}

function groupByDay(events: ReadonlyArray<ActivityEvent>): ReadonlyArray<Readonly<{key: string; events: ReadonlyArray<ActivityEvent>}>> {
  const groups: Array<{key: string; events: ActivityEvent[]}> = [];
  for (const event of events) {
    const key = dayKey(event.occurredAt);
    const last = groups[groups.length - 1];
    if (last !== undefined && last.key === key) last.events.push(event);
    else groups.push({key, events: [event]});
  }
  return groups;
}

export function ActivityTimeline({events, employees, compact = false}: ActivityTimelineProps) {
  const [expandedId, setExpandedId] = useState<string | null>(null);
  const [copiedReference, setCopiedReference] = useState<string | null>(null);
  const [copyFailure, setCopyFailure] = useState(false);

  async function copyEvidenceReference(reference: string): Promise<void> {
    try {
      await navigator.clipboard.writeText(reference);
      setCopiedReference(reference);
      setCopyFailure(false);
    } catch {
      setCopiedReference(null);
      setCopyFailure(true);
    }
  }

  return (
    <section aria-label="活动时间线" className={styles.timeline}>
      {groupByDay(events).map(group => <section className={styles.day} key={group.key}>
        <h2 className={styles.dayLabel}><span>{dayLabel(group.key)}</span><small>{group.events.length} 条</small></h2>
        <ol className={styles.list}>
          {group.events.map(event => {
            const presentation = getActivityPresentation(event.kind);
            const employee = event.actor.kind === 'employee' ? employees?.get(event.actor.id) : undefined;
            const kind = event.metadata.runtimeKind;
            const titles: Record<string, string> = {
              'task.handoff.impact': '检查前端与接口影响', 'task.handoff.acceptance': '独立验收候选',
              'mission.peer.sent': '发送同事消息', 'mission.peer.received': '收到同事消息',
              'task.handoff.plan': '规划工作', 'task.handoff.review': '提交直属负责人审核', 'task.handoff.revise': '退回修改',
              'task.handoff.approve': '直属负责人验收通过', 'task.delivery': '提交工作成果', 'maintenance.verify': '完成源码验证',
              'maintenance.trial.promoted': '采纳新版本', 'maintenance.trial.start': '启动隔离试跑', 'maintenance.trial.failed': '试跑失败',
              'worker.tool_call': '调用工具', 'worker.active':'开始工作', 'worker.stopped':'会话结束',
              'mission.task.prepare':'分配任务', 'mission.succeeded':'使命完成', 'provider.runtime.lifecycle':'员工运行状态更新'
            };
            const detail = event.metadata.instructions || event.metadata.tool || (kind ? '' : labelActivityText(event.detail));
            const isExpanded = expandedId === event.id;
            return (
              <li className={styles.item} data-event-kind={event.kind} data-tone={presentation.tone} key={event.id}>
                <time className={styles.time} dateTime={event.occurredAt}>{timeOfDay(event.occurredAt)}</time>
                <span className={styles.marker}>
                  {employee === undefined ? <span aria-hidden="true" className={styles.systemMark}>{presentation.symbol}</span> : <EmployeeAvatar employee={employee} size="sm" />}
                </span>
                <div className={styles.body}>
                  <div className={styles.headline}>
                    <strong>{employee?.displayName ?? labelActivityText(event.actor.label)}</strong>
                    <h3>{titles[kind] || labelActivityText(event.summary)}</h3>
                  </div>
                  {detail.trim() === '' || detail === labelActivityText(event.summary) ? null : <p className={styles.detail}>{detail}</p>}
                  <div className={styles.meta}>
                    <StatusBadge compact label={titles[kind] ? '工作进展' : presentation.label} tone={presentation.tone} />
                    <span>{labelActivityText(event.subject.label)}</span>
                    <code>序列 {event.companySeq}</code>
                    {!compact ? <button aria-controls={`event-details-${event.id}`} aria-expanded={isExpanded} className={styles.detailButton} onClick={() => setExpandedId(current => current === event.id ? null : event.id)} type="button">
                      <ChevronDown aria-hidden="true" className={isExpanded ? styles.chevronOpen : ''} size={13} />
                      {isExpanded ? '收起详情' : '证据与详情'}
                    </button> : null}
                  </div>
                  {!compact && isExpanded ? (
                    <div className={styles.evidencePanel} id={`event-details-${event.id}`}>
                      <div className={styles.evidenceColumn}>
                        <div className={styles.evidenceLabel}>证据引用</div>
                        {event.evidenceRefs.length > 0 ? event.evidenceRefs.map(reference => <button aria-label={`复制证据引用 ${reference}`} className={styles.evidenceReference} key={reference} onClick={() => { void copyEvidenceReference(reference); }} title={reference} type="button"><code>{copiedReference === reference ? '已复制 · ' : ''}{reference}</code></button>) : <span className={styles.muted}>无显式引用</span>}
                        {copyFailure ? <span className={styles.copyFailure} role="status">复制失败，请手动复制引用。</span> : null}
                      </div>
                      <div className={styles.evidenceColumn}>
                        <div className={styles.evidenceLabel}>元数据</div>
                        {Object.entries(event.metadata).map(([key, value]) => <div className={styles.metadataRow} key={key}><span>{labelActivityKind(key)}</span><code>{labelActivityText(value)}</code></div>)}
                      </div>
                    </div>
                  ) : null}
                </div>
              </li>
            );
          })}
        </ol>
      </section>)}
    </section>
  );
}
