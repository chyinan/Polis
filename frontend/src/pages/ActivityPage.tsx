// pattern: Imperative Shell

import {CircleAlert, Radio} from 'lucide-react';
import {useMemo, useState} from 'react';
import type {ActivityStreamStatus, WorkbenchApi} from '../data/workbench-api';
import {EvolutionProgress} from './ImprovementQueue';
import {useCompanyList, useActivityEvents, useCompanyOverview} from '../data/workbench-query';
import {filterActivityEvents} from '../domain/activity-presentation';
import {labelErrorMessage} from '../domain/display-labels';
import {ActivityTimeline} from '../components/activity-timeline/ActivityTimeline';
import styles from '../styles/workbench.module.css';
import pageStyles from './ActivityPage.module.css';

type ActivityPageProps = Readonly<{
  api: WorkbenchApi;
  companyId: string;
  snapshotCursor: string | null;
  streamStatus: ActivityStreamStatus;
}>;

type ActivityFilter = 'all' | 'collaboration' | 'lifecycle' | 'evidence';

const FILTERS: ReadonlyArray<Readonly<{key: ActivityFilter; label: string}>> = [
  {key: 'all', label: '全部'},
  {key: 'collaboration', label: '协作与责任'},
  {key: 'lifecycle', label: '工作进展'},
  {key: 'evidence', label: '成果与验收'},
];

function ViewHeader({meta}: Readonly<{meta?: string}>) {
  return (
    <div className={styles.viewHeader}>
      <div>
        <p className={styles.eyebrow}>公司 / 活动</p>
        <h1 className={styles.pageTitle}>活动时间线</h1>
      </div>
      {meta === undefined ? null : <span className={pageStyles.headerMeta}>{meta}</span>}
    </div>
  );
}

export function ActivityPage({api, companyId, snapshotCursor, streamStatus}: ActivityPageProps) {
  const [filter, setFilter] = useState<ActivityFilter>('all');
  const [cursor, setCursor] = useState<string | null>(null);
  const query = useActivityEvents(api, companyId, cursor, 50, snapshotCursor);
  const companies = useCompanyList(api);
  const overview = useCompanyOverview(api, companyId);
  const employees = useMemo(() => new Map((overview.data?.employees ?? []).map(employee => [employee.employeeId, employee])), [overview.data]);

  if (query.isPending) return <div className={styles.viewStack}><ViewHeader /><div className={styles.emptyState} role="status"><Radio aria-hidden="true" className={pageStyles.loadingIcon} size={18} /><span>正在读取活动</span></div></div>;
  if (query.isError) return <div className={styles.viewStack}><ViewHeader /><div className={styles.errorState} role="alert"><CircleAlert aria-hidden="true" size={18} /><div><strong>活动读取失败</strong><p>{labelErrorMessage(query.error.message)}</p></div></div></div>;

  const raw = query.data.items.filter(e => /^(worker\.|provider\.runtime\.lifecycle|artifact\.stage)/.test(e.metadata.runtimeKind ?? '') && !['worker.active','worker.stopped'].includes(e.metadata.runtimeKind));
  const all = query.data.items.filter(e => !raw.includes(e));
  const events = filterActivityEvents(all, filter);
  const counts = new Map(FILTERS.map(item => [item.key, filterActivityEvents(all, item.key).length]));

  return (
    <div className={styles.viewStack} data-od-id="activity-timeline-view">
      <ViewHeader meta={streamStatus === 'open' ? `${all.length} 条 · 实时更新中` : `${all.length} 条`} />
      {companies.data?.some(company => company.id === companyId && company.state === 'active' && company.selfEvolution) && <EvolutionProgress api={api} companyId={companyId} />}
      <div aria-label="活动类型"  className={pageStyles.segmented} data-od-id="activity-filter-toolbar" role="group">
        {FILTERS.map(item => <button aria-pressed={filter === item.key} className={pageStyles.segment} key={item.key} onClick={() => setFilter(item.key)} type="button">
          {item.label}<span>{counts.get(item.key) ?? 0}</span>
        </button>)}
      </div>
      {filter === 'all' && raw.length > 0 && <details><summary>工具与运行记录 · {raw.length} 条</summary><ActivityTimeline employees={employees} events={raw} /></details>}
      <section data-od-id="activity-timeline-content">
        {events.length > 0 ? <ActivityTimeline employees={employees} events={events} /> : <div className={pageStyles.empty} role="status">这一类暂时没有活动。</div>}
        <div className={pageStyles.paginationBar}>
          {query.data.nextCursor !== null ? <><span>还有更早的活动</span><button className={styles.commandButton} onClick={() => setCursor(query.data.nextCursor)} type="button">加载更多</button></> : <span>已到当前快照末尾</span>}
        </div>
      </section>
    </div>
  );
}
