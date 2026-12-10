// pattern: Imperative Shell

import {ArrowRight, CircleAlert, CircleCheck, Coins, FileCheck2, Flag, Hand, ListChecks, Play, Radio, Square, UsersRound, Wrench, type LucideIcon} from 'lucide-react';
import {useRef, useState, type FormEvent} from 'react';
import {Link} from 'react-router-dom';
import type {ActivityEvent, ArtifactSummary, CompanyOverviewView, EmployeeSummary, PeriodicSummaryView} from '../domain/workbench';
import {formatEntityId, formatEventTime, getActivityPresentation} from '../domain/activity-presentation';
import {toNumber} from '../domain/workbench-metrics';
import {knownText, labelActivityText, labelDisplayValue, labelFreshness, labelRole} from '../domain/display-labels';
import {employeeActivityLine, employeeInitial, employeeStatusLabel} from '../domain/employee-presentation';
import {useCancelMission, useCompanyList, useCompanyOverview, useCreateMission, useStartMission} from '../data/workbench-query';
import {CommandApiError, type WorkbenchApi} from '../data/workbench-api';
import {StatusBadge} from '../components/status-badge/StatusBadge';
import {EmployeeAvatar} from '../components/employee-avatar/EmployeeAvatar';
import shared from '../styles/workbench.module.css';
import styles from './CompanyOverviewPage.module.css';

type CompanyOverviewPageProps = Readonly<{api: WorkbenchApi; companyId: string}>;
type Tone = 'info' | 'neutral' | 'success' | 'warning' | 'danger';
type Mission = CompanyOverviewView['mission'];

/* ---- Derived numbers -------------------------------------------------------- */

const MISSION_STATE: Readonly<Record<Mission['state'], Readonly<{label: string; tone: Tone}>>> = {
  draft: {label: '待启动', tone: 'neutral'},
  active: {label: '进行中', tone: 'success'},
  paused: {label: '已暂停', tone: 'warning'},
  succeeded: {label: '已完成', tone: 'success'},
  cancelled: {label: '已取消', tone: 'neutral'},
};

const ARTIFACT_VERDICT: Readonly<Record<ArtifactSummary['verdict'], Readonly<{label: string; tone: Tone}>>> = {
  candidate: {label: '待验收', tone: 'info'},
  passed: {label: '已通过', tone: 'success'},
  failed: {label: '未通过', tone: 'danger'},
  invalidated: {label: '已作废', tone: 'neutral'},
};

function missionProgress(overview: CompanyOverviewView): Readonly<{done: number; total: number; unit: string}> {
  const milestoneTotal = toNumber(overview.mission.milestoneTotal);
  if (milestoneTotal > 0) return {done: toNumber(overview.mission.verifiedMilestones), total: milestoneTotal, unit: '个里程碑'};
  const tasks = overview.tasks.filter(task => task.state !== 'cancelled');
  return {done: tasks.filter(task => task.state === 'completed').length, total: tasks.length, unit: '个任务'};
}

function openObligations(overview: CompanyOverviewView): number {
  return overview.obligations.filter(item => item.state !== 'fulfilled' && item.state !== 'declined' && item.state !== 'superseded').length;
}

function formatMoney(resources: CompanyOverviewView['resources']): Readonly<{value: string; hint: string}> {
  if (resources.moneyQuality === 'unavailable' || resources.moneyAmount === null) return {value: '—', hint: '尚未上报'};
  const symbol = resources.currency === 'CNY' || resources.currency === null ? '¥' : resources.currency === 'USD' ? '$' : `${resources.currency} `;
  return {value: `${symbol}${resources.moneyAmount}`, hint: resources.moneyQuality === 'estimated' ? '估算' : '已上报'};
}

function formatTime(iso: string): string {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return '--:--';
  return new Intl.DateTimeFormat('zh-CN', {hour: '2-digit', minute: '2-digit', hour12: false, timeZone: 'Asia/Shanghai'}).format(date);
}

/* ---- Page -------------------------------------------------------------------- */

export function CompanyOverviewPage({api, companyId}: CompanyOverviewPageProps) {
  const query = useCompanyOverview(api, companyId);
  if (query.isPending) {
    return <div className={styles.page}><h1 className={styles.srOnly}>公司总览</h1><div className={shared.emptyState} role="status"><Radio aria-hidden="true" className={shared.loadingIcon} size={18} /><span>正在读取公司</span></div></div>;
  }
  if (query.isError) {
    return <div className={styles.page}><h1 className={styles.srOnly}>公司总览</h1><div className={shared.errorState} role="alert"><CircleAlert aria-hidden="true" size={18} /><div><strong>公司数据读取失败</strong><p>{query.error.message}</p></div></div></div>;
  }

  const overview = query.data;
  const employees = new Map(overview.employees.map(employee => [employee.employeeId, employee]));

  return (
    <div className={styles.page} data-od-id="company-overview-view">
      <h1 className={styles.srOnly}>公司总览</h1>
      <Hero api={api} companyId={companyId} overview={overview} />
      <KpiStrip overview={overview} />
      {overview.summary === undefined ? null : <SummaryPanel summary={overview.summary} />}
      <div className={styles.mainGrid}>
        <ActivityPanel companyId={companyId} employees={employees} events={overview.recentActivity} />
        <TeamPanel companyId={companyId} employees={overview.employees} working={toNumber(overview.team.working)} />
      </div>
      <div className={styles.lowerGrid}>
        <AttentionPanel companyId={companyId} items={overview.attention} />
        <ArtifactsPanel companyId={companyId} employees={employees} overview={overview} />
      </div>
      <p className={styles.dataFoot}>{overview.meta.sourceLabel} · {labelFreshness(overview.meta.freshness)} · 更新于 {formatEventTime(overview.meta.observedAt)}</p>
    </div>
  );
}

/* ---- Hero: company + mission --------------------------------------------------- */

function Hero({api, companyId, overview}: Readonly<{api: WorkbenchApi; companyId: string; overview: CompanyOverviewView}>) {
  const {mission, company} = overview;
  const directory = useCompanyList(api);
  const summary = directory.data?.find(entry => entry.id === companyId);
  const isEvolutionCompany = api.mode === 'real' && summary?.state === 'active' && summary.selfEvolution === true;
  const configured = mission.missionId !== 'unavailable';
  const progress = missionProgress(overview);
  const percent = progress.total === 0 ? 0 : Math.round((progress.done / progress.total) * 100);
  const state = MISSION_STATE[mission.state];

  return (
    <section className={styles.hero} data-mission-state={mission.state}>
      <div className={styles.heroCompany}>
        <span aria-hidden="true" className={styles.companyMark}>{employeeInitial(company.name)}</span>
        <div className={styles.companyText}>
          <h2>{company.name}</h2>
          <span className={styles.companyId}>{company.companyId}</span>
        </div>
        <Link className={styles.heroLink} to={`/companies/${companyId}/activity`}>查看活动<ArrowRight aria-hidden="true" size={14} /></Link>
      </div>

      {configured ? <div className={styles.heroMission}>
        <div className={styles.missionText}>
          <div className={styles.missionKicker}><Flag aria-hidden="true" size={14} />当前使命<StatusBadge label={state.label} tone={state.tone} /></div>
          <h3 className={styles.missionTitle}>{mission.title}</h3>
          {mission.goal.trim() !== '' ? <p className={styles.missionGoal}>{mission.goal}</p> : null}
        </div>
        <div className={styles.progressBlock}>
          <div className={styles.progressNumber}><strong>{percent}<small>%</small></strong><span>{progress.done}/{progress.total} {progress.unit}</span></div>
          <div className={styles.progressTrack}><div className={styles.progressFill} style={{width: `${percent}%`}} /></div>
          {mission.milestones.length > 0 ? <ol className={styles.milestones}>
            {mission.milestones.map(milestone => <li data-state={milestone.state} key={milestone.id}><span aria-hidden="true" className={styles.milestoneDot}>{milestone.state === 'verified' ? <CircleCheck size={14} /> : null}</span>{milestone.label}</li>)}
          </ol> : knownText(mission.nextMilestone) !== null ? <p className={styles.nextMilestone}>下一步：{knownText(mission.nextMilestone)}</p> : null}
        </div>
      </div> : isEvolutionCompany ? <div className={styles.heroEmpty}>
        <div className={styles.missionKicker}><Flag aria-hidden="true" size={14} />长期使命</div>
        <h3>持续改进 Polis</h3>
        <p>{summary.mandate || '接收问题与需求，修改并验证 Polis 的运行环境。'}</p>
      </div> : <div className={styles.heroEmpty}>
        <h3>还没有使命</h3>
        <p>给团队一个目标，员工会自己拆解任务、分工协作、提交成果。</p>
      </div>}

      {isEvolutionCompany ? <Link className={shared.commandButton} to={`/companies/${companyId}/mission`}>查看改进需求<ArrowRight aria-hidden="true" size={14} /></Link>
        : !directory.isPending && <MissionControls api={api} companyId={companyId} mission={mission} />}
    </section>
  );
}

type CommandPhase = 'idle' | 'submitting' | 'accepted' | 'conflict' | 'error';

function MissionControls({api, companyId, mission}: Readonly<{api: WorkbenchApi; companyId: string; mission: Mission}>) {
  const createMutation = useCreateMission(api, companyId);
  const startMutation = useStartMission(api, companyId);
  const cancelMutation = useCancelMission(api, companyId);
  const [title, setTitle] = useState('');
  const [goal, setGoal] = useState('');
  const [acceptanceText, setAcceptanceText] = useState('');
  const [singleEmployee, setSingleEmployee] = useState(false);
  const [phase, setPhase] = useState<CommandPhase>('idle');
  const [message, setMessage] = useState<string | null>(null);
  // Request ids are reused on retry so a resubmitted command stays idempotent.
  const createRequest = useRef<Readonly<{title: string; goal: string; acceptanceText: string; requestId: string}> | null>(null);
  const startRequestID = useRef<string | null>(null);
  const cancelRequestID = useRef<string | null>(null);

  if (api.mode !== 'real') return null;

  const isSubmitting = createMutation.isPending || startMutation.isPending || cancelMutation.isPending || phase === 'submitting';
  const fail = (error: unknown) => {
    setPhase(error instanceof CommandApiError && error.status === 409 ? 'conflict' : 'error');
    setMessage(error instanceof Error ? error.message : '命令提交失败');
  };
  const succeed = (text: string) => {
    setPhase('accepted');
    setMessage(text);
  };

  const handleCreate = async (event: FormEvent<HTMLFormElement>) => {
    event.preventDefault();
    const trimmedTitle = title.trim();
    const trimmedGoal = goal.trim();
    if (trimmedTitle === '' || trimmedGoal === '') {
      setPhase('error');
      setMessage('请填写使命标题和目标');
      return;
    }
    const pending = createRequest.current?.title === trimmedTitle && createRequest.current.goal === trimmedGoal && createRequest.current.acceptanceText === acceptanceText
      ? createRequest.current
      : {title: trimmedTitle, goal: trimmedGoal, acceptanceText, requestId: crypto.randomUUID()};
    createRequest.current = pending;
    setPhase('submitting');
    setMessage(null);
    try {
      const requiredText = pending.acceptanceText.split('\n').map(line => line.trim()).filter(Boolean);
      await createMutation.mutateAsync({title: pending.title, goal: pending.goal, acceptanceContract: requiredText.length > 0 ? {revision: 'text-acceptance@1', required_text: requiredText} : null, requestId: pending.requestId});
      createRequest.current = null;
      succeed('使命已创建，可以启动了。');
    } catch (error) {
      fail(error);
    }
  };
  const handleStart = async () => {
    const requestId = startRequestID.current ?? crypto.randomUUID();
    startRequestID.current = requestId;
    setPhase('submitting');
    setMessage(null);
    try {
      await startMutation.mutateAsync({missionId: mission.missionId, requestId, collaborative: singleEmployee ? false : undefined});
      startRequestID.current = null;
      succeed('使命已启动，员工正在接手。');
    } catch (error) {
      fail(error);
    }
  };
  const handleCancel = async () => {
    const requestId = cancelRequestID.current ?? crypto.randomUUID();
    cancelRequestID.current = requestId;
    setPhase('submitting');
    setMessage(null);
    try {
      await cancelMutation.mutateAsync({missionId: mission.missionId, requestId});
      cancelRequestID.current = null;
      succeed('正在停止使命，员工会保存进度后退出。');
    } catch (error) {
      fail(error);
    }
  };

  const canCreate = mission.missionId === 'unavailable';
  const canStart = !canCreate && mission.state === 'draft';
  const canCancel = !canCreate && (mission.state === 'active' || mission.state === 'paused');
  const isError = phase === 'conflict' || phase === 'error';
  const feedback = phase === 'idle' || message === null ? null : <p className={isError ? styles.commandError : styles.commandNote} data-command-phase={phase} role={isError ? 'alert' : 'status'}>{message}</p>;

  if (canCreate) {
    return <form aria-label="创建使命" className={styles.createForm} onSubmit={handleCreate}>
      <label className={shared.formLabel}>使命标题<input className={shared.formField} data-command-field="mission-title" maxLength={200} onChange={event => setTitle(event.target.value)} placeholder="例如：上线团队版订阅计费" value={title} /></label>
      <label className={`${shared.formLabel} ${styles.wide}`}>目标<textarea className={shared.formField} data-command-field="mission-goal" maxLength={4096} onChange={event => setGoal(event.target.value)} placeholder="要达成什么、怎样算完成" rows={2} value={goal} /></label>
      <label className={`${shared.formLabel} ${styles.wide}`}>验收标准（可选，每行一条）<textarea className={shared.formField} onChange={event => setAcceptanceText(event.target.value)} rows={2} value={acceptanceText} /></label>
      <div className={styles.commandRow}>
        <button className={shared.commandButton} data-command="mission-create" disabled={isSubmitting} type="submit"><Play aria-hidden="true" size={14} />{isSubmitting ? '正在创建…' : '创建使命'}</button>
        {feedback}
      </div>
    </form>;
  }

  if (!canStart && !canCancel && feedback === null) return null;
  return <div aria-label="使命操作" className={styles.commandRow} role="group">
    {canStart ? <button className={shared.commandButton} data-command="mission-start" disabled={isSubmitting} onClick={() => void handleStart()} type="button"><Play aria-hidden="true" size={14} />{isSubmitting ? '正在启动…' : '启动使命'}</button> : null}
    {canStart ? <label className={shared.checkboxLabel}><input checked={singleEmployee} disabled={isSubmitting} onChange={event => { setSingleEmployee(event.target.checked); startRequestID.current = null; }} type="checkbox" />只派一名员工</label> : null}
    {canCancel ? <button className={styles.stopButton} data-command="mission-cancel" disabled={isSubmitting} onClick={() => void handleCancel()} type="button"><Square aria-hidden="true" size={13} />{isSubmitting ? '正在停止…' : '停止使命'}</button> : null}
    {feedback}
  </div>;
}

/* ---- KPIs ---------------------------------------------------------------------- */

const SUMMARY_GROUPS: ReadonlyArray<Readonly<{key: 'completed' | 'inProgress' | 'collaboration' | 'attention'; label: string}>> = [
  {key: 'completed', label: '已完成'},
  {key: 'inProgress', label: '进行中'},
  {key: 'collaboration', label: '协作'},
  {key: 'attention', label: '需要关注'},
];

const SUMMARY_ITEM_LIMIT = 5;

/** A human-readable digest of recent progress, grouped by what the reader needs to know. */
function SummaryPanel({summary}: Readonly<{summary: PeriodicSummaryView}>) {
  return (
    <section aria-label="定期总结" data-od-id="periodic-summary">
      <h2>定期总结</h2>
      <p>{summary.headline}</p>
      <div style={{display: 'grid', gap: 12, gridTemplateColumns: 'repeat(auto-fit, minmax(220px, 1fr))'}}>
        {SUMMARY_GROUPS.map(group => {
          const items = summary[group.key].slice(0, SUMMARY_ITEM_LIMIT);
          return (
            <div data-summary-group={group.key} key={group.key}>
              <h3>{group.label}</h3>
              {items.length === 0 ? <p>暂无</p> : <ul>{items.map((item, index) => <li key={`${item.title}-${index}`}><strong>{item.title}</strong> <span>{item.detail}</span></li>)}</ul>}
            </div>
          );
        })}
      </div>
    </section>
  );
}

function KpiStrip({overview}: Readonly<{overview: CompanyOverviewView}>) {
  const working = toNumber(overview.team.working);
  const total = toNumber(overview.team.total);
  const activeTasks = overview.tasks.filter(task => task.state === 'working').length;
  const pendingAcceptance = overview.tasks.filter(task => task.acceptance === 'candidate').length;
  const passed = overview.artifacts.filter(artifact => artifact.verdict === 'passed').length;
  const money = formatMoney(overview.resources);
  const toolLimit = toNumber(overview.resources.toolCallsLimit);
  return (
    <dl className={styles.kpis}>
      <Kpi icon={UsersRound} label="在岗员工" value={`${working}/${total}`} hint={working > 0 ? '正在工作' : '全部休眠'} live={working > 0} />
      <Kpi icon={ListChecks} label="进行中任务" value={String(activeTasks)} hint={`共 ${overview.tasks.length} 个`} />
      <Kpi icon={FileCheck2} label="成果" value={String(overview.artifacts.length)} hint={`${passed} 个已通过 · ${pendingAcceptance} 个待验收`} />
      <Kpi icon={Hand} label="待你处理" value={String(overview.attention.length)} hint={`${openObligations(overview)} 项开放责任`} alert={overview.attention.length > 0} />
      <Kpi icon={Coins} label="花费" value={money.value} hint={money.hint} />
      <Kpi icon={Wrench} label="工具调用" value={overview.resources.toolCallsUsed} hint={toolLimit > 0 ? `上限 ${overview.resources.toolCallsLimit}` : '无上限'} />
    </dl>
  );
}

function Kpi({icon: Icon, label, value, hint, live = false, alert = false}: Readonly<{icon: LucideIcon; label: string; value: string; hint: string; live?: boolean; alert?: boolean}>) {
  return <div className={styles.kpi} data-alert={alert} data-live={live}>
    <dt><Icon aria-hidden="true" size={14} />{label}</dt>
    <dd>{value}</dd>
    <span className={styles.kpiHint}>{hint}</span>
  </div>;
}

/* ---- Activity ------------------------------------------------------------------- */

function ActivityPanel({companyId, employees, events}: Readonly<{companyId: string; employees: ReadonlyMap<string, EmployeeSummary>; events: ReadonlyArray<ActivityEvent>}>) {
  return (
    <section className={styles.panel}>
      <header className={styles.panelHead}>
        <h2>实时动态</h2>
        <Link className={styles.panelLink} to={`/companies/${companyId}/activity`}>全部<ArrowRight aria-hidden="true" size={13} /></Link>
      </header>
      {events.length === 0 ? <div className={styles.panelEmpty}>使命启动后，员工的每一步工作都会出现在这里。</div> : <ol className={styles.feed}>
        {events.slice(0, 12).map(event => {
          const employee = event.actor.kind === 'employee' ? employees.get(event.actor.id) : undefined;
          const presentation = getActivityPresentation(event.kind);
          return <li className={styles.feedItem} data-tone={presentation.tone} key={event.id}>
            <time className={styles.feedTime} dateTime={event.occurredAt}>{formatTime(event.occurredAt)}</time>
            {employee === undefined ? <span aria-hidden="true" className={styles.systemMark}>{presentation.symbol}</span> : <EmployeeAvatar employee={employee} size="sm" />}
            <div className={styles.feedBody}>
              <p><strong>{employee?.displayName ?? event.actor.label}</strong>{labelActivityText(event.summary)}</p>
              <span className={styles.feedKind}>{presentation.label}</span>
            </div>
          </li>;
        })}
      </ol>}
    </section>
  );
}

/* ---- Team ----------------------------------------------------------------------- */

function TeamPanel({companyId, employees, working}: Readonly<{companyId: string; employees: ReadonlyArray<EmployeeSummary>; working: number}>) {
  return (
    <section className={styles.panel}>
      <header className={styles.panelHead}>
        <h2>团队</h2>
        <span className={styles.panelMeta}>{working} 人在工作</span>
      </header>
      {employees.length === 0 ? <div className={styles.panelEmpty}>还没有员工。</div> : <ul className={styles.team}>
        {employees.map(employee => <li data-employee-id={employee.employeeId} data-employee-state={employee.status.primary} key={employee.employeeId}>
          <Link className={styles.member} to={`/companies/${companyId}/employees`}>
            <EmployeeAvatar employee={employee} />
            <div className={styles.memberBody}>
              <div className={styles.memberTop}>
                <strong>{employee.displayName}</strong>
                <span>{labelRole(employee.role)}</span>
                <StatusBadge compact label={employeeStatusLabel(employee.status.primary)} tone={employee.status.tone} />
              </div>
              <p className={styles.memberTask}>{employeeActivityLine(employee)}</p>
              {employee.profile === null ? null : <span className={styles.modelChip}>{employee.profile}</span>}
            </div>
          </Link>
        </li>)}
      </ul>}
    </section>
  );
}

/* ---- Attention + artifacts --------------------------------------------------------- */

function AttentionPanel({companyId, items}: Readonly<{companyId: string; items: CompanyOverviewView['attention']}>) {
  return (
    <section className={styles.panel} data-alert={items.length > 0}>
      <header className={styles.panelHead}>
        <h2>待你处理</h2>
        <Link className={styles.panelLink} to={`/companies/${companyId}/decisions`}>待决事项<ArrowRight aria-hidden="true" size={13} /></Link>
      </header>
      {items.length === 0 ? <div className={styles.allClear}><CircleCheck aria-hidden="true" size={20} /><div><strong>一切正常</strong><span>没有需要你决定的事，团队在自主运转。</span></div></div> : <ul className={styles.attention}>
        {items.map(item => <li data-tone={item.tone} key={item.id}>
          <span aria-hidden="true" className={styles.attentionIcon}><Hand size={15} /></span>
          <div><strong>{item.title}</strong><p>{item.description}</p></div>
        </li>)}
      </ul>}
    </section>
  );
}

function ArtifactsPanel({companyId, employees, overview}: Readonly<{companyId: string; employees: ReadonlyMap<string, EmployeeSummary>; overview: CompanyOverviewView}>) {
  const tasks = new Map(overview.tasks.map(task => [task.taskId, task]));
  return (
    <section className={styles.panel}>
      <header className={styles.panelHead}>
        <h2>最新成果</h2>
        <Link className={styles.panelLink} to={`/companies/${companyId}/evidence`}>证据<ArrowRight aria-hidden="true" size={13} /></Link>
      </header>
      {overview.artifacts.length === 0 ? <div className={styles.panelEmpty}>员工提交的产物和验收结果会出现在这里。</div> : <ul className={styles.artifacts}>
        {overview.artifacts.slice(0, 6).map(artifact => {
          const author = employees.get(artifact.authorEmployeeId);
          const verdict = ARTIFACT_VERDICT[artifact.verdict];
          return <li data-artifact-id={artifact.artifactId} key={artifact.artifactId}>
            {author === undefined ? null : <EmployeeAvatar employee={author} size="sm" />}
            <div className={styles.artifactBody}>
              <strong>{tasks.get(artifact.taskId)?.title ?? formatEntityId(artifact.taskId)}</strong>
              <span>{author?.displayName ?? artifact.authorEmployeeId} · {formatEntityId(artifact.artifactId)}{artifact.state === 'ready' ? '' : ` · ${labelDisplayValue(artifact.state)}`}</span>
            </div>
            <StatusBadge compact label={verdict.label} tone={verdict.tone} />
          </li>;
        })}
      </ul>}
    </section>
  );
}
