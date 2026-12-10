// pattern: Imperative Shell

import {useEffect, useState, type ReactNode} from 'react';
import {useNavigate} from 'react-router-dom';
import {Archive, Bot, Brain, Check, Cpu, Database, FlaskConical, Globe, HardDrive, KeyRound, Radio, RotateCw, Sparkles, SquareTerminal, TriangleAlert, type LucideIcon} from 'lucide-react';
import type {WorkbenchApi} from '../data/workbench-api';
import {useArchiveCompany, useCapabilityCatalog, useCodexModelCatalog, useCompanyList, useCompanyOverview, useRestartRuntime, useRuntimeSettings, useUpdateCompany, useUpdateRuntimeSettings} from '../data/workbench-query';
import type {CompanySummaryView, RuntimeReadiness, RuntimeSettingsView, ViewMeta} from '../domain/workbench';
import {labelDataMode, labelDisplayValue, labelErrorMessage, labelFreshness} from '../domain/display-labels';
import {employeeInitial} from '../domain/employee-presentation';
import {StatusBadge} from '../components/status-badge/StatusBadge';
import {EmptyNote, PageHeader, Panel, QueryState, Row, SaveBar, Tabs, TechnicalDetails, type Tone} from '../components/page-kit/PageKit';
import {CapabilityCatalogPanel} from './CapabilityCatalogPanel';
import {RosterEditor} from './RosterEditor';
import {isDesktopHost, restartLocalServices} from '../lib/desktop-bridge';
import shared from '../styles/workbench.module.css';
import styles from './SettingsPage.module.css';

type PageProps = Readonly<{api: WorkbenchApi; companyId: string}>;
type SettingsTab = 'company' | 'runtime' | 'capabilities';

export function SettingsPage({api, companyId}: PageProps) {
  const overviewQuery = useCompanyOverview(api, companyId);
  const companiesQuery = useCompanyList(api);
  const runtimeQuery = useRuntimeSettings(api, companyId);
  const catalogQuery = useCapabilityCatalog(api, companyId);
  const [tab, setTab] = useState<SettingsTab>('company');
  const company = companiesQuery.data?.find(item => item.id === companyId) ?? null;

  return <div className={shared.viewStack}>
    <PageHeader eyebrow="公司 / 设置" title="设置" />
    <Tabs active={tab} onChange={setTab} tabs={[{id: 'company', label: '公司与团队'}, {id: 'runtime', label: 'AI 模型'}, {id: 'capabilities', label: '技能 / MCP'}]} />
    {tab === 'company' ? companiesQuery.data === undefined ? <QueryState label="正在读取公司" query={companiesQuery} /> : company === null ? <EmptyNote>公司目录里找不到这家公司，暂时无法编辑。</EmptyNote> : <CompanySettings api={api} company={company} meta={overviewQuery.data?.meta ?? null} /> : null}
    {tab === 'runtime' ? runtimeQuery.data === undefined ? <QueryState label="正在读取运行时" query={runtimeQuery} /> : <RuntimeSettings api={api} runtime={runtimeQuery.data} /> : null}
    {tab === 'capabilities' ? <CapabilityCatalogPanel api={api} companyId={companyId} key={company?.roster.map(member => member.id).join(',')} query={catalogQuery} roster={company?.roster ?? []} /> : null}
  </div>;
}

/* ==================================================================================== */
/* Company + team                                                                         */
/* ==================================================================================== */

function CompanySettings({api, company, meta}: Readonly<{api: WorkbenchApi; company: CompanySummaryView; meta: ViewMeta | null}>) {
  const navigate = useNavigate();
  const update = useUpdateCompany(api);
  const archive = useArchiveCompany(api);
  const [name, setName] = useState(company.name);
  const [workspaceRoot, setWorkspaceRoot] = useState(company.workspaceRoot);
  const [editedRoster, setRoster] = useState<CompanySummaryView['roster'] | null>(null);
  const [validationError, setValidationError] = useState<string | null>(null);
  const [unlimited, setUnlimited] = useState(company.unlimitedTools ?? false);
  const roster = editedRoster ?? company.roster;
  const archived = company.state === 'archived';

  useEffect(() => {
    setName(company.name);
    setWorkspaceRoot(company.workspaceRoot);
    setRoster(null);
    setUnlimited(Boolean(company.unlimitedTools));
    setValidationError(null);
  }, [company.id, company.name, company.workspaceRoot, company.unlimitedTools]);

  const trimmedName = name.trim();
  const trimmedRoot = workspaceRoot.trim();
  const nameError = trimmedName === '' ? '请填写公司名称' : trimmedName.length > 200 ? '不能超过 200 个字符' : null;
  const rootError = trimmedRoot === '' ? '请填写工作区目录' : trimmedRoot.length > 1024 ? '不能超过 1024 个字符' : null;
  const hasChanges = unlimited !== Boolean(company.unlimitedTools) || trimmedName !== company.name || trimmedRoot !== company.workspaceRoot || JSON.stringify(roster) !== JSON.stringify(company.roster);

  function discard(): void {
    setName(company.name);
    setWorkspaceRoot(company.workspaceRoot);
    setRoster(null);
    setUnlimited(Boolean(company.unlimitedTools));
    setValidationError(null);
  }

  async function save(): Promise<void> {
    setValidationError(null);
    if (nameError !== null || rootError !== null) {
      setValidationError(nameError ?? rootError);
      return;
    }
    if (roster.some(member => !member.displayName.trim() || !member.role.trim() || !member.modelProfile.trim())) {
      setValidationError('请补全每名员工的姓名、岗位和模型配置');
      return;
    }
    try {
      await update.mutateAsync({companyId: company.id, name: trimmedName, workspaceRoot: trimmedRoot, roster, unlimitedTools:unlimited, requestId: `company-update-${company.id}-${Date.now()}`});
      setRoster(null);
    } catch {
      // The mutation's error state is rendered below.
    }
  }

  async function archiveCompany(): Promise<void> {
    if (!window.confirm('确认归档这家公司？历史记录会保留，进行中的使命会被停止。')) return;
    try {
      await archive.mutateAsync({companyId: company.id, requestId: `company-archive-${company.id}-${Date.now()}`});
      navigate('/group/overview');
    } catch {
      // The mutation's error state is rendered below.
    }
  }

  const actionError = validationError ?? (update.isError ? `保存失败：${labelErrorMessage(update.error.message)}` : archive.isError ? `归档失败：${labelErrorMessage(archive.error.message)}` : null);

  return <>
    <section className={styles.companyHero}>
      <span aria-hidden="true" className={styles.companyMark}>{employeeInitial(trimmedName || company.name)}</span>
      <div className={styles.companyHeroText}>
        <strong>{trimmedName || company.name}</strong>
        <span>{company.id} · {roster.length} 名员工</span>
      </div>
      <StatusBadge label={archived ? '已归档' : '运行中'} tone={archived ? 'neutral' : 'success'} />
    </section>

    <Panel title="基本信息">
      <div className={styles.fieldGrid}>
        <label className={shared.formLabel}>公司名称<input className={shared.formField} disabled={archived} onChange={event => setName(event.target.value)} value={name} /></label>
        <label className={shared.formLabel}>工作区目录<input className={shared.formField} disabled={archived} onChange={event => setWorkspaceRoot(event.target.value)} spellCheck={false} value={workspaceRoot} /><span className={shared.formHint}>员工只能在这个目录里读写文件。</span></label>
      </div>
      {meta === null ? null : <TechnicalDetails>
        <Row label="公司 ID" mono>{company.id}</Row>
        <Row label="数据模式">{labelDataMode(meta.dataMode)}</Row>
        <Row label="数据来源">{meta.sourceLabel}</Row>
        <Row label="数据新鲜度">{labelFreshness(meta.freshness)}</Row>
      </TechnicalDetails>}
    </Panel>

    <Panel meta="保存后，参与执行的员工会加入当前使命；转为待命会停止他的会话" title="团队编制">
      <label className={shared.formLabel}><span><input type="checkbox" checked={unlimited} disabled={archived} onChange={event => setUnlimited(event.target.checked)} /> 工具调用次数无上限（新会话生效）</span></label>
      <RosterEditor api={api} companyId={company.id} disabled={archived || update.isPending} onChange={setRoster} roster={roster} />
    </Panel>

    {actionError === null ? null : <p className={shared.formError} role="alert">{actionError}</p>}
    {update.isSuccess && !hasChanges ? <p className={styles.savedNote} role="status"><Check aria-hidden="true" size={14} />已保存</p> : null}

    {archived ? null : <section className={styles.dangerZone}>
      <span aria-hidden="true" className={styles.dangerIcon}><TriangleAlert size={18} /></span>
      <div><strong>归档公司</strong><p>停止所有进行中的工作，公司变为只读。历史记录、成果和证据会保留。</p></div>
      <button className={styles.dangerButton} disabled={archive.isPending || update.isPending} onClick={() => { void archiveCompany(); }} type="button"><Archive aria-hidden="true" size={15} />{archive.isPending ? '正在归档…' : '归档公司'}</button>
    </section>}

    <SaveBar onDiscard={discard} onSave={() => { void save(); }} saveLabel="保存公司与编制" saving={update.isPending} visible={hasChanges && !archived} />
  </>;
}

/* ==================================================================================== */
/* AI model / runtime                                                                     */
/* ==================================================================================== */

const CUSTOM_CODEX_MODEL = '__custom_codex_model__';
const CUSTOM_DEEPSEEK_MODEL = '__custom_deepseek_model__';
const DEEPSEEK_MODELS = ['deepseek-flash', 'deepseek-v4-pro'] as const;
const DEEPSEEK_EFFORTS = [
  {id: 'none', label: '关闭思考'},
  {id: 'low', label: '低'},
  {id: 'high', label: '高 · 官方默认'},
  {id: 'max', label: '最大'},
] as const;

const PROVIDERS: ReadonlyArray<Readonly<{id: string; name: string; detail: string; icon: LucideIcon}>> = [
  {id: 'codex', name: 'Codex', detail: '使用本机 Codex 账户', icon: SquareTerminal},
  {id: 'opencode', name: 'OpenCode', detail: '本机 OpenCode，多家模型', icon: Bot},
  {id: 'openai', name: 'OpenAI 协议', detail: '任何兼容 Chat Completions 的服务', icon: Globe},
  {id: 'deepseek', name: 'DeepSeek', detail: 'DeepSeek 官方 API', icon: Brain},
  {id: 'deterministic', name: '本地确定性', detail: '离线运行，不调用模型', icon: Cpu},
  {id: 'fake', name: '离线 Fake', detail: '测试用，固定输出', icon: FlaskConical},
];

function isReady(value: RuntimeReadiness): boolean {
  return value === 'ready' || value === 'configured' || value === 'not_required' || value === 'not_applicable';
}

function RuntimeSettings({api, runtime}: Readonly<{api: WorkbenchApi; runtime: RuntimeSettingsView}>) {
  const update = useUpdateRuntimeSettings(api);
  const restart = useRestartRuntime(api);
  const [provider, setProvider] = useState(runtime.provider);
  const [model, setModel] = useState(runtime.model);
  const [effort, setEffort] = useState(runtime.effort);
  const [profile, setProfile] = useState(runtime.profile);
  const [apiKey, setApiKey] = useState('');
  const [clearApiKey, setClearApiKey] = useState(false);

  function resetToSaved(): void {
    setProvider(runtime.provider);
    setModel(runtime.model);
    setEffort(runtime.effort);
    setProfile(runtime.profile);
    setApiKey('');
    setClearApiKey(false);
  }

  // Re-sync the form whenever the saved runtime changes (after a save or a refetch).
  useEffect(() => {
    setProvider(runtime.provider);
    setModel(runtime.model);
    setEffort(runtime.effort);
    setProfile(runtime.profile);
    setApiKey('');
    setClearApiKey(false);
  }, [runtime.effort, runtime.model, runtime.profile, runtime.provider, runtime.authReadiness]);

  const isCodexProvider = provider === 'codex';
  const isOpenCodeProvider = provider === 'opencode';
  const usesLocalCLI = isCodexProvider || isOpenCodeProvider;
  const isOpenAIProvider = provider === 'openai';
  const isDeepSeekProvider = provider === 'deepseek';
  const isHTTPProvider = isOpenAIProvider || isDeepSeekProvider;
  const catalogQuery = useCodexModelCatalog(api, runtime.companyId, usesLocalCLI, isOpenCodeProvider ? 'opencode' : 'codex');
  const codexModels = catalogQuery.data?.models ?? [];
  const selectedModel = codexModels.find(option => option.model === model);
  const selectedEffort = selectedModel?.supportedReasoningEfforts.find(option => option.reasoningEffort === effort);
  const modelSelection = selectedModel === undefined ? CUSTOM_CODEX_MODEL : model;
  const deepSeekModelSelection = DEEPSEEK_MODELS.includes(model as typeof DEEPSEEK_MODELS[number]) ? model : CUSTOM_DEEPSEEK_MODEL;
  const profileToSave = usesLocalCLI ? `${model}/${effort}` : profile;
  const savedKey = runtime.provider === provider && runtime.authReadiness === 'configured';
  const keyReady = !isHTTPProvider || apiKey.trim() !== '' || (savedKey && !clearApiKey);
  const hasUnsavedChanges = provider !== runtime.provider || model !== runtime.model || apiKey.trim() !== '' || clearApiKey || (isOpenAIProvider
    ? profile !== runtime.profile || runtime.effort !== 'chat'
    : isDeepSeekProvider
      ? profile !== runtime.profile || effort !== runtime.effort
      : effort !== runtime.effort || (!usesLocalCLI && profile !== runtime.profile));
  const saveBlocked = (isCodexProvider && catalogQuery.isFetching)
    || (isCodexProvider && selectedModel !== undefined && selectedModel.supportedReasoningEfforts.length > 0 && selectedEffort === undefined)
    || (isHTTPProvider && !keyReady)
    || model.trim() === ''
    || (!isOpenAIProvider && effort.trim() === '')
    || profileToSave.trim() === '';
  const blockReason = model.trim() === '' ? '请选择或填写模型' : isHTTPProvider && !keyReady ? '请填写 API Key' : saveBlocked ? '请补全模型配置' : null;

  const status: Readonly<{label: string; tone: Tone}> = runtime.runtimeReadiness === 'restart_required'
    ? {label: '需要重启运行时', tone: 'warning'}
    : isCodexProvider && catalogQuery.isError ? {label: 'Codex 模型目录不可用', tone: 'warning'}
      : isCodexProvider && catalogQuery.isPending ? {label: '正在读取模型目录', tone: 'info'}
        : runtime.runtimeReadiness === 'ready' ? {label: '运行时就绪', tone: 'success'}
          : {label: labelDisplayValue(runtime.runtimeReadiness), tone: 'warning'};

  const [restarting, setRestarting] = useState(false);
  const [restartError, setRestartError] = useState<string | null>(null);
  const desktop = isDesktopHost();

  // Desktop-only: restarts the local backend and database through the shell.
  async function restartDesktopServices(): Promise<void> {
    setRestarting(true);
    setRestartError(null);
    try {
      await restartLocalServices();
    } catch (errorValue) {
      setRestartError(errorValue instanceof Error ? errorValue.message : '重启运行时失败');
    } finally {
      setRestarting(false);
    }
  }

  function changeProvider(next: string): void {
    setProvider(next);
    setApiKey('');
    setClearApiKey(false);
    if (next === 'opencode') {
      setModel('openai/gpt-6-luna');
      setEffort('max');
    } else if (next === 'codex') {
      if (provider !== 'codex') {
        setModel('');
        setEffort('');
      }
    } else if (next === 'openai') {
      if (provider !== 'openai') {
        setModel('');
        setProfile('https://api.openai.com/v1');
      }
      setEffort('chat');
    } else if (next === 'deepseek') {
      if (provider !== 'deepseek') {
        setModel('deepseek-flash');
        setProfile('https://api.deepseek.com');
        setEffort('high');
      }
    } else {
      setModel('deterministic/fake');
      setEffort('bounded');
      setProfile('deterministic/fake');
    }
  }

  function changeCodexModel(next: string): void {
    if (next === CUSTOM_CODEX_MODEL) {
      setModel('');
      setEffort('');
      return;
    }
    setModel(next);
    const option = codexModels.find(item => item.model === next);
    if (option !== undefined) {
      const keep = option.supportedReasoningEfforts.find(item => item.reasoningEffort === effort);
      const fallback = option.supportedReasoningEfforts.find(item => item.reasoningEffort === option.defaultReasoningEffort);
      setEffort(keep?.reasoningEffort ?? fallback?.reasoningEffort ?? option.supportedReasoningEfforts[0]?.reasoningEffort ?? '');
    }
  }

  async function save(): Promise<void> {
    try {
      await update.mutateAsync({companyId: runtime.companyId, provider, model, effort: isOpenAIProvider ? 'chat' : effort, profile: profileToSave, apiKey: isHTTPProvider ? apiKey.trim() : undefined, clearApiKey: isHTTPProvider && clearApiKey, requestId: `runtime-settings-${runtime.companyId}-${Date.now()}`});
      setApiKey('');
      setClearApiKey(false);
    } catch {
      // The mutation's error state is rendered below.
    }
  }

  async function restartRuntime(): Promise<void> {
    try {
      await restart.mutateAsync({companyId: runtime.companyId, requestId: `runtime-restart-${runtime.companyId}-${Date.now()}`});
    } catch {
      // The mutation's error state is rendered below.
    }
  }

  const services: ReadonlyArray<Readonly<{label: string; status: RuntimeReadiness; icon: LucideIcon; value?: string}>> = [
    {label: '模型认证', status: runtime.authReadiness, icon: KeyRound, value: runtime.provider === 'opencode' ? '由 OpenCode 管理' : undefined},
    {label: 'PostgreSQL', status: runtime.postgresqlStatus, icon: Database},
    {label: '产物存储', status: runtime.casStatus, icon: HardDrive},
    {label: '事件流', status: runtime.eventStreamStatus, icon: Radio},
  ];
  const providerList = PROVIDERS.some(item => item.id === provider) ? PROVIDERS : [...PROVIDERS, {id: provider, name: provider, detail: '当前配置的提供方', icon: Sparkles}];

  return <>
    <section className={styles.runtimeHero}>
      <span aria-hidden="true" className={styles.runtimeIcon}><Cpu size={22} /></span>
      <div className={styles.runtimeHeroText}>
        <span>正在使用</span>
        <strong>{runtime.model || '未配置模型'}</strong>
        <small>{providerList.find(item => item.id === runtime.provider)?.name ?? runtime.provider} · 运行时 {labelDisplayValue(runtime.runtimeVersion)}</small>
      </div>
      <StatusBadge label={status.label} tone={status.tone} />
      <button className={shared.textButton} disabled={!desktop || restarting} onClick={() => { void restartDesktopServices(); }} title={desktop ? undefined : '仅桌面端支持'} type="button">
        <RotateCw aria-hidden="true" size={14} /> {restarting ? '正在重启…' : desktop ? '重启运行时' : '重启运行时（仅桌面端支持）'}
      </button>
    </section>
    {restartError !== null ? <EmptyNote>重启失败：{restartError}</EmptyNote> : null}

    <div className={styles.serviceGrid}>
      {services.map(service => <div className={styles.service} data-ready={isReady(service.status)} key={service.label}>
        <span aria-hidden="true" className={styles.serviceIcon}><service.icon size={16} /></span>
        <div><strong>{service.label}</strong><span>{service.value ?? labelDisplayValue(service.status)}</span></div>
      </div>)}
    </div>

    <Panel meta="会停止当前所有员工会话，并按已保存的设置重新拉起" title="运行时控制">
      <button className={shared.textButton} disabled={restart.isPending || update.isPending} onClick={() => { void restartRuntime(); }} type="button">{restart.isPending ? '正在重启运行时…' : '一键重启运行时'}</button>
      {restart.isError ? <p className={shared.formError} role="alert">重启失败：{labelErrorMessage(restart.error.message)}</p> : null}
      {restart.isSuccess ? <p className={styles.savedNote} role="status"><Check aria-hidden="true" size={14} />{restart.data.resultingState === 'failed' ? '已重启，但运行时仍不可用，请检查模型配置。' : restart.data.resultingState === 'unverified' ? '已提交重启，当前运行时不支持校验结果。' : '运行时已重启。'}</p> : null}
    </Panel>

    <Panel title="模型提供方">
      <div aria-label="模型提供方" className={styles.providerGrid} role="radiogroup">
        {providerList.map(item => <button aria-checked={provider === item.id} className={styles.providerCard} key={item.id} onClick={() => changeProvider(item.id)} role="radio" type="button">
          <span aria-hidden="true" className={styles.providerIcon}><item.icon size={18} /></span>
          <span className={styles.providerText}><strong>{item.name}</strong><small>{item.detail}</small></span>
          {provider === item.id ? <span aria-hidden="true" className={styles.providerCheck}><Check size={13} /></span> : null}
          {runtime.provider === item.id ? <span className={styles.providerCurrent}>当前</span> : null}
        </button>)}
      </div>
    </Panel>

    <Panel meta={usesLocalCLI ? '保存后对新启动的员工会话生效' : '保存后在运行时重启时生效'} title="模型配置">
      <div className={styles.fieldGrid}>
        {isHTTPProvider ? <Field hint={isDeepSeekProvider ? 'DeepSeek 官方地址是 https://api.deepseek.com。' : '公网地址必须是 https；本机地址可以用 http。'} label="接口地址">
          <input className={shared.formField} onChange={event => setProfile(event.target.value)} placeholder={isDeepSeekProvider ? 'https://api.deepseek.com' : 'https://api.openai.com/v1'} spellCheck={false} value={profile} />
        </Field> : null}

        {isOpenCodeProvider ? <Field error={catalogQuery.isError ? `模型目录读取失败：${catalogQuery.error.message}` : undefined} hint="模型前缀决定使用哪个提供方的额度。" label="模型">
          <input className={shared.formField} list="opencode-models" onChange={event => setModel(event.target.value)} placeholder="provider/model" spellCheck={false} value={model} />
          <datalist id="opencode-models">{codexModels.map(option => <option key={option.model} value={option.model} />)}</datalist>
        </Field> : isCodexProvider ? <Field error={catalogQuery.isError ? `模型目录读取失败：${catalogQuery.error.message}` : undefined} hint={catalogQuery.isPending ? '正在从本机 Codex 读取模型目录…' : selectedModel?.description ?? '列表来自本机 Codex。'} label="模型">
          <select className={shared.formField} disabled={catalogQuery.isFetching && !catalogQuery.isSuccess} onChange={event => changeCodexModel(event.target.value)} value={modelSelection}>
            {codexModels.map(option => <option key={option.model} value={option.model}>{option.displayName}{option.isDefault ? ' · 默认' : ''}</option>)}
            <option value={CUSTOM_CODEX_MODEL}>自定义模型 ID…</option>
          </select>
          {selectedModel === undefined ? <input aria-label="自定义 Codex 模型 ID" className={shared.formField} onChange={event => setModel(event.target.value)} placeholder="输入 Codex 模型 ID" spellCheck={false} value={model} /> : null}
          {catalogQuery.isError ? <button className={shared.textButton} onClick={() => { void catalogQuery.refetch(); }} type="button">重新读取</button> : null}
        </Field> : isDeepSeekProvider ? <Field label="模型">
          <select className={shared.formField} onChange={event => setModel(event.target.value === CUSTOM_DEEPSEEK_MODEL ? '' : event.target.value)} value={deepSeekModelSelection}>
            {DEEPSEEK_MODELS.map(item => <option key={item} value={item}>{item}</option>)}
            <option value={CUSTOM_DEEPSEEK_MODEL}>自定义模型 ID…</option>
          </select>
          {deepSeekModelSelection === CUSTOM_DEEPSEEK_MODEL ? <input aria-label="自定义 DeepSeek 模型 ID" className={shared.formField} onChange={event => setModel(event.target.value)} placeholder="输入 DeepSeek 模型 ID" spellCheck={false} value={model} /> : null}
        </Field> : <Field label="模型">
          <input className={shared.formField} onChange={event => setModel(event.target.value)} placeholder={isOpenAIProvider ? '例如 gpt-4o-mini' : undefined} spellCheck={false} value={model} />
        </Field>}

        {isCodexProvider ? <Field hint={selectedModel === undefined ? '自定义模型需要手动填写 Codex 接受的推理强度。' : `这些选项由 Codex 为 ${selectedModel.displayName} 提供。`} label="推理强度">
          {selectedModel !== undefined && selectedModel.supportedReasoningEfforts.length > 0
            ? <select className={shared.formField} onChange={event => setEffort(event.target.value)} value={selectedEffort?.reasoningEffort ?? ''}>
              <option disabled value="">选择推理强度</option>
              {selectedModel.supportedReasoningEfforts.map(option => <option key={option.reasoningEffort} value={option.reasoningEffort}>{option.description} · {option.reasoningEffort}</option>)}
            </select>
            : <input className={shared.formField} onChange={event => setEffort(event.target.value)} placeholder="先选择模型" value={effort} />}
        </Field> : isDeepSeekProvider ? <Field hint="「关闭思考」对应 reasoning_effort=none；其余档位会开启思考。" label="思考强度">
          <select className={shared.formField} onChange={event => setEffort(event.target.value)} value={DEEPSEEK_EFFORTS.some(item => item.id === effort) ? effort : 'high'}>
            {DEEPSEEK_EFFORTS.map(item => <option key={item.id} value={item.id}>{item.label}</option>)}
          </select>
        </Field> : isOpenAIProvider ? null : <Field label="推理强度">
          <input className={shared.formField} onChange={event => setEffort(event.target.value)} value={effort} />
        </Field>}

        {isHTTPProvider ? <Field hint={clearApiKey ? '保存后会删除本机保存的密钥。' : savedKey ? '本机已保存密钥，页面不会读回内容。' : '只保存在本机凭据文件里，不会回显。'} label="API Key">
          <input autoComplete="off" className={shared.formField} onChange={event => { setApiKey(event.target.value); setClearApiKey(false); }} placeholder={savedKey && !clearApiKey ? '已保存，留空则不修改' : '粘贴 API Key'} type="password" value={apiKey} />
          {savedKey && !clearApiKey ? <button className={shared.textButton} onClick={() => { setClearApiKey(true); setApiKey(''); }} type="button">清除已保存的密钥</button> : null}
        </Field> : null}

        {usesLocalCLI ? <Field hint="由模型和推理强度自动生成。" label="配置档案">
          <input className={`${shared.formField} ${shared.runtimeReadOnlyField}`} readOnly value={profileToSave} />
        </Field> : isHTTPProvider ? null : <Field label="配置档案">
          <input className={shared.formField} onChange={event => setProfile(event.target.value)} value={profile} />
        </Field>}
      </div>
      <TechnicalDetails>
        <Row label="工作模式">{runtime.workerMode}</Row>
        <Row label="工具面资格" mono>{labelDisplayValue(runtime.productSurfaceQualification)}</Row>
        <Row label="运行时版本" mono>{labelDisplayValue(runtime.runtimeVersion)}</Row>
        <Row label="工作区" mono>{runtime.workspaceRoot}</Row>
      </TechnicalDetails>
    </Panel>

    {update.isError ? <p className={shared.formError} role="alert">保存失败：{labelErrorMessage(update.error.message)}</p> : null}
    {update.isSuccess && !hasUnsavedChanges ? <p className={styles.savedNote} role="status"><Check aria-hidden="true" size={14} />{usesLocalCLI ? '已保存，新启动的员工会使用这个模型。' : '已保存，运行时重启后生效。'}</p> : null}

    <SaveBar disabled={saveBlocked} label={blockReason ?? '模型配置有未保存的更改'} onDiscard={resetToSaved} onSave={() => { void save(); }} saveLabel="保存模型配置" saving={update.isPending} visible={hasUnsavedChanges} />
  </>;
}

function Field({label, hint, error, children}: Readonly<{label: string; hint?: string; error?: string; children: ReactNode}>) {
  return <div className={styles.field}>
    <span className={styles.fieldLabel}>{label}</span>
    {children}
    {error === undefined ? hint === undefined ? null : <span className={shared.formHint}>{hint}</span> : <span className={styles.fieldError} role="alert">{error}</span>}
  </div>;
}
