import {useRef, useState, type FormEvent} from 'react';
import {useMutation, useQuery, useQueryClient} from '@tanstack/react-query';
import {Link, useSearchParams} from 'react-router-dom';
import {ChevronDown, Plus, RotateCcw} from 'lucide-react';
import {EmptyNote, ErrorState, Panel, QueryState, Row, Switch} from '../components/page-kit/PageKit';
import type {WorkbenchApi} from '../data/workbench-api';
import type {AutoDispatchPolicy, EvolutionState, MaintenanceCase, MaintenanceQueue} from '../domain/maintenance';
import {StatusBadge, type StatusBadgeProps} from '../components/status-badge/StatusBadge';
import {formatEventTime} from '../domain/activity-presentation';
import {isDesktopHost, maintenanceVersionAvailable, runMaintenanceVersion, type MaintenanceVersionAction} from '../lib/desktop-bridge';
import shared from '../styles/workbench.module.css';
import styles from './ImprovementQueue.module.css';

type PageProps = Readonly<{api: WorkbenchApi; companyId: string}>;

function queueKey({api, companyId}: PageProps) {
  return ['workbench', api.mode, 'maintenance', companyId] as const;
}

function caseStatus(item: MaintenanceCase): StatusBadgeProps {
  if (item.trialStatus === 'testing') return {label: '隔离试跑中', tone: 'info'};
  if (item.trialStatus === 'promoted') return {label: '已采纳', tone: 'success'};
  if (item.trialStatus === 'failed') return {label: '试跑失败', tone: 'danger'};
  switch (item.status) {
    case 'candidate': return {label: item.managerName || item.isEvolution ? '等待内部审核' : '待审查', tone: 'info'};
    case 'verification_failed': return {label: '验证未通过', tone: 'warning'};
    case 'approved': return {label: item.isEvolution ? '等待试跑' : '已批准试用', tone: 'info'};
    case 'rejected': return {label: '已拒绝', tone: 'neutral'};
    case 'no_change': return {label: '本轮无改动', tone: 'neutral'};
    case 'failed': return {label: '本轮失败', tone: 'danger'};
    case 'queued':
      if (item.missionState === 'cancelled') return {label: '已取消', tone: 'neutral'};
      if (item.missionState === 'paused') return {label: '已暂停', tone: 'neutral'};
      if (item.taskState === 'blocked') return {label: '任务受阻', tone: 'warning'};
      if (item.missionState === 'active') return {label: '改进中', tone: 'info'};
      return {label: '待派发', tone: 'neutral'};
  }
}

// trialReason is "code" or "code: detail"; show the Chinese text plus the detail.
function trialReasonText(value: string): string | undefined {
  const index = value.indexOf(': ');
  const code = index < 0 ? value : value.slice(0, index);
  const text = evolutionReasons[code];
  if (!text) return undefined;
  return index < 0 ? text : `${text}（${value.slice(index + 2)}）`;
}

function DailyResults({cases, select}: {cases: readonly MaintenanceCase[]; select: (id: string) => void}) {
  const day = new Date().toDateString();
  const results = cases.filter(item => item.updatedAt && new Date(item.updatedAt).toDateString() === day &&
    (item.trialStatus === 'promoted' || item.trialStatus === 'failed' || item.status === 'failed' || item.status === 'no_change'));
  if (!results.length) return null;
  const adopted = results.filter(item => item.trialStatus === 'promoted').length;
  const failed = results.filter(item => item.trialStatus === 'failed' || item.status === 'failed').length;
  function entry(item: MaintenanceCase) {
    const paragraphs = (item.inspectionSummary ?? '').split(/\n\s*\n/);
    const note = /^(批准|接收)/.test(paragraphs[0]) && paragraphs.length > 1 ? paragraphs[1] : paragraphs[0];
    const reason = trialReasonText(item.trialReason || note);
    return <article key={item.id}>
      <button type="button" className={styles.subject} onClick={() => select(item.id)}>{item.title} · {caseStatus(item).label} · {item.evidence.candidateCommit.slice(0,8)}</button>
      <p className={styles.description}>{item.trialStatus==='failed' ? reason || '隔离试跑失败' : evolutionReasons[note] || note || reason}</p>
    </article>;
  }
  return <Panel title="今日改进" meta={`已采纳 ${adopted} 项 · 失败 ${failed} 项`}>
    {results.slice(0,2).map(entry)}
    {results.length > 2 && <details><summary>查看其余 {results.length-2} 项</summary>{results.slice(2).map(entry)}</details>}
  </Panel>;
}

export function EvolutionProgress({api, companyId}: PageProps) {
  const queue = useQuery({queryKey: queueKey({api, companyId}), queryFn: () => api.listMaintenanceCases({companyId}), refetchInterval: 15_000});
  const items = queue.data?.cases.slice(0, 3) ?? [];
  return <Panel title="近期工作摘要" actions={<Link to={`/companies/${companyId}/mission`}>查看改进记录</Link>}>
    {queue.isPending && <p>正在读取进展…</p>}
    {queue.isError && <p>暂时无法读取进展</p>}
    {items.map(item => <article key={item.id}>
      <strong>{item.title} · {caseStatus(item).label}</strong>
      {item.managerName && <span> · 负责人 {item.managerName}</span>}
      {item.evidence.candidateCommit && <code> · {item.evidence.candidateCommit.slice(0,8)}</code>}
      <p className={styles.description}>{item.inspectionSummary || item.description.split('\n')[0]}</p>
      {item.trialReason && <p>{trialReasonText(item.trialReason) ?? item.trialReason}</p>}
    </article>)}
    {queue.data?.evolution?.nextAttemptAt && <p>下次检查 · {formatEventTime(queue.data.evolution.nextAttemptAt)}</p>}
  </Panel>;
}

export function ImprovementQueue({api, companyId}: PageProps) {
  const client = useQueryClient();
  const [params, setParams] = useSearchParams();
  const [creating, setCreating] = useState(false);
  const [showAll, setShowAll] = useState(false);
  const queue = useQuery({
    queryKey: queueKey({api, companyId}),
    queryFn: () => api.listMaintenanceCases({companyId}),
    refetchInterval: query => query.state.data?.evolution?.enabled ? 5_000 : 15_000,
    retry: false,
  });
  const selectedId = params.get('case') || undefined;
  const selected = queue.data?.cases.find(item => item.id === selectedId);
  const detail = useQuery({
    queryKey: [...queueKey({api, companyId}), selectedId],
    queryFn: () => api.getMaintenanceCase({companyId, caseId: selectedId!}),
    enabled: selectedId !== undefined && !creating,
    refetchInterval: query => {
      const item = query.state.data;
      if (!selected || !item) return false;
      // Poll the small queue. Reload a large patch only when its record or linked task changes.
      return item.updatedAt !== selected.updatedAt || item.status !== selected.status ||
        item.trialStatus !== selected.trialStatus || item.missionState !== selected.missionState ||
        item.taskState !== selected.taskState || item.evidence.candidateCommit !== selected.evidence.candidateCommit ? 1_500 : false;
    },
    retry: false,
  });

  function select(id?: string) {
    setCreating(false);
    setParams(id ? {case: id} : {});
  }

  function created(item: MaintenanceCase) {
    client.setQueryData([...queueKey({api, companyId}), item.id], item);
    void client.invalidateQueries({queryKey: queueKey({api, companyId}), exact: true});
    select(item.id);
  }

  if (queue.data === undefined) return <QueryState label="正在读取改进记录" query={queue} />;
  const {cases, configured, evolution} = queue.data;
  const visible = showAll ? cases : cases.filter((item, index) => index < 5 || item.id === selectedId);
  return <div className={shared.viewStack}>
    {queue.isError && <ErrorState message={queue.error.message} title="改进记录更新失败" />}
    <DailyResults cases={cases} select={select} />
    {queue.data.groupRuntime && <span className={shared.formHint}>集团自动升级 · 正在运行 {queue.data.groupRuntime.slice(0,8)}</span>}
    {queue.data.githubStatus && <span className={shared.formHint}>GitHub · {queue.data.githubStatus}</span>}
    {evolution && <EvolutionPanel api={api} companyId={companyId} queue={queue.data} state={evolution} select={select} />}
    {creating && <RequestForm api={api} companyId={companyId} onCreated={created} onCancel={() => setCreating(false)} />}
    <Panel title="改进记录" actions={!creating && <button className={shared.textButton} onClick={() => setCreating(true)} type="button"><Plus size={15} />新建需求</button>}>
      {cases.length === 0 && <EmptyNote>公司开始工作后，每轮结果会显示在这里。</EmptyNote>}
      <ul className={styles.cases}>
        {visible.map(item => {
          const expanded = !creating && item.id === selectedId;
          return <li key={item.id}>
            <button type="button" aria-expanded={expanded} className={styles.caseButton} onClick={() => select(expanded ? undefined : item.id)}>
              <strong>{item.title}{item.category === 'evolution' && item.updatedAt && <time dateTime={item.updatedAt}>{formatEventTime(item.updatedAt)}</time>}</strong>
              <StatusBadge compact {...caseStatus(item)} />
              <ChevronDown aria-hidden="true" size={16} />
            </button>
            {expanded && (detail.data === undefined ? <QueryState label="正在读取详情" query={detail} />
              : <CasePanel api={api} companyId={companyId} item={detail.data} auto={evolution?.enabled ?? false} configured={configured} readError={detail.error} />)}
          </li>;
        })}
      </ul>
      {cases.length > 5 && <button type="button" className={shared.textButton} onClick={() => setShowAll(!showAll)}>{showAll ? '收起记录' : `查看全部 ${cases.length} 条`}</button>}
    </Panel>
    {!evolution?.enabled && <details className={styles.advanced}>
      <summary>{queue.data.autoDispatch.enabled ? '每日派工已开启' : '更多设置'}</summary>
      <DispatchPolicy api={api} companyId={companyId} queue={queue.data} select={select} />
    </details>}
  </div>;
}

const evolutionReasons: Readonly<Record<string, string>> = {
  no_change: '本轮暂无可采纳的改进',
  promoted: '改进已采纳',
  worker_blocked: '员工任务受阻',
  review_repeated: '负责人连续两次退回同一补丁，本轮已结束',
  manager_unavailable: '请在公司与团队中为参与员工设置直属负责人',
  employee_unavailable: '请在公司与团队中选择参与执行的员工',
  dispatch_failed: '员工启动失败',
  dispatch_timeout: '员工启动超时',
  occupied: '等待当前使命完成',
  trial_failed: '候选版本隔离试跑失败',
  trial_setup_unavailable: '试跑环境暂不可用，请检查 Docker',
  trial_build_failed: '候选版本编译失败',
  trial_migration_failed: '试跑数据库升级失败',
  trial_health_failed: '候选版本启动检查失败',
  trial_timeout: '隔离试跑超时',
  trial_workload_failed: '候选版本未通过业务场景测试',
  trial_approval_failed: '候选版本审核记录不匹配',
  trial_source_failed: '试跑源码准备失败',
  trial_scope_failed: '改动超出自动试跑范围（desktop/、scripts/ 等需要新安装包），本轮已结束',
  trial_cleanup_failed: '试跑环境清理失败',
  trial_database_failed: '试跑数据库启动失败',
  trial_proxy_failed: '试跑连接失败',
  insufficient_regression_evidence: '回归用例需要证明同一问题在旧版出现、在新版解决',
  insufficient_verification_coverage: '需要补充改动包的测试',
  ineligible_change: '改动超出自动试跑范围，或缺少实质源码变更',
  paused: '已暂停',
  stale_base: '源码基线已更新',
  evidence_mismatch: '候选版本与验证记录不一致',
  provider_unavailable: '请检查模型连接',
  verifier_unavailable: '请检查 Docker 验证环境',
  repository_unavailable: '请检查已登记的 Polis 源码',
};

function EvolutionPanel({api, companyId, queue, state, select}: PageProps & Readonly<{
  queue: MaintenanceQueue; state: EvolutionState; select: (id: string) => void;
}>) {
  const client = useQueryClient();
  const key = queueKey({api, companyId});
  const save = useMutation({
    mutationFn: (enabled: boolean) => api.setMaintenanceEvolution({companyId, enabled, requestId: crypto.randomUUID()}),
    onSuccess: evolution => {
      client.setQueryData<MaintenanceQueue>(key, old => old && {...old, evolution,
        autoDispatch: evolution.enabled ? {...old.autoDispatch, enabled: false} : old.autoDispatch});
    },
    onSettled: () => { void client.invalidateQueries({queryKey: key, exact: true}); },
  });
  const current = queue.cases.find(item => item.id === state.pendingCaseId)
    ?? queue.cases.find(item => item.isEvolution && item.missionState === 'active' && ['queued', 'candidate', 'verification_failed'].includes(item.status));
  const trialDeferred = current?.status === 'approved' && !current.trialStatus && Boolean(current.trialReason) && current.trialReason !== 'paused';
  const retry = state.enabled && (!current || trialDeferred) && state.failures > 0 && Boolean(state.latestReason);
  const reason = state.latestReason && evolutionReasons[state.latestReason];
  const status: StatusBadgeProps = !state.enabled ? {label: state.latestReason === 'paused' ? '已暂停后续轮次' : '待开启', tone: 'neutral'}
    : retry ? {label: '等待重试', tone: 'warning'}
    : current ? caseStatus(current)
    : state.nextAttemptAt ? {label: '等待下一轮', tone: 'info'}
    : {label: '正在选题', tone: 'info'};
  return <Panel>
    <Switch label="全自动自进化" checked={state.enabled} onChange={enabled => save.mutate(enabled)}
      disabled={save.isPending || (!queue.configured && !state.enabled)}
      hint="团队持续调用模型，自主选题、修改 Go 后端、审核和隔离试跑。通过后用新版源码继续下一轮。启用集团自动升级后，空闲时会切换集团后端。" />
    {!queue.configured && <p className={shared.formHint} role="status">{queue.readiness || '请先配置源码和验证环境。'}</p>}
    {save.isPending && <p className={shared.formHint} role="status">正在更新运行状态…</p>}
    {save.isError && <ErrorState title="更新自进化设置失败" message={save.error.message} />}
    <div className={styles.progress} aria-live="polite">
      <StatusBadge compact {...status} />
      {state.enabled && (retry ? <span>{reason || '本轮暂时受阻'}</span>
        : current ? <button className={styles.subject} onClick={() => select(current.id)} type="button">{current.title}</button>
        : reason && <span>{reason}</span>)}
      {state.enabled && (!current || retry) && state.nextAttemptAt && <span className={shared.formHint}>{retry ? '自动重试' : '下一轮'} · {formatEventTime(state.nextAttemptAt)}</span>}
      {retry && <button className={shared.textButton} disabled={save.isPending} type="button" onClick={() => save.mutate(true)}><RotateCcw size={14} />立即重试</button>}
      {state.baseCaseId && state.baseCommit && <button className={styles.subject} type="button" onClick={() => select(state.baseCaseId!)}>当前改进版本 · {state.baseCommit.slice(0, 8)}</button>}
      {(save.isError || state.latestReason === 'manager_unavailable' || state.latestReason === 'employee_unavailable') &&
        <Link className={shared.textButton} to={`/companies/${encodeURIComponent(companyId)}/settings`}>公司与团队</Link>}
    </div>
  </Panel>;
}

function DispatchPolicy({api, companyId, queue, select}: PageProps & Readonly<{queue: MaintenanceQueue; select: (id: string) => void}>) {
  const client = useQueryClient();
  const policy = queue.autoDispatch;
  const save = useMutation({
    mutationFn: (enabled: boolean) => api.setMaintenanceAutoDispatch({companyId, enabled, requestId: crypto.randomUUID()}),
    onSuccess: (next: AutoDispatchPolicy) => client.setQueryData<MaintenanceQueue>(queueKey({api, companyId}), current => current && {...current, autoDispatch: next}),
    onSettled: () => { void client.invalidateQueries({queryKey: queueKey({api, companyId}), exact: true}); },
  });
  return <Panel>
    <Switch label="每日派工" checked={policy.enabled} onChange={enabled => save.mutate(enabled)} disabled={api.mode !== 'real' || save.isPending || (!queue.configured && !policy.enabled)}
      hint="使命空闲时接手新需求或已出现至少两次的同类故障。每项需求最多自动派发一次，每个 UTC 日最多派发一项。" />
    {policy.latestState && <div className={styles.dispatchState}>
      <span>最近一次派工 · {dispatchDescription(policy.latestState, policy.latestMessage)}{policy.latestAttemptAt && ` · ${formatEventTime(policy.latestAttemptAt)}`}</span>
      {policy.latestCaseId && <button className={shared.textButton} type="button" onClick={() => select(policy.latestCaseId!)}>查看工单</button>}
    </div>}
    {save.isError && <ErrorState title="保存自动派工设置失败" message={save.error.message} />}
  </Panel>;
}

function dispatchDescription(state: string, reason?: string): string {
  const labels: Readonly<Record<string, string>> = {claimed: '准备派工', started: '已派工', failed: '派工失败', deferred: '已延后'};
  const reasons: Readonly<Record<string, string>> = {
    worker_already_started: '员工已在运行', occupied: '当前使命占用派工名额',
    provider_unavailable: '请检查模型连接后手动重试', verifier_unavailable: '请检查验证环境后手动重试',
    repository_unavailable: '请检查维护仓库后手动重试', employee_unavailable: '请检查参与员工后手动重试',
    dispatch_timeout: '派工超时，可手动重试', dispatch_failed: '请查看运行记录后手动重试',
  };
  const label = labels[state] ?? state;
  return reason && reason !== state ? `${label} · ${reasons[reason] ?? reason}` : label;
}

function RequestForm({api, companyId, onCreated, onCancel}: PageProps & Readonly<{onCreated: (item: MaintenanceCase) => void; onCancel: () => void}>) {
  const [title, setTitle] = useState('');
  const [description, setDescription] = useState('');
  const lastRequest = useRef<{body: string; id: string} | null>(null);
  const create = useMutation({
    mutationFn: (requestId: string) => api.createMaintenanceCase({companyId, title: title.trim(), description: description.trim(), requestId}),
    onSuccess: onCreated,
  });
  const encoder = new TextEncoder();
  const lengthError = encoder.encode(title.trim()).length > 200 ? '标题最多 200 字节' :
    encoder.encode(description.trim()).length > 4096 ? '说明最多 4096 字节' : '';

  function submit(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    if (!title.trim() || !description.trim() || lengthError || create.isPending) return;
    const body = JSON.stringify([title.trim(), description.trim()]);
    if (lastRequest.current?.body !== body) lastRequest.current = {body, id: crypto.randomUUID()};
    create.mutate(lastRequest.current.id);
  }

  return <Panel title="新建改进需求"><form className={shared.formStack} onSubmit={submit}>
    <label className={shared.formLabel}>标题<input className={shared.formField} value={title} onChange={event => setTitle(event.target.value)} required disabled={create.isPending} /></label>
    <label className={shared.formLabel}>问题与预期结果<textarea className={shared.formField} rows={5} value={description} onChange={event => setDescription(event.target.value)} required disabled={create.isPending} /></label>
    {lengthError && <p role="alert" className={shared.formError}>{lengthError}</p>}
    {create.isError && <ErrorState message={create.error.message} title="提交失败" />}
    <div className={styles.actions}>
      <button className={shared.commandButton} disabled={!title.trim() || !description.trim() || Boolean(lengthError) || create.isPending} type="submit">{create.isPending ? '正在提交…' : '提交需求'}</button>
      <button className={shared.textButton} type="button" disabled={create.isPending} onClick={onCancel}>取消</button>
    </div>
  </form></Panel>;
}

function CasePanel({api, companyId, item, auto, configured, readError}: PageProps & Readonly<{item: MaintenanceCase; auto: boolean; configured: boolean; readError: Error | null}>) {
  const client = useQueryClient();
  const key = queueKey({api, companyId});
  const [reviewedCommit, setReviewedCommit] = useState('');
  const action = useMutation({
    mutationFn: (operation: {type: 'start'} | {type: 'approve' | 'reject'; commit: string}) => {
      const scope = {companyId, caseId: item.id, requestId: crypto.randomUUID()};
      if (operation.type === 'start') return api.startMaintenance(scope);
      const request = {...scope, candidateCommit: operation.commit};
      return operation.type === 'approve' ? api.approveMaintenance(request) : api.rejectMaintenance(request);
    },
    onSuccess: updated => { client.setQueryData([...key, updated.id], updated); },
    onSettled: () => {
      void Promise.all([
        client.invalidateQueries({queryKey: key}),
        client.invalidateQueries({queryKey: ['workbench', api.mode, 'company-overview', companyId]}),
      ]);
    },
  });
  const {evidence} = item;
  const needsWork = item.status === 'queued' || item.status === 'verification_failed';
  const canResume = item.missionState === 'active' && ['', 'ready', 'blocked'].includes(item.taskState);
  const canStart = !item.isEvolution && needsWork && ((!auto && !item.missionId) || item.missionState === 'draft' || canResume);
  const canApprove = !item.isEvolution && !item.managerName && item.status === 'candidate' && evidence.passed && /^[a-f\d]{40}$|^[a-f\d]{64}$/.test(evidence.candidateCommit);
  const manualVersion = item.status === 'approved' && (!item.isEvolution || item.trialStatus === 'promoted');
  return <div className={styles.caseDetail}>
    <p className={styles.description}>{item.inspectionSummary || item.description}</p>
    {auto && !item.missionId && needsWork && <p className={shared.formHint}>等待自动派工。</p>}
    {item.managerName && <Row label="直属负责人">{item.managerName}</Row>}
    {item.category !== 'request' && item.category !== 'evolution' && <Row label="故障类别">{item.category} · {item.occurrences} 次</Row>}
    {item.missionState === 'active' && <Link className={styles.subject} to={`/companies/${encodeURIComponent(companyId)}/tasks`}>查看运行任务</Link>}
    {(item.missionId || evidence.baseCommit || item.autoAttemptStatus) && <details className={styles.evidence}>
      <summary>任务与版本</summary>
      {item.autoAttemptStatus && <Row label="自动派工">{dispatchDescription(item.autoAttemptStatus, item.autoAttemptReason)}{item.autoAttemptAt && ` · ${formatEventTime(item.autoAttemptAt)}`}</Row>}
      {item.missionId && <Row label="维修使命" mono>{item.missionId}</Row>}
      {evidence.baseCommit && <Row label="基线提交" mono>{evidence.baseCommit}</Row>}
      {evidence.candidateCommit && <Row label="候选提交" mono>{evidence.candidateCommit}</Row>}
    </details>}
    {evidence.diff && <details className={styles.evidence}><summary>源码补丁</summary><pre>{evidence.diff}</pre></details>}
    {evidence.testEvidence && <details className={styles.evidence}><summary>验证记录 · {evidence.passed ? '通过' : '未通过'}</summary><pre>{verificationReport(evidence.testEvidence)}</pre></details>}
    {item.trialReason && (trialReasonText(item.trialReason) ? <Row label="试跑结果">{trialReasonText(item.trialReason)}</Row>
      : <details className={styles.evidence}><summary>试跑记录</summary><pre className={styles.result}>{item.trialReason}</pre></details>)}
    {readError && <ErrorState message={readError.message} title="工单更新失败" />}
    {action.isError && <ErrorState message={action.error.message} title="操作失败" />}
    {(canStart || canApprove || manualVersion) && <details className={styles.evidence}>
      <summary>手动操作</summary>
      {canApprove && <label className={styles.review}>
        <input type="checkbox" checked={reviewedCommit === evidence.candidateCommit} onChange={event => setReviewedCommit(event.target.checked ? evidence.candidateCommit : '')} />
        我已审阅补丁和验证记录，确认提交 {evidence.candidateCommit.slice(0, 12)}
      </label>}
      <div className={styles.actions}>
        {canStart && <button className={shared.commandButton} disabled={!configured || action.isPending || !!readError} onClick={() => action.mutate({type: 'start'})} type="button">{action.isPending ? '正在派发…' : canResume ? '继续维修' : '启动维修使命'}</button>}
        {canApprove && <>
          <button className={shared.commandButton} disabled={action.isPending || !!readError || reviewedCommit !== evidence.candidateCommit} onClick={() => action.mutate({type: 'approve', commit: reviewedCommit})} type="button">批准此提交试用</button>
          <button className={shared.textButton} disabled={action.isPending || !!readError || reviewedCommit !== evidence.candidateCommit} onClick={() => action.mutate({type: 'reject', commit: reviewedCommit})} type="button">拒绝此提交</button>
        </>}
      </div>
      {manualVersion && <ApprovedVersion item={item} />}
    </details>}
  </div>;
}

function verificationReport(report: string): string {
  try {
    const data: unknown = JSON.parse(report);
    if (typeof data !== 'object' || data === null || !('baseline' in data) || !('candidate' in data)) return report;
    const lines: string[] = [];
    if ('command' in data && Array.isArray(data.command) && data.command.every(part => typeof part === 'string')) lines.push(data.command.join(' '));
    if ('image' in data && typeof data.image === 'string' && data.image) lines.push(`镜像 ${data.image}`);
    if ('baselineTree' in data && typeof data.baselineTree === 'string' && data.baselineTree) lines.push(`回归基线树 ${data.baselineTree}`);
    if ('regressionTests' in data && Array.isArray(data.regressionTests) && data.regressionTests.every(path => typeof path === 'string')) lines.push(`回归用例\n${data.regressionTests.join('\n')}`);
    for (const [label, run] of [['基线', data.baseline], ['候选', data.candidate]] as const) {
      if (typeof run !== 'object' || run === null || !('output' in run) || typeof run.output !== 'string' || !('outcome' in run) || typeof run.outcome !== 'string') return report;
      const exitCode = 'exitCode' in run && typeof run.exitCode === 'number' ? ` · 退出码 ${run.exitCode}` : '';
      lines.push(`${label} · ${run.outcome || '待执行'}${exitCode}\n${run.output}`);
    }
    if ('error' in data && typeof data.error === 'string') lines.push(data.error);
    return lines.join('\n\n');
  } catch {
    return report;
  }
}

function ApprovedVersion({item}: Readonly<{item: MaintenanceCase}>) {
  const desktop = isDesktopHost();
  const available = useQuery({queryKey: ['maintenance-version-available'], queryFn: maintenanceVersionAvailable, enabled: desktop, retry: false});
  const version = useMutation({mutationFn: (action: MaintenanceVersionAction) => runMaintenanceVersion(item.companyId, item.id, action)});
  return <section className={styles.version}>
    <h3>试用候选版本</h3>
    {available.data === true ? <>
      <p className={shared.formHint}>试跑会使用独立数据库。选择后端后，重新打开独立试用环境即可生效。</p>
      <div className={styles.actions}>
        <button className={shared.commandButton} disabled={version.isPending} onClick={() => version.mutate('trial')} type="button">隔离试跑</button>
        <button className={shared.textButton} disabled={version.isPending} onClick={() => version.mutate('activate')} type="button">选为试用环境后端</button>
        <button className={shared.textButton} disabled={version.isPending} onClick={() => version.mutate('revert')} type="button">恢复试用环境原版</button>
      </div>
      {version.isPending && <p role="status" className={shared.formHint}>正在执行版本操作…</p>}
      {version.isSuccess && <pre className={styles.result} role="status">{version.data || '操作完成'}</pre>}
      {version.isError && <ErrorState title="版本操作失败" message={String(version.error instanceof Error ? version.error.message : version.error)} />}
    </> : desktop && available.isPending ? <p className={shared.formHint}>正在检查试用环境…</p> :
      <p className={shared.formHint}>在已连接本工作台的 Windows 桌面应用中试跑候选版本。桌面试用需要与安装版本匹配的本地 Polis 源码快照。</p>}
  </section>;
}
