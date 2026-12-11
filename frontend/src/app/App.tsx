// pattern: Imperative Shell

import {useEffect, useMemo, useState} from 'react';
import {QueryClient, QueryClientProvider} from '@tanstack/react-query';
import {BrowserRouter, Navigate, Route, Routes, useLocation, useMatch, useNavigate} from 'react-router-dom';
import {useActivityStream, useCompanyOverview} from '../data/workbench-query';
import {AppShell} from '../components/workbench-shell/AppShell';
import {FixtureWorkbenchApi, FIXTURE_COMPANY_ID} from '../data/fixture-workbench-api';
import {RealWorkbenchApi} from '../data/real-workbench-api';
import type {ActivityStreamStatus, WorkbenchApi} from '../data/workbench-api';
import type {EmployeeDraft, Freshness} from '../domain/workbench';
import {labelErrorMessage} from '../domain/display-labels';
import {evolutionRoster} from '../domain/maintenance';
import {getDesktopRuntime, isDesktopHost, listenForDesktopEvent, openDesktopLogs, quitDesktop, requestQuit, restartLocalServices, setLastCompany, type DesktopRuntimeSnapshot} from '../lib/desktop-bridge';
import {startFrontendOverrideCheck} from '../lib/frontend-override';
import {readLaunchSession, type LaunchSession} from '../lib/frontend-launch';
import {ActivityPage} from '../pages/ActivityPage';
import {CompanyOverviewPage} from '../pages/CompanyOverviewPage';
import {CompanyPurposeField} from '../components/company-purpose-field/CompanyPurposeField';
import {SettingsPage} from '../pages/SettingsPage';
import {CollaborationPage, DecisionsPage, EvidencePage, FeedbackPage, MissionPage, OperationsPage, ResourcesPage} from '../pages/OperationsPages';
import {EmployeesPage, OrgChartPage, TaskPage} from '../pages/TeamPages';
import {NotificationSettingsPage} from '../pages/NotificationSettingsPage';
import {GroupOverviewPage, GroupResourcesPage, GroupSettingsPage, NewCompanyPage} from '../pages/GroupPages';
import {DemoApp} from '../demo/DemoApp';
import {enterDemo, isDemoRequested} from '../demo/demo-entry';
import styles from './app.module.css';

const queryClient = new QueryClient();
const browserApi: WorkbenchApi = import.meta.env.VITE_WORKBENCH_MODE === 'fixture'
  ? new FixtureWorkbenchApi()
  : new RealWorkbenchApi(import.meta.env.VITE_WORKBENCH_API_BASE_URL ?? '/api/workbench', import.meta.env.VITE_WORKBENCH_LIVE_UPDATES !== 'deferred');

function NotAvailablePage() {
  return <div className={styles.notAvailable}><div className={styles.notAvailableCode}>404</div><h1>页面未找到</h1><p>请从当前公司工作台导航返回已接入的页面。</p></div>;
}

export function App() {
  const [launch] = useState<LaunchSession | null>(() => (isDesktopHost() ? null : readLaunchSession()));
  if (isDemoRequested()) return <DemoApp />;
  if (isDesktopHost()) return <DesktopRuntimeGate />;
  if (launch !== null) return <BackendOriginRuntime session={launch} />;
  const companyId = browserApi.mode === 'real' ? import.meta.env.VITE_WORKBENCH_COMPANY_ID ?? null : FIXTURE_COMPANY_ID;
  return (
    <QueryClientProvider client={queryClient}>
      <BrowserRouter>
        {companyId === null ? <RealModeSetupPage /> : <WorkbenchRuntime api={browserApi} companyId={companyId} />}
      </BrowserRouter>
    </QueryClientProvider>
  );
}

function WorkbenchRuntime({api, companyId: initialCompanyId}: Readonly<{api: WorkbenchApi; companyId: string}>) {
  const matchedCompany = useMatch("/companies/:companyId/*");
  const location = useLocation();
  const [lastCompany, setCurrentCompany] = useState(initialCompanyId);
  const routeCompany = matchedCompany?.params.companyId;
  const companyId = routeCompany ?? lastCompany;
  const overviewQuery = useCompanyOverview(api, companyId);
  const verifiedCompany = overviewQuery.data?.company.companyId;
  useEffect(() => {
    if (!routeCompany || routeCompany !== verifiedCompany || routeCompany === lastCompany) return;
    setCurrentCompany(routeCompany);
    if (isDesktopHost() && api.mode === 'real') void setLastCompany(routeCompany).catch(() => undefined);
  }, [api.mode, routeCompany, lastCompany, verifiedCompany]);
  const meta = overviewQuery.data?.meta ?? null;
  const streamStatus = useActivityStream(api, companyId, meta?.snapshotCursor ?? null);
  const companyName = overviewQuery.data?.company.name ?? '当前公司';
  const freshness: Freshness = meta?.freshness ?? (overviewQuery.isError ? 'stale' : 'unknown');
  const shellFreshness = freshnessFromStream(freshness, streamStatus);
  const dataMode = meta?.dataMode ?? api.mode;
  return (
    <AppShell attentionCount={overviewQuery.data?.attention.length ?? 0} companyId={companyId} companyName={companyName} dataMode={dataMode} freshness={shellFreshness} observedAt={meta?.observedAt ?? null} recoveryState={meta?.recoveryState ?? 'unknown'} streamStatus={streamStatus}>
      <Routes>
        <Route element={<Navigate replace to={`/companies/${companyId}/overview`} />} path="/" />
        <Route element={<CompanyOverviewPage api={api} companyId={companyId} />} path="/companies/:companyId/overview" />
        <Route element={<ActivityPage api={api} companyId={companyId} snapshotCursor={meta?.snapshotCursor ?? null} streamStatus={streamStatus} />} path="/companies/:companyId/activity" />
        <Route element={<CollaborationPage api={api} companyId={companyId} />} path="/companies/:companyId/collaboration" />
        <Route element={<OperationsPage api={api} companyId={companyId} />} path="/companies/:companyId/operations" />
        <Route element={<Navigate replace to={{pathname: `/companies/${encodeURIComponent(companyId)}/mission`, search: location.search}} />} path="/companies/:companyId/maintenance" />
        <Route element={<MissionPage key={companyId} api={api} companyId={companyId} />} path="/companies/:companyId/mission" />
        <Route element={<TaskPage api={api} companyId={companyId} />} path="/companies/:companyId/tasks" />
        <Route element={<EmployeesPage api={api} companyId={companyId} />} path="/companies/:companyId/employees" />
        <Route element={<OrgChartPage api={api} companyId={companyId} />} path="/companies/:companyId/org-chart" />
        <Route element={<ResourcesPage api={api} companyId={companyId} />} path="/companies/:companyId/resources" />
        <Route element={<EvidencePage api={api} companyId={companyId} />} path="/companies/:companyId/evidence" />
        <Route element={<DecisionsPage api={api} companyId={companyId} />} path="/companies/:companyId/decisions" />
        <Route element={<FeedbackPage api={api} companyId={companyId} />} path="/companies/:companyId/feedback" />
        <Route element={<NotificationSettingsPage api={api} companyId={companyId} />} path="/companies/:companyId/notifications" />
        <Route element={<SettingsPage api={api} companyId={companyId} />} path="/companies/:companyId/settings" />
        <Route element={<GroupOverviewPage api={api} companyId={companyId} />} path="/group/overview" />
        <Route element={<NewCompanyPage api={api} />} path="/group/new-company" />
        <Route element={<GroupResourcesPage api={api} />} path="/group/resources" />
        <Route element={<GroupSettingsPage api={api} companyId={companyId} />} path="/group/settings" />
        <Route element={<NotAvailablePage />} path="*" />
      </Routes>
    </AppShell>
  );
}

function DesktopRuntimeGate() {
  const [runtime, setRuntime] = useState<DesktopRuntimeSnapshot | null>(null);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    let cancelled = false;
    let timer: number | undefined;
    async function refresh(): Promise<void> {
      try {
        const next = await getDesktopRuntime();
        if (cancelled) return;
        setRuntime(next);
        setError(null);
        if (next.startup_stage !== 'ready' && next.startup_stage !== 'failed' && next.startup_stage !== 'stopped') {
          timer = window.setTimeout(() => { void refresh(); }, 250);
        }
      } catch (refreshError) {
        if (!cancelled) setError(refreshError instanceof Error ? refreshError.message : '读取桌面运行时失败');
      }
    }
    void refresh();
    return () => {
      cancelled = true;
      if (timer !== undefined) window.clearTimeout(timer);
    };
  }, []);

  useEffect(() => {
    const unlisten = [
      listenForDesktopEvent('desktop-runtime-status', () => undefined),
      listenForDesktopEvent('desktop-restart-requested', () => { void restartLocalServices().then(setRuntime).catch(errorValue => setError(errorValue instanceof Error ? errorValue.message : '重启本地服务失败')); }),
      listenForDesktopEvent('desktop-open-logs', () => { void openDesktopLogs(); }),
      listenForDesktopEvent('desktop-quit-requested', () => { void handleDesktopQuit(); }),
    ];
    return () => { unlisten.forEach(promise => { void promise.then(dispose => dispose()); }); };
    async function handleDesktopQuit(): Promise<void> {
      try {
        const active = await requestQuit();
        const force = active ? window.confirm('Polis 仍有进行中的工作。确认安全停止并退出吗？') : false;
        if (!active || force) await quitDesktop(force);
      } catch (quitError) {
        setError(quitError instanceof Error ? quitError.message : '安全退出 Polis 失败');
      }
    }
  }, []);

  const overrideApiBaseUrl = runtime?.api_base_url ?? null;
  const overrideToken = runtime?.session_token ?? null;
  const overrideFirstRun = runtime?.first_run_required ?? true;
  const overrideCompany = runtime?.last_company_id ?? null;
  useEffect(() => {
    if (overrideApiBaseUrl === null || overrideToken === null || overrideFirstRun) return;
    startFrontendOverrideCheck(overrideApiBaseUrl, overrideToken, overrideCompany);
  }, [overrideApiBaseUrl, overrideToken, overrideFirstRun, overrideCompany]);

  if (error !== null || runtime?.startup_stage === 'failed') {
    return <DesktopFailurePage message={error ?? runtime?.diagnostics ?? '桌面服务启动失败'} onRetry={() => { void restartLocalServices().then(setRuntime).catch(errorValue => setError(errorValue instanceof Error ? errorValue.message : '重启本地服务失败')); }} onOpenLogs={() => { void openDesktopLogs(); }} />;
  }
  if (runtime === null || runtime.startup_stage !== 'ready' || runtime.api_base_url === null || runtime.session_token === null) {
    return <DesktopStartupPage runtime={runtime} />;
  }
  const api = new RealWorkbenchApi(`${runtime.api_base_url}/api/workbench`, true, runtime.session_token);
  if (runtime.first_run_required) {
    return <QueryClientProvider client={queryClient}><BrowserRouter><DesktopFirstRunWizard api={api} runtime={runtime} onComplete={setRuntime} /></BrowserRouter></QueryClientProvider>;
  }
  return <DesktopCompanyResolver api={api} runtime={runtime} />;
}

function DesktopCompanyResolver({api, runtime}: Readonly<{api: WorkbenchApi; runtime: DesktopRuntimeSnapshot}>) {
  const [companyId, setCompanyId] = useState<string | null>(runtime.last_company_id);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    if (companyId !== null) return;
    void api.listCompanies().then(companies => {
      const first = companies.find(company => company.state === 'active') ?? companies[0];
      if (first === undefined) {
      setError('当前没有公司，请重新进入首次设置');
        return;
      }
      setCompanyId(first.id);
      void setLastCompany(first.id).catch(() => undefined);
    }).catch(readError => setError(readError instanceof Error ? readError.message : '读取公司目录失败'));
  }, [api, companyId]);
  if (error !== null) return <DesktopFailurePage message={error} onRetry={() => window.location.reload()} onOpenLogs={() => { void openDesktopLogs(); }} />;
  if (companyId === null) return <DesktopStartupPage runtime={runtime} />;
  return <QueryClientProvider client={queryClient}><BrowserRouter><WorkbenchRuntime api={api} companyId={companyId} /></BrowserRouter></QueryClientProvider>;
}

function BackendOriginRuntime({session}: Readonly<{session: LaunchSession}>) {
  const api = useMemo(() => new RealWorkbenchApi('/api/workbench', true, session.token), [session.token]);
  return <QueryClientProvider client={queryClient}><BrowserRouter><LaunchCompanyResolver api={api} initialCompanyId={session.companyId} /></BrowserRouter></QueryClientProvider>;
}

function LaunchCompanyResolver({api, initialCompanyId}: Readonly<{api: WorkbenchApi; initialCompanyId: string | null}>) {
  const [companyId, setCompanyId] = useState<string | null>(initialCompanyId);
  const [error, setError] = useState<string | null>(null);
  useEffect(() => {
    if (companyId !== null) return;
    let cancelled = false;
    void api.listCompanies().then(companies => {
      if (cancelled) return;
      const first = companies.find(company => company.state === 'active') ?? companies[0];
      if (first === undefined) {
        setError('当前没有公司，请回到桌面窗口重新进入首次设置');
        return;
      }
      setCompanyId(first.id);
    }).catch(readError => { if (!cancelled) setError(readError instanceof Error ? readError.message : '读取公司目录失败'); });
    return () => { cancelled = true; };
  }, [api, companyId]);
  if (error !== null) return <main className={styles.desktopGate}><p className={styles.eyebrow}>诊断</p><h1>无法进入工作台</h1><p className={styles.desktopGateLead}>{labelErrorMessage(error)}</p><div className={styles.wizardActions}><button className={styles.commandButton} onClick={() => window.location.reload()} type="button">重试</button></div></main>;
  if (companyId === null) return <main className={styles.desktopGate}><p className={styles.eyebrow}>启动</p><h1>正在连接公司</h1></main>;
  return <WorkbenchRuntime api={api} companyId={companyId} />;
}

function DesktopStartupPage({runtime}: Readonly<{runtime: DesktopRuntimeSnapshot | null}>) {
  const rows = runtime === null ? [] : [
    ['数据库', runtime.database.state],
    ['Polis 运行时', runtime.backend.state],
    ['AI 运行时', runtime.provider.state === 'ready' ? 'ready' : runtime.provider.auth_state],
    ['事件流', runtime.event_stream.state],
  ];
  return <main className={styles.desktopGate}><p className={styles.eyebrow}>启动</p><h1>正在准备 Polis</h1><p className={styles.desktopGateLead}>{startupStageLabel(runtime?.startup_stage ?? 'starting_database')}</p><div className={styles.desktopStatusList}>{rows.map(([label, state]) => <div className={styles.desktopStatusRow} key={label}><span>{label}</span><strong data-state={state}>{desktopStateLabel(state)}</strong></div>)}</div>{runtime?.provider.reason ? <p className={styles.formHint}>{labelErrorMessage(runtime.provider.reason)}</p> : null}<p className={styles.desktopGateMeta}>{runtime?.data_root ?? '正在解析本地数据目录'}</p></main>;
}

function DesktopFailurePage({message, onRetry, onOpenLogs}: Readonly<{message: string; onRetry: () => void; onOpenLogs: () => void}>) {
  return <main className={styles.desktopGate}><p className={styles.eyebrow}>诊断</p><h1>本地服务启动失败</h1><p className={styles.desktopGateLead}>{labelErrorMessage(message)}</p><div className={styles.wizardActions}><button className={styles.commandButton} onClick={onRetry} type="button">重试</button><button className={styles.textButton} onClick={onOpenLogs} type="button">打开诊断日志</button><button className={styles.textButton} onClick={enterDemo} type="button">进入演示模式</button></div></main>;
}

function DesktopFirstRunWizard({api, runtime, onComplete}: Readonly<{api: WorkbenchApi; runtime: DesktopRuntimeSnapshot; onComplete: (runtime: DesktopRuntimeSnapshot) => void}>) {
  const [selfEvolution, setSelfEvolution] = useState(false);
  const navigate = useNavigate();
  const [name, setName] = useState('');
  const [workspaceRoot, setWorkspaceRoot] = useState('');
  const [submitting, setSubmitting] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const companyId = useMemo(() => selfEvolution && name.trim() === 'Polis 自进化公司' ? 'polis-evolution' : slugify(name), [name, selfEvolution]);
  const effectiveWorkspaceRoot = workspaceRoot.trim() || (selfEvolution ? '.' : '');
  const validationError = useMemo(() => {
    const trimmedName = name.trim();
    if (trimmedName === '') return '请填写公司名称';
    if (trimmedName.length > 200) return '公司名称不能超过 200 个字符';
    if (companyId === '') return '无法从公司名称生成有效的公司 ID，请使用包含字母或数字的名称';
    if (!/^[a-zA-Z0-9_-]{1,80}$/.test(companyId)) return '公司 ID 格式无效，请调整公司名称';
    if (effectiveWorkspaceRoot === '') return '请填写工作区 / 项目目录';
    if (effectiveWorkspaceRoot.length > 1024) return '工作区目录不能超过 1024 个字符';
    return null;
  }, [companyId, name, effectiveWorkspaceRoot]);

  async function createCompany(): Promise<void> {
    if (validationError !== null) {
      setError(validationError);
      return;
    }
    setSubmitting(true);
    setError(null);
    try {
      const trimmedName = name.trim();
      const roster = selfEvolution ? evolutionRoster(desktopRoster) : desktopRoster;
      const receipt = await api.createCompany({id: companyId, name: trimmedName, workspaceRoot: effectiveWorkspaceRoot, roster, selfEvolution, requestId: crypto.randomUUID()});
      await setLastCompany(receipt.targetId);
      if (selfEvolution) navigate(`/companies/${encodeURIComponent(receipt.targetId)}/mission`, {replace: true});
      onComplete({...runtime, first_run_required: false, last_company_id: receipt.targetId});
    } catch (createError) {
      setError(createError instanceof Error ? labelErrorMessage(createError.message) : '创建公司失败');
    } finally {
      setSubmitting(false);
    }
  }
  function selectPurpose(dedicated: boolean) {
    setSelfEvolution(dedicated);
    if (dedicated && !name.trim()) setName('Polis 自进化公司');
    if (!dedicated && name === 'Polis 自进化公司') setName('');
  }

  return <main className={styles.desktopGate}>
    <p className={styles.eyebrow}>首次设置</p><h1>欢迎使用 Polis</h1>
    <p className={styles.desktopGateLead}>创建第一家公司后，下次打开会直接回到这里。</p>
    <section className={styles.desktopWizardCard}>
      <div className={styles.desktopStatusList}>
        <div className={styles.desktopStatusRow}><span>PostgreSQL</span><strong data-state={runtime.database.state}>{desktopStateLabel(runtime.database.state)}</strong></div>
        <div className={styles.desktopStatusRow}><span>Polis 运行时</span><strong data-state={runtime.backend.state}>{desktopStateLabel(runtime.backend.state)}</strong></div>
        <div className={styles.desktopStatusRow}><span>AI 运行时</span><strong data-state={runtime.provider.state}>{runtime.provider.state === 'ready' ? '已就绪' : '需要设置'}</strong></div>
      </div>
      <CompanyPurposeField selfEvolution={selfEvolution} canCreateOwner disabled={submitting} onChange={selectPurpose} />
      <label className={styles.formLabel}>公司名称<input className={styles.formField} value={name} onChange={event => setName(event.target.value)} placeholder="例如：内容实验室" /></label>
      {!selfEvolution && <label className={styles.formLabel}>工作区 / 项目目录<input className={styles.formField} value={workspaceRoot} onChange={event => setWorkspaceRoot(event.target.value)} placeholder="例如：C:\workspace\content-lab" /></label>}
      <p className={styles.formHint}>公司 ID：{companyId || '（输入名称后生成）'} · 默认员工：规划、后端、前端、审查</p>
      {error && <p className={styles.formError} role="alert">{error}</p>}
      <div className={styles.wizardActions}>
        <button className={styles.commandButton} disabled={submitting} onClick={() => { void createCompany(); }} type="button">{submitting ? '正在创建…' : '创建公司并进入工作台'}</button>
        <button className={styles.textButton} onClick={enterDemo} type="button">先看演示</button>
      </div>
    </section>
  </main>;
}

const desktopRoster: ReadonlyArray<EmployeeDraft> = [
  {id: 'emp-planning', standby: true, displayName: '规划工程师', role: 'planning', modelProfile: 'company-default'},
  {id: 'emp-backend', displayName: '后端工程师', role: 'backend', modelProfile: 'company-default'},
  {id: 'emp-frontend', displayName: '前端工程师', role: 'frontend', modelProfile: 'company-default'},
  {id: 'emp-review', standby: true, displayName: '审查员', role: 'review', modelProfile: 'company-default'},
];

function slugify(value: string): string {
  return value
    .trim()
    .toLowerCase()
    .replace(/[\s._]+/g, '-')
    .replace(/[^a-z0-9_-]+/g, '-')
    .replace(/-{2,}/g, '-')
    .replace(/^[-_]+|[-_]+$/g, '')
    .slice(0, 80);
}

function startupStageLabel(stage: string): string {
  const labels: Record<string, string> = {starting_database: '正在启动数据库…', migrating_database: '正在迁移数据库…', starting_polis_runtime: '正在启动 Polis 运行时…', checking_ai_runtime: '正在检查 AI 运行时…', ready: '已就绪', failed: '启动失败', stopped: '已停止'};
  return labels[stage] ?? '正在准备本地服务…';
}

function desktopStateLabel(state: string): string {
  const labels: Record<string, string> = {ready: '已就绪', starting: '启动中', failed: '失败', stopped: '已停止', degraded: '降级', setup_required: '需要设置', authentication_required: '需要认证', runtime_missing: '运行时缺失'};
  return labels[state] ?? state;
}

function freshnessFromStream(freshness: Freshness, streamStatus: ActivityStreamStatus): Freshness {
  if (streamStatus === 'reconnecting') {
    return 'reconnecting';
  }
  if (streamStatus === 'incompatible') {
    return 'stale';
  }
  return freshness;
}

function RealModeSetupPage() {
  return <div className={styles.notAvailable}><div className={styles.notAvailableCode}>浏览器模式</div><h1>没有连接到公司</h1><p>在浏览器里打开实时工作台，需要在 frontend/.env.local 里设置 VITE_WORKBENCH_COMPANY_ID。不连后端也可以直接看演示。</p><div className={styles.wizardActions}><button className={styles.commandButton} onClick={enterDemo} type="button">进入演示模式</button></div></div>;
}
