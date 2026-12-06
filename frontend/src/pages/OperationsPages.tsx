// pattern: Imperative Shell

import {useMemo, useState, type ReactNode} from 'react';
import {Link} from 'react-router-dom';
import {Activity, ArrowRight, BadgeCheck, Boxes, CircleCheck, Clock3, Coins, Cpu, Database, FileCheck2, Flag, Hand, HardDrive, Info, ListChecks, MessageSquareText, Radio, Send, TriangleAlert, UsersRound, Wrench, type LucideIcon} from 'lucide-react';
import type {WorkbenchApi} from '../data/workbench-api';
import {useCollaboration, useCompanyList, useCompanyOverview, useOperations, useOperatorInstructions, useSendOperatorInstruction} from '../data/workbench-query';
import type {ArtifactSummary, AttentionItem, CollaborationItem, CompanyOverviewView, EmployeeSummary, OperatorInstructionView, TaskSummary} from '../domain/workbench';
import {formatEntityId, formatEventTime} from '../domain/activity-presentation';
import {knownText, labelDisplayValue, labelQuality, labelResourceNote, labelRole} from '../domain/display-labels';
import {StatusBadge} from '../components/status-badge/StatusBadge';
import {EmployeeAvatar} from '../components/employee-avatar/EmployeeAvatar';
import {ActivityTimeline} from '../components/activity-timeline/ActivityTimeline';
import {EmptyNote, KpiStrip, PageHeader, Panel, QueryState, Row, Tabs, TechnicalDetails, type Tone} from '../components/page-kit/PageKit';
import {percentOf, toNumber} from '../domain/workbench-metrics';
import {MissionSubpage} from './SubpagePanels';
import {ImprovementQueue} from './ImprovementQueue';
import shared from '../styles/workbench.module.css';
import styles from './OperationsPages.module.css';

type PageProps = Readonly<{api: WorkbenchApi; companyId: string}>;

function employeeMap(overview: CompanyOverviewView | undefined): ReadonlyMap<string, EmployeeSummary> {
  return new Map((overview?.employees ?? []).map(employee => [employee.employeeId, employee]));
}

function taskTitle(tasks: ReadonlyArray<TaskSummary>, taskId: string | null): string | null {
  if (taskId === null) return null;
  return tasks.find(task => task.taskId === taskId)?.title ?? formatEntityId(taskId);
}

function Person({id, employees, size = 'sm'}: Readonly<{id: string | null; employees: ReadonlyMap<string, EmployeeSummary>; size?: 'sm' | 'md'}>) {
  const employee = id === null ? undefined : employees.get(id);
  if (employee === undefined) return <span className={styles.person}><span aria-hidden="true" className={styles.companyDot} data-size={size}>团</span><span>{id ?? '全公司'}</span></span>;
  return <span className={styles.person}><EmployeeAvatar employee={employee} size={size} /><span>{employee.displayName}</span></span>;
}

function isHealthy(status: string): boolean {
  return ['ready', 'open', 'healthy', 'connected', 'configured', 'ok'].includes(status);
}

function formatBytes(value: string): string {
  const bytes = toNumber(value);
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / 1024 / 1024).toFixed(1)} MB`;
}

/* ==================================================================================== */
/* Mission                                                                                */
/* ==================================================================================== */

type MissionTab = 'overview' | 'inputs' | 'guidance' | 'deliveries' | 'improvements';

const MISSION_TABS: ReadonlyArray<Readonly<{id: MissionTab; label: string}>> = [
  {id: 'overview', label: '概览'},
  {id: 'inputs', label: '资料'},
  {id: 'guidance', label: '指导'},
  {id: 'deliveries', label: '交付'},
];

const MISSION_STATE: Readonly<Record<CompanyOverviewView['mission']['state'], Readonly<{label: string; tone: Tone}>>> = {
  draft: {label: '待启动', tone: 'neutral'},
  active: {label: '进行中', tone: 'success'},
  paused: {label: '已暂停', tone: 'warning'},
  succeeded: {label: '已完成', tone: 'success'},
  cancelled: {label: '已取消', tone: 'neutral'},
};

const MILESTONE_LABEL: Readonly<Record<'verified' | 'current' | 'upcoming' | 'blocked', string>> = {verified: '已验证', current: '进行中', upcoming: '待开始', blocked: '受阻'};

export function MissionPage({api, companyId}: PageProps) {
  const query = useCompanyOverview(api, companyId);
  const directory = useCompanyList(api);
  const company = directory.data?.find(entry => entry.id === companyId);
  const isEvolutionCompany = api.mode === 'real' && company?.state === 'active' && company.selfEvolution === true;
  const [selectedTab, setTab] = useState<MissionTab | null>(null);
  const tab = selectedTab === null || (selectedTab === 'improvements' && !isEvolutionCompany) ? (isEvolutionCompany ? 'improvements' : 'overview') : selectedTab;
  if (query.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="公司 / 使命" title="使命" /><QueryState label="正在读取使命" query={query} /></div>;

  const overview = query.data;
  const {mission} = overview;
  const configured = mission.missionId !== 'unavailable';
  const state = MISSION_STATE[mission.state];
  const milestoneTotal = toNumber(mission.milestoneTotal);
  const progress = milestoneTotal > 0
    ? {done: toNumber(mission.verifiedMilestones), total: milestoneTotal, unit: '个里程碑'}
    : {done: overview.tasks.filter(task => task.state === 'completed').length, total: overview.tasks.filter(task => task.state !== 'cancelled').length, unit: '个任务'};
  const percent = progress.total === 0 ? 0 : Math.round((progress.done / progress.total) * 100);

  return <div className={shared.viewStack}>
    <PageHeader actions={configured && tab !== 'improvements' ? <StatusBadge label={state.label} tone={state.tone} /> : undefined}
      eyebrow="公司 / 使命" title={tab === 'improvements' ? '持续改进 Polis' : '使命'} />
    {tab !== 'improvements' && <section className={styles.missionHero}>
      <div className={styles.missionHeroText}>
        <span className={styles.kicker}><Flag aria-hidden="true" size={14} />{isEvolutionCompany ? '长期使命' : '当前使命'}</span>
        <h2>{isEvolutionCompany ? '持续改进 Polis' : configured ? mission.title : '还没有使命'}</h2>
        <p>{isEvolutionCompany ? company.mandate || '接收问题与需求，修改并验证 Polis 的运行环境。' : configured ? mission.goal : '在公司总览里创建一个使命，团队会自己拆解并执行。'}</p>
        {isEvolutionCompany && configured && <p>当前任务 · {mission.title}</p>}
      </div>
      {configured ? <div className={styles.missionHeroProgress}>
        <strong>{percent}<small>%</small></strong>
        <span>{progress.done}/{progress.total} {progress.unit}</span>
        <div className={styles.progressTrack}><div style={{width: `${percent}%`}} /></div>
      </div> : null}
    </section>}
    <Tabs active={tab} onChange={setTab} tabs={isEvolutionCompany ? [{id: 'improvements', label: '改进需求'}, ...MISSION_TABS] : MISSION_TABS} />
    {tab === 'improvements' ? <ImprovementQueue api={api} companyId={companyId} />
      : tab === 'overview' ? <MissionOverview overview={overview} /> : tab === 'guidance' ? null : <MissionSubpage overview={overview} tab={tab} />}
    {configured && tab !== 'improvements' ? <InstructionPanel api={api} companyId={companyId} overview={overview} /> : null}
  </div>;
}

function MissionOverview({overview}: Readonly<{overview: CompanyOverviewView}>) {
  const {mission} = overview;
  const revision = mission.currentContractRevision;
  const sourceCheck = mission.acceptanceContract?.required_text.includes('Maintenance check recorded');
  const criteria = sourceCheck ? ['候选源码通过项目测试', '直属负责人审核提交与验证证据', '自动采纳前通过隔离试跑'] : mission.acceptanceContract?.required_text ?? [];
  const next = knownText(mission.nextMilestone);
  return <div className={styles.twoColumn}>
    <Panel meta={`${mission.verifiedMilestones}/${mission.milestoneTotal} 已验证`} title="里程碑">
      {mission.milestones.length === 0 ? <EmptyNote>{next === null ? '还没有里程碑。' : `下一步：${next}`}</EmptyNote> : <ol className={styles.stepper}>
        {mission.milestones.map((milestone, index) => <li data-state={milestone.state} key={milestone.id}>
          <span aria-hidden="true" className={styles.stepDot}>{milestone.state === 'verified' ? <CircleCheck size={14} /> : index + 1}</span>
          <div><strong>{milestone.label}</strong><span>{MILESTONE_LABEL[milestone.state]}</span></div>
        </li>)}
      </ol>}
    </Panel>
    <Panel meta={criteria.length > 0 ? `${criteria.length} 条` : undefined} title="验收标准">
      {criteria.length === 0 ? <EmptyNote>这个使命没有写明验收标准，由审查员按目标判断。</EmptyNote> : <ul className={styles.criteria}>
        {criteria.map(item => <li key={item}><BadgeCheck aria-hidden="true" size={15} /><span>{item}</span></li>)}
      </ul>}
      <div className={shared.detailRows}>
        <Row label="合同">{sourceCheck ? '源码验证与内部评审' : revision === null ? '未提交' : `第 ${revision.revision} 版 · ${labelDisplayValue(revision.state)}`}</Row>
        {next === null ? null : <Row label="下一步">{next}</Row>}
      </div>
      <TechnicalDetails>
        <Row label="使命 ID" mono>{mission.missionId}</Row>
        <Row label="来源" mono>{mission.contract}</Row>
        <Row label="合同版本 ID" mono>{revision?.revisionId ?? '—'}</Row>
        <Row label="合同摘要" mono>{revision === null ? '—' : formatEntityId(revision.digest)}</Row>
      </TechnicalDetails>
    </Panel>
  </div>;
}

const INSTRUCTION_STATE: Readonly<Record<OperatorInstructionView['state'], Readonly<{label: string; tone: Tone}>>> = {
  pending: {label: '待员工接收', tone: 'warning'},
  applied: {label: '已采纳', tone: 'success'},
  rejected: {label: '未采纳', tone: 'danger'},
};

function InstructionPanel({api, companyId, overview}: Readonly<PageProps & {overview: CompanyOverviewView}>) {
  const instructions = useOperatorInstructions(api, companyId);
  const send = useSendOperatorInstruction(api, companyId);
  const [content, setContent] = useState('');
  const [employeeId, setEmployeeId] = useState('');
  const [taskId, setTaskId] = useState('');
  const employees = employeeMap(overview);
  const active = overview.mission.state === 'active';

  async function submit(): Promise<void> {
    const trimmed = content.trim();
    if (trimmed === '') return;
    try {
      await send.mutateAsync({missionId: overview.mission.missionId, employeeId: employeeId || null, taskId: taskId || null, content: trimmed, requestId: `operator-instruction-${companyId}-${Date.now()}`});
      setContent('');
    } catch {
      // The mutation's error state is rendered below.
    }
  }

  return <Panel meta={active ? '员工会在下一轮工作中读取' : '使命进行中时可以发送'} title="给团队发指令">
    <div className={styles.composer}>
      <textarea aria-label="指令内容" className={shared.formField} disabled={!active} onChange={event => setContent(event.target.value)} placeholder="例如：先完成计费接口，定价页可以晚一点。" rows={3} value={content} />
      <div className={styles.composerBar}>
        <select aria-label="发给谁" className={shared.formField} disabled={!active} onChange={event => setEmployeeId(event.target.value)} value={employeeId}>
          <option value="">全公司</option>
          {overview.employees.map(employee => <option key={employee.employeeId} value={employee.employeeId}>{employee.displayName} · {labelRole(employee.role)}</option>)}
        </select>
        <select aria-label="关联任务" className={shared.formField} disabled={!active} onChange={event => setTaskId(event.target.value)} value={taskId}>
          <option value="">不关联任务</option>
          {overview.tasks.map(task => <option key={task.taskId} value={task.taskId}>{task.title}</option>)}
        </select>
        <button className={shared.commandButton} disabled={!active || send.isPending || content.trim() === ''} onClick={() => { void submit(); }} type="button"><Send aria-hidden="true" size={14} />{send.isPending ? '正在发送…' : '发送指令'}</button>
      </div>
      {send.isError ? <p className={shared.formError} role="alert">指令没有送达：{send.error.message}</p> : null}
    </div>
    <div className={styles.instructionHistory}>
      {instructions.isPending ? <p className={styles.muted}>正在读取历史指令…</p> : instructions.isError ? <p className={shared.formError} role="alert">历史指令读取失败：{instructions.error.message}</p> : instructions.data.length === 0 ? <p className={styles.muted}>还没有发过指令。</p> : <ol className={styles.instructionList}>
        {instructions.data.map(instruction => {
          const state = INSTRUCTION_STATE[instruction.state];
          return <li key={instruction.instructionId}>
            <div className={styles.instructionHead}>
              <span className={styles.instructionTo}>发给 <Person employees={employees} id={instruction.employeeId} /></span>
              {instruction.taskId === null ? null : <span className={styles.instructionTask}>{taskTitle(overview.tasks, instruction.taskId)}</span>}
              <time dateTime={instruction.createdAt}>{formatEventTime(instruction.createdAt)}</time>
            </div>
            <p className={styles.instructionBody}>{instruction.content}</p>
            {instruction.replies?.length ? <><StatusBadge compact label={`${instruction.replies.length} 人已回复`} tone="success" />{instruction.replies.map(reply => <p className={styles.instructionBody} key={reply}>{reply}</p>)}</> : <StatusBadge compact label={state.label} tone={state.tone} />}
          </li>;
        })}
      </ol>}
    </div>
  </Panel>;
}

/* ==================================================================================== */
/* Collaboration                                                                          */
/* ==================================================================================== */

type CollaborationFilter = 'all' | 'open' | 'done';

function obligationOpen(item: CollaborationItem): boolean {
  return item.obligationState !== null && !['fulfilled', 'declined', 'superseded'].includes(item.obligationState);
}

export function CollaborationPage({api, companyId}: PageProps) {
  const query = useCollaboration(api, companyId);
  const overview = useCompanyOverview(api, companyId);
  const [filter, setFilter] = useState<CollaborationFilter>('all');
  const employees = useMemo(() => employeeMap(overview.data), [overview.data]);
  if (query.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="公司 / 协作" title="协作收件箱" /><QueryState label="正在读取消息" query={query} /></div>;

  const items = query.data;
  const open = items.filter(obligationOpen).length;
  const visible = items.filter(item => filter === 'all' || (filter === 'open' ? obligationOpen(item) : !obligationOpen(item)));
  const tasks = overview.data?.tasks ?? [];

  return <div className={shared.viewStack}>
    <PageHeader eyebrow="公司 / 协作" meta={<><strong>{items.length}</strong> 条消息 · {open} 项待履行</>} title="协作收件箱" />
    <Tabs active={filter} onChange={setFilter} tabs={[{id: 'all', label: '全部', count: items.length}, {id: 'open', label: '待履行责任', count: open}, {id: 'done', label: '已处理', count: items.length - open}]} />
    {visible.length === 0 ? <EmptyNote>{items.length === 0 ? '员工之间还没有消息。他们开始协作后，提问、交接和承诺都会出现在这里。' : '这一类没有消息。'}</EmptyNote> : <ol className={styles.messages}>
      {visible.map(item => <li className={styles.message} data-open={obligationOpen(item)} key={item.messageId}>
        <div className={styles.messageRoute}>
          <Person employees={employees} id={item.senderEmployeeId} />
          <ArrowRight aria-hidden="true" className={styles.routeArrow} size={14} />
          <Person employees={employees} id={item.recipientEmployeeId} />
          <span className={styles.messageKind}>{labelDisplayValue(item.kind)}</span>
        </div>
        <p className={styles.messageBody}>{item.content}</p>
        <div className={styles.messageMeta}>
          <span className={styles.messageTask}><ListChecks aria-hidden="true" size={13} />{taskTitle(tasks, item.taskId)}</span>
          <StatusBadge compact label={labelDisplayValue(item.deliveryState)} tone={item.deliveryState === 'resolved' || item.deliveryState === 'applied' ? 'success' : 'info'} />
          {item.obligationState === null ? null : <StatusBadge compact label={`责任 · ${labelDisplayValue(item.obligationState)}`} tone={obligationOpen(item) ? 'warning' : 'success'} />}
          <code className={styles.messageRef} title={`${item.messageId}${item.evidenceRef === null ? '' : ` · ${item.evidenceRef}`}`}>{formatEntityId(item.messageId)}</code>
        </div>
      </li>)}
    </ol>}
  </div>;
}

/* ==================================================================================== */
/* Operations                                                                             */
/* ==================================================================================== */

export function OperationsPage({api, companyId}: PageProps) {
  const query = useOperations(api, companyId);
  if (query.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="公司 / 运行" title="运行与资源" /><QueryState label="正在读取运行状态" query={query} /></div>;

  const ops = query.data;
  const services: ReadonlyArray<Readonly<{label: string; status: string; icon: LucideIcon}>> = [
    {label: 'PostgreSQL', status: ops.postgresqlStatus, icon: Database},
    {label: '产物存储（CAS）', status: ops.casStatus, icon: HardDrive},
    {label: '事件流', status: ops.eventStreamStatus, icon: Radio},
  ];
  const healthy = services.every(service => isHealthy(service.status)) && ops.lastRuntimeError === null;
  const used = toNumber(ops.toolCallsUsed);
  const limit = toNumber(ops.toolCallsLimit);

  return <div className={shared.viewStack}>
    <PageHeader actions={<StatusBadge label={healthy ? '运行正常' : '需要关注'} tone={healthy ? 'success' : 'warning'} />} eyebrow="公司 / 运行" title="运行与资源" />
    <KpiStrip items={[
      {label: '员工会话', value: ops.workerCount, hint: '未停止的会话', icon: UsersRound, tone: toNumber(ops.workerCount) > 0 ? 'live' : undefined},
      {label: '工具调用', value: limit > 0 ? `${used}/${limit}` : String(used), hint: labelQuality(ops.toolBudgetQuality), icon: Wrench, meter: percentOf(used, limit)},
      {label: '输入 token', value: ops.inputTokens ?? '—', hint: ops.inputTokens === null ? '未上报' : '已上报', icon: Cpu},
      {label: '输出 token', value: ops.outputTokens ?? '—', hint: ops.outputTokens === null ? '未上报' : '已上报', icon: Cpu},
      {label: '已运行', value: ops.elapsedRuntime ?? '—', icon: Clock3},
    ]} />
    <div className={styles.serviceGrid}>
      {services.map(service => <div className={styles.service} data-healthy={isHealthy(service.status)} key={service.label}>
        <span className={styles.serviceIcon}><service.icon aria-hidden="true" size={18} /></span>
        <div><strong>{service.label}</strong><span>{labelDisplayValue(service.status)}</span></div>
        <span aria-hidden="true" className={styles.serviceDot} />
      </div>)}
    </div>
    {ops.lastRuntimeError === null ? <div className={styles.allClear}><CircleCheck aria-hidden="true" size={20} /><div><strong>没有运行错误</strong><span>所有服务在线，员工可以正常工作。</span></div></div> : <Panel title="最近的运行错误" tone="alert">
      <pre className={styles.errorLog}>{ops.lastRuntimeError}</pre>
    </Panel>}
  </div>;
}

/* ==================================================================================== */
/* Resources                                                                              */
/* ==================================================================================== */

function formatMoney(resources: CompanyOverviewView['resources']): string {
  if (resources.moneyAmount === null || resources.moneyQuality === 'unavailable') return '—';
  const symbol = resources.currency === 'USD' ? '$' : resources.currency === null || resources.currency === 'CNY' ? '¥' : `${resources.currency} `;
  return `${symbol}${resources.moneyAmount}`;
}

export function ResourcesPage({api, companyId}: PageProps) {
  const query = useCompanyOverview(api, companyId);
  if (query.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="公司 / 资源" title="资源" /><QueryState label="正在读取资源" query={query} /></div>;

  const overview = query.data;
  const resource = overview.resources;
  const used = toNumber(resource.toolCallsUsed);
  const limit = toNumber(resource.toolCallsLimit);
  const ranked = [...overview.employees].sort((a, b) => toNumber(b.toolBudget.used) - toNumber(a.toolBudget.used));
  const maxUsed = Math.max(1, ...ranked.map(employee => toNumber(employee.toolBudget.used)));

  return <div className={shared.viewStack}>
    <PageHeader eyebrow="公司 / 资源" meta={`截至 ${formatEventTime(resource.asOf)}`} title="资源" />
    <KpiStrip items={[
      {label: '工具调用', value: limit > 0 ? `${used}/${limit}` : String(used), hint: labelQuality(resource.toolBudgetQuality), icon: Wrench, meter: percentOf(used, limit)},
      {label: '花费', value: formatMoney(resource), hint: labelQuality(resource.moneyQuality), icon: Coins},
      {label: '员工', value: String(overview.employees.length), hint: `${overview.employees.filter(employee => employee.status.primary === 'working').length} 人在工作`, icon: UsersRound},
      {label: '成果', value: String(overview.artifacts.length), hint: `${overview.artifacts.filter(artifact => artifact.verdict === 'passed').length} 个已通过`, icon: FileCheck2},
    ]} />
    <Panel meta="按工具调用次数排序" title="员工用量">
      {ranked.length === 0 ? <EmptyNote>还没有员工。</EmptyNote> : <ul className={styles.usage}>
        {ranked.map(employee => {
          const employeeUsed = toNumber(employee.toolBudget.used);
          const employeeLimit = toNumber(employee.toolBudget.limit);
          const share = Math.round((employeeUsed / maxUsed) * 100);
          return <li key={employee.employeeId}>
            <EmployeeAvatar employee={employee} size="sm" />
            <span className={styles.usageName}>{employee.displayName}<small>{labelRole(employee.role)}</small></span>
            <div className={styles.usageBar}><div style={{width: `${share}%`}} /></div>
            <span className={styles.usageValue}>{employee.toolBudget.used === null ? '未上报' : employeeLimit > 0 ? `${employeeUsed}/${employeeLimit}` : `${employeeUsed} 次`}</span>
          </li>;
        })}
      </ul>}
      <p className={styles.footnote}><Info aria-hidden="true" size={13} />{labelResourceNote(resource.note)}</p>
    </Panel>
  </div>;
}

/* ==================================================================================== */
/* Evidence                                                                               */
/* ==================================================================================== */

const VERDICT: Readonly<Record<ArtifactSummary['verdict'], Readonly<{label: string; tone: Tone}>>> = {
  candidate: {label: '待验收', tone: 'info'},
  passed: {label: '已通过', tone: 'success'},
  failed: {label: '未通过', tone: 'danger'},
  invalidated: {label: '已作废', tone: 'neutral'},
};

const ACCEPTANCE: Readonly<Record<TaskSummary['acceptance'], Readonly<{label: string; tone: Tone}>>> = {
  not_started: {label: '未验收', tone: 'neutral'},
  candidate: {label: '待验收', tone: 'warning'},
  passed: {label: '已通过', tone: 'success'},
  failed: {label: '未通过', tone: 'danger'},
  inconclusive: {label: '无结论', tone: 'neutral'},
};

export function EvidencePage({api, companyId}: PageProps) {
  const query = useCompanyOverview(api, companyId);
  if (query.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="公司 / 证据" title="证据" /><QueryState label="正在读取成果" query={query} /></div>;

  const overview = query.data;
  const employees = employeeMap(overview);
  const artifacts = overview.artifacts;
  const passed = artifacts.filter(artifact => artifact.verdict === 'passed').length;
  const tasksPassed = overview.tasks.filter(task => task.acceptance === 'passed').length;

  return <div className={shared.viewStack}>
    <PageHeader eyebrow="公司 / 证据" meta={<><strong>{artifacts.length}</strong> 个成果 · {passed} 个已通过</>} title="证据" />
    <KpiStrip items={[
      {label: '成果', value: String(artifacts.length), icon: FileCheck2},
      {label: '已通过', value: String(passed), icon: BadgeCheck, tone: passed > 0 ? 'success' : undefined},
      {label: '待验收', value: String(artifacts.filter(artifact => artifact.verdict === 'candidate').length), icon: Hand},
      {label: '任务验收', value: `${tasksPassed}/${overview.tasks.length}`, icon: ListChecks, meter: percentOf(tasksPassed, overview.tasks.length)},
      {label: '检查点', value: String(overview.checkpoints.length), icon: Boxes},
    ]} />
    {artifacts.length === 0 ? <EmptyNote>员工提交的代码、文档和报告会出现在这里，每一个都会经过独立验收。</EmptyNote> : <ul className={styles.artifactGrid}>
      {artifacts.map(artifact => {
        const verdict = VERDICT[artifact.verdict];
        const author = employees.get(artifact.authorEmployeeId);
        return <li className={styles.artifactCard} data-artifact-id={artifact.artifactId} data-verdict={artifact.verdict} key={artifact.artifactId}>
          <div className={styles.artifactTop}>
            <FileCheck2 aria-hidden="true" className={styles.artifactIcon} size={18} />
            <StatusBadge compact label={verdict.label} tone={verdict.tone} />
          </div>
          <strong className={styles.artifactTitle}>{taskTitle(overview.tasks, artifact.taskId)}</strong>
          <div className={styles.artifactFacts}>
            <span>{formatBytes(artifact.bytes)}</span>
            {artifact.state === 'ready' ? null : <span className={styles.artifactWarn}><TriangleAlert aria-hidden="true" size={12} />{labelDisplayValue(artifact.state)}</span>}
            <code title={artifact.digest}>{formatEntityId(artifact.digest)}</code>
          </div>
          <div className={styles.artifactFoot}>
            {author === undefined ? <span>{artifact.authorEmployeeId}</span> : <span className={styles.person}><EmployeeAvatar employee={author} size="sm" />{author.displayName}</span>}
            <code>{formatEntityId(artifact.artifactId)}</code>
          </div>
        </li>;
      })}
    </ul>}
    <Panel meta={`${tasksPassed}/${overview.tasks.length} 已通过`} title="任务验收">
      {overview.tasks.length === 0 ? <EmptyNote>还没有任务。</EmptyNote> : <ul className={styles.acceptanceList}>
        {overview.tasks.map(task => {
          const acceptance = ACCEPTANCE[task.acceptance];
          const owner = employees.get(task.ownerEmployeeId);
          return <li key={task.taskId}>
            {owner === undefined ? null : <EmployeeAvatar employee={owner} size="sm" />}
            <span className={styles.acceptanceTitle}>{task.title}</span>
            <span className={styles.acceptanceCount}>{overview.artifacts.filter(artifact => artifact.taskId === task.taskId).length} 个成果</span>
            <StatusBadge compact label={acceptance.label} tone={acceptance.tone} />
          </li>;
        })}
      </ul>}
    </Panel>
  </div>;
}

/* ==================================================================================== */
/* Decisions + feedback                                                                   */
/* ==================================================================================== */

const ATTENTION_TONE: Readonly<Record<AttentionItem['tone'], Readonly<{label: string; icon: LucideIcon}>>> = {
  danger: {label: '紧急', icon: TriangleAlert},
  warning: {label: '需要决定', icon: Hand},
  info: {label: '知会', icon: Info},
};

function subjectLink(companyId: string, item: AttentionItem): string {
  const page = item.subject.kind === 'employee' ? 'employees' : item.subject.kind === 'task' ? 'tasks' : item.subject.kind === 'mission' ? 'mission' : item.subject.kind === 'artifact' ? 'evidence' : 'activity';
  return `/companies/${companyId}/${page}`;
}

function AttentionList({companyId, items}: Readonly<{companyId: string; items: ReadonlyArray<AttentionItem>}>) {
  return <ul className={styles.attentionList}>
    {items.map(item => {
      const tone = ATTENTION_TONE[item.tone];
      return <li className={styles.attentionCard} data-tone={item.tone} key={item.id}>
        <span aria-hidden="true" className={styles.attentionIcon}><tone.icon size={18} /></span>
        <div className={styles.attentionBody}>
          <div className={styles.attentionHead}><strong>{item.title}</strong><StatusBadge compact label={tone.label} tone={item.tone} /></div>
          <p>{item.description}</p>
          <div className={styles.attentionMeta}>
            <span>{item.subject.label}</span>
            {item.evidenceRefs.length > 0 ? <span>{item.evidenceRefs.length} 条证据</span> : null}
            <Link className={styles.attentionLink} to={subjectLink(companyId, item)}>查看<ArrowRight aria-hidden="true" size={13} /></Link>
          </div>
        </div>
      </li>;
    })}
  </ul>;
}

function AllClear({title, detail}: Readonly<{title: string; detail: ReactNode}>) {
  return <div className={styles.allClearLarge}><span className={styles.allClearIcon}><CircleCheck aria-hidden="true" size={26} /></span><strong>{title}</strong><span>{detail}</span></div>;
}

export function DecisionsPage({api, companyId}: PageProps) {
  const query = useCompanyOverview(api, companyId);
  if (query.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="公司 / 待决事项" title="待决事项" /><QueryState label="正在读取待决事项" query={query} /></div>;
  const items = query.data.attention;
  const urgent = items.filter(item => item.tone === 'danger').length;
  return <div className={shared.viewStack}>
    <PageHeader actions={<StatusBadge label={items.length === 0 ? '无待办' : `${items.length} 项待处理`} tone={items.length === 0 ? 'success' : urgent > 0 ? 'danger' : 'warning'} />} eyebrow="公司 / 待决事项" title="待决事项" />
    {items.length === 0 ? <AllClear detail="团队在授权范围内自主运转。遇到超出权限的事，会在这里请你决定。" title="没有需要你决定的事" /> : <AttentionList companyId={companyId} items={items} />}
  </div>;
}

export function FeedbackPage({api, companyId}: PageProps) {
  const query = useCompanyOverview(api, companyId);
  if (query.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="公司 / 反馈" title="反馈待办" /><QueryState label="正在读取反馈" query={query} /></div>;
  const overview = query.data;
  const employees = employeeMap(overview);
  return <div className={shared.viewStack} data-od-id="feedback-view">
    <PageHeader actions={<StatusBadge label={`${overview.attention.length} 项待处理`} tone={overview.attention.length > 0 ? 'warning' : 'success'} />} eyebrow="公司 / 反馈" title="反馈待办" />
    <div className={styles.twoColumn}>
      <Panel meta={`${overview.attention.length} 项`} title="需要人处理" tone={overview.attention.length > 0 ? 'alert' : undefined}>
        {overview.attention.length === 0 ? <AllClear detail="没有需要处理的反馈。" title="一切正常" /> : <AttentionList companyId={companyId} items={overview.attention} />}
      </Panel>
      <Panel actions={<Link className={styles.panelLink} to={`/companies/${companyId}/activity`}><Activity aria-hidden="true" size={13} />全部活动</Link>} title="最近信号">
        {overview.recentActivity.length === 0 ? <EmptyNote>还没有活动。</EmptyNote> : <ActivityTimeline compact employees={employees} events={overview.recentActivity.slice(0, 8)} />}
      </Panel>
    </div>
    <p className={styles.footnote}><MessageSquareText aria-hidden="true" size={13} />反馈来自当前公司的待决事项与活动；外部渠道（QQ / Webhook）在 通知 中配置。</p>
  </div>;
}

