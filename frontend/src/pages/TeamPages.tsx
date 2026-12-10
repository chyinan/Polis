// pattern: Imperative Shell

import {useEffect, useMemo, useState} from 'react';
import {FileCheck2, Link2, Users, Wrench, X} from 'lucide-react';
import type {WorkbenchApi} from '../data/workbench-api';
import {useCompanyList, useCompanyOverview, useSendOperatorInstruction, useOperatorInstructions} from '../data/workbench-query';
import type {ArtifactSummary, CompanyOverviewView, EmployeeSummary, TaskState, TaskSummary} from '../domain/workbench';
import {formatEntityId} from '../domain/activity-presentation';
import {labelDisplayValue, labelRole} from '../domain/display-labels';
import {selectCheckpointForTask} from '../domain/checkpoint-projection';
import {employeeActivity, employeeActivityLine, employeeInitial, employeeStatusLabel, reportedCount} from '../domain/employee-presentation';
import {StatusBadge} from '../components/status-badge/StatusBadge';
import {EmployeeAvatar} from '../components/employee-avatar/EmployeeAvatar';
import {OrgChartCanvas} from '../components/org-chart-canvas/OrgChartCanvas';
import {EmployeeSubpage, TaskSubpage, type EmployeeSubpageTab, type TaskSubpageTab} from './SubpagePanels';
import {PageHeader, QueryState, Row, Tabs, TechnicalDetails, type Tone} from '../components/page-kit/PageKit';
import {toNumber} from '../domain/workbench-metrics';
import shared from '../styles/workbench.module.css';
import styles from './TeamPages.module.css';

type PageProps = Readonly<{api: WorkbenchApi; companyId: string}>;
/* ==================================================================================== */
/* Employees                                                                             */
/* ==================================================================================== */

type EmployeeTab = 'overview' | EmployeeSubpageTab;

const EMPLOYEE_TABS: ReadonlyArray<Readonly<{id: EmployeeTab; label: string}>> = [
  {id: 'overview', label: '概览'},
  {id: 'responsibilities', label: '职责'},
  {id: 'collaboration', label: '协作'},
  {id: 'memory', label: '记忆'},
  {id: 'handover', label: '交接'},
  {id: 'tools', label: '工具'},
  {id: 'workspace', label: '工作区'},
];

export function EmployeesPage({api, companyId}: PageProps) {
  const query = useCompanyOverview(api, companyId);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [tab, setTab] = useState<EmployeeTab>('overview');
  if (query.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="公司 / 员工" title="员工" /><QueryState label="正在读取员工" query={query} /></div>;

  const overview = query.data;
  const employees = overview.employees;
  const selected = employees.find(employee => employee.employeeId === selectedId) ?? employees[0] ?? null;
  const working = employees.filter(employee => employee.status.primary === 'working').length;

  return <div className={shared.viewStack}>
    <PageHeader eyebrow="公司 / 员工" meta={<><span className={styles.metaStrong}>{employees.length}</span> 名员工 · <span className={styles.metaLive}>{working} 人在工作</span></>} title="员工" />
    {employees.length === 0 ? <div className={styles.emptyPanel}>还没有员工。在 设置 → 员工编制 中添加。</div> : <>
      <ul className={styles.rosterGrid}>
        {employees.map(employee => <li key={employee.employeeId}>
          <button aria-pressed={selected?.employeeId === employee.employeeId} className={styles.rosterCard} data-activity={employeeActivity(employee.status.primary, employee.status.tone)} data-employee-id={employee.employeeId} data-employee-state={employee.status.primary} onClick={() => setSelectedId(employee.employeeId)} type="button">
            <div className={styles.rosterTop}>
              <EmployeeAvatar employee={employee} />
              <div className={styles.rosterName}><strong>{employee.displayName}</strong><span>{labelRole(employee.role)}</span></div>
              <StatusBadge compact label={employeeStatusLabel(employee.status.primary, employee.sessionState)} tone={employee.status.tone} />
            </div>
            <p className={styles.rosterActivity}>{employeeActivityLine(employee)}</p>
            <div className={styles.rosterFoot}>
              {employee.profile === null ? <span /> : <span className={styles.modelChip}>{employee.profile}</span>}
              <span className={styles.rosterStat}>{toNumber(employee.openObligationCount)} 项责任</span>
            </div>
          </button>
        </li>)}
      </ul>
      {selected === null ? null : <section className={styles.detailPanel}>
        <header className={styles.detailHead}>
          <EmployeeAvatar employee={selected} size="lg" />
          <div className={styles.detailTitle}>
            <h2>{selected.displayName}</h2>
            <span>{labelRole(selected.role)} · {employeeActivityLine(selected)}</span>
          </div>
          <StatusBadge label={employeeStatusLabel(selected.status.primary, selected.sessionState)} tone={selected.status.tone} />
        </header>
        <EmployeeInstructions key={selected.employeeId} api={api} companyId={companyId} employee={selected} overview={overview} />
        <Tabs active={tab} onChange={setTab} tabs={EMPLOYEE_TABS} />
        <div className={styles.detailBody}>
          {tab === 'overview' ? <EmployeeOverview employee={selected} overview={overview} /> : <EmployeeSubpage employee={selected} overview={overview} tab={tab} />}
        </div>
      </section>}
    </>}
  </div>;
}

/** "2 个请求 · 1 个工具", or a plain-language fallback when the runtime does not report counts. */
function EmployeeInstructions({api, companyId, employee, overview}: PageProps & {employee: EmployeeSummary; overview: CompanyOverviewView}) {
  const [text,setText]=useState('');
  const send=useSendOperatorInstruction(api,companyId);
  const history=useOperatorInstructions(api,companyId);
  const active=overview.mission.state==='active';
  const task = overview.tasks.find(item => item.taskId === employee.currentTask?.id);
  const outcome = employee.turnOutcome === 'COMPLETED' ? '模型已结束本轮' : employee.turnOutcome;
  return <section className={styles.subSection}><h3>会话记录</h3>
    <p>{outcome || employeeStatusLabel(employee.status.primary, employee.sessionState)}{task && ` · 任务${TASK_STATE_LABEL[task.state]}`}</p>
    {employee.recentTools?.length ? <p className={styles.toolHistory}>最近调用 · {employee.recentTools.join(' → ')}</p> : null}
    {active && <form onSubmit={async e=>{e.preventDefault(); if(!text.trim())return;try{await send.mutateAsync({missionId:overview.mission.missionId,employeeId:employee.employeeId,taskId:null,content:text.trim(),requestId:crypto.randomUUID()});setText('')}catch{/* shown below */}}}><label className={shared.formLabel}>给{employee.displayName}的指令<textarea className={shared.formField} maxLength={4096} value={text} onChange={e=>setText(e.target.value)} /></label><button type="submit" className={shared.commandButton} disabled={send.isPending || !text.trim()}>发送指令</button>{send.isError && <p role="alert">{send.error.message}</p>}</form>}
    {history.data?.filter(i=>i.employeeId===employee.employeeId && i.missionId===overview.mission.missionId).slice(0,5).map(i=><p key={i.instructionId} className={styles.toolHistory}>{i.content} · {i.replies?.length ? i.replies.join(' · ') : i.state === 'pending' ? '已提交' : i.state === 'applied' ? '已执行' : '已拒绝'}</p>)}
  </section>;
}

function liveWork(employee: EmployeeSummary): string {
  const requests = reportedCount(employee.status.activeModelRequests);
  const tools = reportedCount(employee.status.inFlightTools);
  if (requests === null && tools === null) return employee.status.primary === 'working' ? '工作中' : '空闲';
  if ((requests ?? 0) === 0 && (tools ?? 0) === 0) return '空闲';
  return [requests === null ? null : `${requests} 个请求`, tools === null ? null : `${tools} 个工具`].filter(Boolean).join(' · ');
}

function EmployeeOverview({employee, overview}: Readonly<{employee: EmployeeSummary; overview: CompanyOverviewView}>) {
  const budgetUsed = toNumber(employee.toolBudget.used);
  const budgetLimit = toNumber(employee.toolBudget.limit);
  const budgetPercent = budgetLimit > 0 ? Math.min(100, Math.round((budgetUsed / budgetLimit) * 100)) : 0;
  const artifacts = overview.artifacts.filter(artifact => artifact.authorEmployeeId === employee.employeeId);
  const qualificationTone: Tone = employee.qualification.status === 'supported' ? 'success' : employee.qualification.status === 'limited' ? 'warning' : employee.qualification.status === 'unsupported' ? 'danger' : 'neutral';

  return <>
    <dl className={styles.statGrid}>
      <div className={styles.stat}><dt>当前任务</dt><dd>{employee.currentTask?.label ?? '暂无'}</dd></div>
      <div className={styles.stat}><dt>模型</dt><dd className={styles.statMono}>{employee.profile ?? '未配置'}</dd><span>会话周期 #{employee.epoch}</span></div>
      <div className={styles.stat}><dt>正在进行</dt><dd>{liveWork(employee)}</dd></div>
      <div className={styles.stat}>
        <dt>工具预算</dt>
        <dd>{employee.toolBudget.used === null ? '未上报' : budgetLimit > 0 ? `${budgetUsed} / ${budgetLimit}` : `${budgetUsed} 次 / 无上限`}</dd>
        {budgetLimit > 0 ? <div className={styles.meter}><div data-level={budgetPercent >= 90 ? 'high' : budgetPercent >= 70 ? 'mid' : 'low'} style={{width: `${budgetPercent}%`}} /></div> : null}
      </div>
      <div className={styles.stat}><dt>开放责任</dt><dd>{toNumber(employee.openObligationCount)} 项</dd></div>
      <div className={styles.stat}><dt>能力资格</dt><dd><StatusBadge compact label={labelDisplayValue(employee.qualification.status)} tone={qualificationTone} /></dd></div>
    </dl>
    {artifacts.length > 0 ? <div className={styles.subSection}>
      <h3>提交的成果</h3>
      <ul className={styles.compactList}>{artifacts.map(artifact => <ArtifactRow artifact={artifact} key={artifact.artifactId} tasks={overview.tasks} />)}</ul>
    </div> : null}
    <TechnicalDetails>
      <Row label="员工 ID" mono>{employee.employeeId}</Row>
      <Row label="岗位版本" mono>{employee.roleRevision ?? '—'}</Row>
      <Row label="会话" mono>{employee.sessionId === null ? '未启动' : formatEntityId(employee.sessionId)}</Row>
      <Row label="会话状态">{labelDisplayValue(employee.sessionState)}</Row>
      <Row label="资格证据" mono>{employee.qualification.evidenceId === null ? '—' : formatEntityId(employee.qualification.evidenceId)}</Row>
    </TechnicalDetails>
  </>;
}

/* ==================================================================================== */
/* Tasks                                                                                  */
/* ==================================================================================== */

type TaskTab = 'board' | TaskSubpageTab;

const TASK_TABS: ReadonlyArray<Readonly<{id: TaskTab; label: string}>> = [
  {id: 'board', label: '看板'},
  {id: 'jobs', label: '作业'},
  {id: 'browser', label: '测试与预览'},
];

const TASK_COLUMNS: ReadonlyArray<Readonly<{state: TaskState; label: string}>> = [
  {state: 'ready', label: '待开始'},
  {state: 'working', label: '进行中'},
  {state: 'candidate', label: '待验收'},
  {state: 'completed', label: '已完成'},
  {state: 'blocked', label: '受阻'},
  {state: 'cancelled', label: '已取消'},
];

const TASK_STATE_TONE: Readonly<Record<TaskState, Tone>> = {ready: 'neutral', working: 'info', candidate: 'warning', completed: 'success', blocked: 'danger', cancelled: 'neutral'};
const TASK_STATE_LABEL: Readonly<Record<TaskState, string>> = {ready: '待开始', working: '进行中', candidate: '待验收', completed: '已完成', blocked: '受阻', cancelled: '已取消'};

const ACCEPTANCE: Readonly<Record<TaskSummary['acceptance'], Readonly<{label: string; tone: Tone}>>> = {
  not_started: {label: '未验收', tone: 'neutral'},
  candidate: {label: '待验收', tone: 'warning'},
  passed: {label: '验收通过', tone: 'success'},
  failed: {label: '验收未通过', tone: 'danger'},
  inconclusive: {label: '无结论', tone: 'neutral'},
};

const VERDICT: Readonly<Record<ArtifactSummary['verdict'], Readonly<{label: string; tone: Tone}>>> = {
  candidate: {label: '待验收', tone: 'info'},
  passed: {label: '已通过', tone: 'success'},
  failed: {label: '未通过', tone: 'danger'},
  invalidated: {label: '已作废', tone: 'neutral'},
};

export function TaskPage({api, companyId}: PageProps) {
  const query = useCompanyOverview(api, companyId);
  const [tab, setTab] = useState<TaskTab>('board');
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [drawerOpen, setDrawerOpen] = useState(false);
  if (query.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="公司 / 任务" title="任务" /><QueryState label="正在读取任务" query={query} /></div>;

  const overview = query.data;
  const tasks = overview.tasks;
  const employees = new Map(overview.employees.map(employee => [employee.employeeId, employee]));
  const selected = tasks.find(task => task.taskId === selectedId) ?? tasks[0] ?? null;
  const columns = TASK_COLUMNS.map(column => ({...column, tasks: tasks.filter(task => task.state === column.state)})).filter(column => column.state !== 'cancelled' || column.tasks.length > 0);
  const done = tasks.filter(task => task.state === 'completed').length;

  function open(taskId: string): void {
    setSelectedId(taskId);
    setDrawerOpen(true);
  }

  return <div className={shared.viewStack}>
    <PageHeader eyebrow="公司 / 任务" meta={<><span className={styles.metaStrong}>{done}/{tasks.length}</span> 已完成</>} title="任务" />
    <Tabs active={tab} onChange={setTab} tabs={TASK_TABS} />
    {tab !== 'board' ? <TaskSubpage api={api} companyId={companyId} overview={overview} tab={tab} task={selected} /> : tasks.length === 0 ? <div className={styles.emptyPanel}>还没有任务。启动使命后，员工会自己拆解出任务。</div> : <div className={styles.board}>
      {columns.map(column => <section className={styles.column} data-state={column.state} key={column.state}>
        <header className={styles.columnHead}><span className={styles.columnDot} />{column.label}<span className={styles.columnCount}>{column.tasks.length}</span></header>
        <ul className={styles.columnBody}>
          {column.tasks.length === 0 ? <li className={styles.columnEmpty}>暂无</li> : column.tasks.map(task => {
            const owner = employees.get(task.ownerEmployeeId);
            const artifactCount = overview.artifacts.filter(artifact => artifact.taskId === task.taskId).length;
            const acceptance = ACCEPTANCE[task.acceptance];
            return <li key={task.taskId}>
              <button className={styles.taskCard} data-task-state={task.state} onClick={() => open(task.taskId)} type="button">
                <strong className={styles.taskTitle}>{task.title}</strong>
                {task.dependencyLabel === null ? null : <span className={styles.taskDependency}><Link2 aria-hidden="true" size={12} />{task.dependencyLabel}</span>}
                <div className={styles.taskMeta}>
                  {task.acceptance === 'not_started' ? null : <StatusBadge compact label={acceptance.label} tone={acceptance.tone} />}
                  {artifactCount > 0 ? <span className={styles.taskCount}><FileCheck2 aria-hidden="true" size={12} />{artifactCount}</span> : null}
                  <code className={styles.taskId}>{formatEntityId(task.taskId)}</code>
                </div>
                <div className={styles.taskOwner}>
                  {owner === undefined ? null : <EmployeeAvatar employee={owner} size="sm" />}
                  <span>{owner?.displayName ?? task.ownerEmployeeId}</span>
                </div>
              </button>
            </li>;
          })}
        </ul>
      </section>)}
    </div>}
    {drawerOpen && selected !== null ? <TaskDrawer employees={employees} onClose={() => setDrawerOpen(false)} overview={overview} task={selected} /> : null}
  </div>;
}

function TaskDrawer({task, overview, employees, onClose}: Readonly<{task: TaskSummary; overview: CompanyOverviewView; employees: ReadonlyMap<string, EmployeeSummary>; onClose: () => void}>) {
  useEffect(() => {
    function onKey(event: KeyboardEvent): void {
      if (event.key === 'Escape') onClose();
    }
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  const owner = employees.get(task.ownerEmployeeId);
  const artifacts = overview.artifacts.filter(artifact => artifact.taskId === task.taskId);
  const checkpoint = selectCheckpointForTask(overview.checkpoints, task.taskId, artifacts[0] ?? null);
  const acceptance = ACCEPTANCE[task.acceptance];

  return <div className={styles.drawerBackdrop} onClick={onClose}>
    <aside aria-label={task.title} aria-modal="true" className={styles.drawer} onClick={event => event.stopPropagation()} role="dialog">
      <header className={styles.drawerHead}>
        <div>
          <StatusBadge label={TASK_STATE_LABEL[task.state]} tone={TASK_STATE_TONE[task.state]} />
          <h2>{task.title}</h2>
        </div>
        <button aria-label="关闭" className={styles.iconButton} onClick={onClose} type="button"><X aria-hidden="true" size={18} /></button>
      </header>
      <dl className={styles.drawerFacts}>
        <div><dt>负责人</dt><dd>{owner === undefined ? task.ownerEmployeeId : <><EmployeeAvatar employee={owner} size="sm" />{owner.displayName} · {labelRole(owner.role)}</>}</dd></div>
        <div><dt>验收</dt><dd><StatusBadge compact label={acceptance.label} tone={acceptance.tone} /></dd></div>
        <div><dt>依赖</dt><dd>{task.dependencyLabel ?? '无'}</dd></div>
        <div><dt>检查点</dt><dd>{checkpoint === null ? '暂无' : labelDisplayValue(checkpoint.qualificationState)}</dd></div>
      </dl>
      <div className={styles.subSection}>
        <h3>成果 <span>{artifacts.length}</span></h3>
        {artifacts.length === 0 ? <p className={styles.mutedText}>还没有提交成果。</p> : <ul className={styles.compactList}>{artifacts.map(artifact => <ArtifactRow artifact={artifact} employees={employees} key={artifact.artifactId} tasks={overview.tasks} />)}</ul>}
      </div>
      <TechnicalDetails>
        <Row label="任务 ID" mono>{task.taskId}</Row>
        <Row label="类型">{task.kind}</Row>
        <Row label="生成代数" mono>{task.generation}</Row>
        <Row label="合同版本" mono>{task.contractRevisionId ?? '—'}</Row>
        <Row label="工作区版本" mono>{task.workspaceRevision ?? '—'}</Row>
        <Row label="检查点" mono>{checkpoint === null ? '—' : `${checkpoint.checkpointId} · ${checkpoint.kind}`}</Row>
      </TechnicalDetails>
    </aside>
  </div>;
}

function ArtifactRow({artifact, tasks, employees}: Readonly<{artifact: ArtifactSummary; tasks: ReadonlyArray<TaskSummary>; employees?: ReadonlyMap<string, EmployeeSummary>}>) {
  const verdict = VERDICT[artifact.verdict];
  const author = employees?.get(artifact.authorEmployeeId);
  return <li className={styles.artifactRow} data-artifact-id={artifact.artifactId}>
    <FileCheck2 aria-hidden="true" className={styles.artifactIcon} size={16} />
    <div>
      <strong>{tasks.find(task => task.taskId === artifact.taskId)?.title ?? formatEntityId(artifact.taskId)}</strong>
      <span>{author === undefined ? '' : `${author.displayName} · `}{formatEntityId(artifact.artifactId)}</span>
    </div>
    <StatusBadge compact label={verdict.label} tone={verdict.tone} />
  </li>;
}

/* ==================================================================================== */
/* Org chart                                                                              */
/* ==================================================================================== */

type OrgNode = Readonly<{employee: EmployeeSummary; reports: ReadonlyArray<OrgNode>}>;

/** Builds the reporting tree from the company roster; anyone without a known manager reports to the company. */
function buildOrgTree(employees: ReadonlyArray<EmployeeSummary>, managerOf: ReadonlyMap<string, string>): ReadonlyArray<OrgNode> {
  const ids = new Set(employees.map(employee => employee.employeeId));
  const reportsOf = new Map<string | null, EmployeeSummary[]>();
  for (const employee of employees) {
    const manager = managerOf.get(employee.employeeId);
    const key = manager !== undefined && manager !== employee.employeeId && ids.has(manager) ? manager : null;
    reportsOf.set(key, [...(reportsOf.get(key) ?? []), employee]);
  }
  const visited = new Set<string>();
  const build = (managerId: string | null): OrgNode[] => (reportsOf.get(managerId) ?? []).filter(employee => {
    if (visited.has(employee.employeeId)) return false;
    visited.add(employee.employeeId);
    return true;
  }).map(employee => ({employee, reports: build(employee.employeeId)}));
  const tree = build(null);
  // A reporting cycle leaves people unreachable from the root; attach them to the company.
  const orphans = employees.filter(employee => !visited.has(employee.employeeId)).map(employee => ({employee, reports: []}));
  return [...tree, ...orphans];
}

export function OrgChartPage({api, companyId}: PageProps) {
  const query = useCompanyOverview(api, companyId);
  const companies = useCompanyList(api);
  const managerOf = useMemo(() => {
    const roster = companies.data?.find(company => company.id === companyId)?.roster ?? [];
    return new Map(roster.flatMap(member => member.managerId === undefined || member.managerId === '' ? [] : [[member.id, member.managerId] as const]));
  }, [companies.data, companyId]);

  if (query.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="公司 / 组织关系" title="组织关系" /><QueryState label="正在读取组织" query={query} /></div>;

  const overview = query.data;
  const tree = buildOrgTree(overview.employees, managerOf);
  const working = overview.employees.filter(employee => employee.status.primary === 'working').length;

  return <div className={shared.viewStack}>
    <PageHeader eyebrow="公司 / 组织关系" meta={<><span className={styles.metaStrong}>{overview.employees.length}</span> 名员工 · <span className={styles.metaLive}>{working} 人在工作</span></>} title="组织关系" />
    <section className={shared.orgChartCard}>
      <OrgChartCanvas header={<div><h2 className={shared.sectionTitle}>汇报关系</h2><span className={shared.orgChartMeta}>汇报线来自公司员工编制，可在 设置 → 员工编制 中调整。</span></div>}>
        <ul className={styles.orgTree}>
          <li>
            <div className={styles.orgCompany}>
              <span aria-hidden="true" className={styles.orgCompanyMark}>{employeeInitial(overview.company.name)}</span>
              <div><strong>{overview.company.name}</strong><span>{overview.mission.missionId === 'unavailable' ? '暂无使命' : overview.mission.title}</span></div>
            </div>
            {tree.length > 0 ? <ul>{tree.map(node => <OrgBranch key={node.employee.employeeId} node={node} />)}</ul> : null}
          </li>
        </ul>
      </OrgChartCanvas>
    </section>
  </div>;
}

function OrgBranch({node}: Readonly<{node: OrgNode}>) {
  const {employee} = node;
  return <li>
    <article className={styles.orgPerson} data-activity={employeeActivity(employee.status.primary, employee.status.tone)} data-employee-id={employee.employeeId}>
      <div className={styles.orgPersonHead}>
        <EmployeeAvatar employee={employee} />
        <div><strong>{employee.displayName}</strong><span>{labelRole(employee.role)}</span></div>
      </div>
      <StatusBadge compact label={employeeStatusLabel(employee.status.primary, employee.sessionState)} tone={employee.status.tone} />
      <p className={styles.orgPersonTask}>{employeeActivityLine(employee)}</p>
      <div className={styles.orgPersonFoot}>
        {employee.profile === null ? null : <span className={styles.modelChip}>{employee.profile}</span>}
        {node.reports.length > 0 ? <span className={styles.orgReports}><Users aria-hidden="true" size={12} />{node.reports.length}</span> : null}
        {(reportedCount(employee.status.inFlightTools) ?? 0) > 0 ? <span className={styles.orgReports}><Wrench aria-hidden="true" size={12} />{employee.status.inFlightTools}</span> : null}
      </div>
    </article>
    {node.reports.length > 0 ? <ul>{node.reports.map(report => <OrgBranch key={report.employee.employeeId} node={report} />)}</ul> : null}
  </li>;
}
