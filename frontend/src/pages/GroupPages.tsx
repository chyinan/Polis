// pattern: Imperative Shell

import {useState} from 'react';
import {useQueries} from '@tanstack/react-query';
import {Link, useNavigate} from 'react-router-dom';
import {ArrowLeft, ArrowRight, Building2, Check, Coins, Cpu, Database, FileCheck2, FolderOpen, Hand, HardDrive, KeyRound, Lock, Network, Plus, Radio, UsersRound, Wrench, type LucideIcon} from 'lucide-react';
import type {WorkbenchApi} from '../data/workbench-api';
import {useCapabilityCatalog, useCompanyList, useCreateCompany, useRuntimeSettings} from '../data/workbench-query';
import type {CompanyOverviewView, CompanySummaryView, EmployeeDraft, RuntimeReadiness, RuntimeSettingsView} from '../domain/workbench';
import {labelDisplayValue, labelErrorMessage, labelRole} from '../domain/display-labels';
import {employeeInitial} from '../domain/employee-presentation';
import {StatusBadge} from '../components/status-badge/StatusBadge';
import {EmployeeAvatar} from '../components/employee-avatar/EmployeeAvatar';
import {EmptyNote, KpiStrip, PageHeader, Panel, QueryState, Row, Tabs} from '../components/page-kit/PageKit';
import {toNumber} from '../domain/workbench-metrics';
import {evolutionRoster} from '../domain/maintenance';
import {CapabilityCatalogPanel} from './CapabilityCatalogPanel';
import {RosterEditor} from './RosterEditor';
import {CompanyPurposeField} from '../components/company-purpose-field/CompanyPurposeField';
import shared from '../styles/workbench.module.css';
import styles from './GroupPages.module.css';

type GroupPageProps = Readonly<{api: WorkbenchApi; companyId: string}>;

/* ==================================================================================== */
/* Group data                                                                             */
/* ==================================================================================== */

type CompanyEntry = Readonly<{company: CompanySummaryView; overview: CompanyOverviewView | undefined}>;

/** Company directory plus each company's overview. Shares the per-company cache with the company pages. */
function useGroupCompanies(api: WorkbenchApi) {
  const list = useCompanyList(api);
  const companies = list.data ?? [];
  const overviews = useQueries({
    queries: companies.map(company => ({
      queryKey: ['workbench', api.mode, 'company-overview', company.id],
      queryFn: () => api.getCompanyOverview({companyId: company.id}),
      staleTime: 30_000,
      retry: 1,
    })),
  });
  const entries: ReadonlyArray<CompanyEntry> = companies.map((company, index) => ({company, overview: overviews[index]?.data}));
  return {list, entries};
}

type GroupTotals = Readonly<{employees: number; working: number; attention: number; artifacts: number; toolCalls: number; money: ReadonlyMap<string, number>}>;

function groupTotals(entries: ReadonlyArray<CompanyEntry>): GroupTotals {
  let employees = 0;
  let working = 0;
  let attention = 0;
  let artifacts = 0;
  let toolCalls = 0;
  const money = new Map<string, number>();
  for (const {company, overview} of entries) {
    employees += overview?.employees.length ?? company.roster.length;
    if (overview === undefined) continue;
    working += overview.employees.filter(employee => employee.status.primary === 'working').length;
    attention += overview.attention.length;
    artifacts += overview.artifacts.length;
    toolCalls += toNumber(overview.resources.toolCallsUsed);
    const amount = moneyOf(overview);
    if (amount !== null) money.set(amount.currency, (money.get(amount.currency) ?? 0) + amount.value);
  }
  return {employees, working, attention, artifacts, toolCalls, money};
}

function moneyOf(overview: CompanyOverviewView): Readonly<{currency: string; value: number}> | null {
  const {resources} = overview;
  if (resources.moneyAmount === null || resources.moneyQuality === 'unavailable') return null;
  return {currency: resources.currency ?? 'CNY', value: toNumber(resources.moneyAmount)};
}

function currencySymbol(currency: string): string {
  if (currency === 'CNY') return '¥';
  if (currency === 'USD') return '$';
  return `${currency} `;
}

function formatMoneyTotals(money: ReadonlyMap<string, number>): string {
  if (money.size === 0) return '—';
  return [...money].map(([currency, value]) => `${currencySymbol(currency)}${value.toFixed(2)}`).join(' + ');
}

function missionProgress(overview: CompanyOverviewView): number | null {
  const {mission} = overview;
  if (mission.missionId === 'unavailable') return null;
  const milestones = toNumber(mission.milestoneTotal);
  if (milestones > 0) return Math.round((toNumber(mission.verifiedMilestones) / milestones) * 100);
  const tasks = overview.tasks.filter(task => task.state !== 'cancelled');
  return tasks.length === 0 ? 0 : Math.round((tasks.filter(task => task.state === 'completed').length / tasks.length) * 100);
}

function workingCount(overview: CompanyOverviewView | undefined): number {
  return overview?.employees.filter(employee => employee.status.primary === 'working').length ?? 0;
}

/* ==================================================================================== */
/* Group overview                                                                         */
/* ==================================================================================== */

export function GroupOverviewPage({api, companyId}: GroupPageProps) {
  const {list, entries} = useGroupCompanies(api);
  if (list.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="集团 / 总览" title="公司总览" /><QueryState label="正在读取公司" query={list} /></div>;

  const totals = groupTotals(entries);
  const active = entries.filter(entry => entry.company.state === 'active').length;

  return <div className={shared.viewStack} data-od-id="group-overview-view">
    <PageHeader actions={<Link className={shared.commandButton} to="/group/new-company"><Plus aria-hidden="true" size={14} />新建公司</Link>} eyebrow="集团 / 总览" title="公司总览" />
    <KpiStrip items={[
      {label: '公司', value: String(entries.length), hint: `${active} 家运行中`, icon: Building2},
      {label: 'AI 员工', value: String(totals.employees), hint: totals.working > 0 ? `${totals.working} 人在工作` : '全部休眠', icon: UsersRound, tone: totals.working > 0 ? 'live' : undefined},
      {label: '成果', value: String(totals.artifacts), hint: '各公司合计', icon: FileCheck2},
      {label: '待你处理', value: String(totals.attention), hint: totals.attention > 0 ? '有公司在等你' : '一切正常', icon: Hand, tone: totals.attention > 0 ? 'alert' : undefined},
      {label: '花费', value: formatMoneyTotals(totals.money), hint: '已上报部分', icon: Coins},
    ]} />
    <ul className={styles.companyGrid}>
      {entries.map(entry => <li key={entry.company.id}><CompanyCard current={entry.company.id === companyId} entry={entry} /></li>)}
      <li>
        <Link className={styles.newCompanyTile} to="/group/new-company">
          <span aria-hidden="true" className={styles.newCompanyIcon}><Plus size={20} /></span>
          <strong>新建公司</strong>
          <span>定义团队和工作区，然后给它一个使命</span>
        </Link>
      </li>
    </ul>
  </div>;
}

function CompanyCard({entry, current}: Readonly<{entry: CompanyEntry; current: boolean}>) {
  const {company, overview} = entry;
  const live = new Map((overview?.employees ?? []).map(employee => [employee.employeeId, employee]));
  const progress = overview === undefined ? null : missionProgress(overview);
  const working = workingCount(overview);
  const attention = overview?.attention.length ?? 0;
  const team = company.roster.slice(0, 6);
  const isEvolutionCompany = company.selfEvolution === true && company.state === 'active';
  const missionTitle = isEvolutionCompany ? (company.mandate || '持续改进 Polis') : overview === undefined ? '正在读取…' : overview.mission.missionId === 'unavailable' ? '暂无使命' : overview.mission.title;

  return <Link className={styles.companyCard} data-current={current} data-state={company.state} to={`/companies/${company.id}/${isEvolutionCompany ? 'mission' : 'overview'}`}>
    <div className={styles.companyHead}>
      <span aria-hidden="true" className={styles.companyMark}>{employeeInitial(company.name)}</span>
      <div className={styles.companyName}><strong>{company.name}</strong><span>{company.id}</span></div>
      {current ? <span className={styles.currentTag}>当前</span> : null}
      <StatusBadge compact label={company.state === 'active' ? '运行中' : '已归档'} tone={company.state === 'active' ? 'success' : 'neutral'} />
    </div>
    <div className={styles.companyMission}>
      <span>{isEvolutionCompany ? '长期使命' : '当前使命'}</span>
      <strong>{missionTitle}</strong>
      {progress === null ? null : <div className={styles.companyProgress}><div className={styles.progressTrack}><div style={{width: `${progress}%`}} /></div><span>{progress}%</span></div>}
    </div>
    <div className={styles.companyFoot}>
      <span className={styles.avatarStack}>
        {team.map(member => <EmployeeAvatar employee={live.get(member.id) ?? {employeeId: member.id, displayName: member.displayName}} key={member.id} size="sm" />)}
        {company.roster.length > team.length ? <span className={styles.avatarMore}>+{company.roster.length - team.length}</span> : null}
      </span>
      <span className={styles.companyStats}>
        {company.roster.length} 人
        {working > 0 ? <span className={styles.statLive}>{working} 在工作</span> : null}
        {attention > 0 ? <span className={styles.statAlert}>{attention} 待处理</span> : null}
      </span>
      <ArrowRight aria-hidden="true" className={styles.companyArrow} size={16} />
    </div>
  </Link>;
}

/* ==================================================================================== */
/* New company wizard                                                                     */
/* ==================================================================================== */

type WizardStep = 0 | 1 | 2;

const STEPS: ReadonlyArray<Readonly<{label: string; hint: string}>> = [
  {label: '公司', hint: '名称与工作区'},
  {label: '团队', hint: 'AI 员工编制'},
  {label: '确认', hint: '检查并创建'},
];

const COMPANY_ID_PATTERN = /^[a-zA-Z0-9_-]{1,80}$/;
const MAX_COMPANY_NAME = 200;
const MAX_WORKSPACE_ROOT = 1024;
const MAX_EMPLOYEE_LABEL = 120;
const MAX_MODEL_PROFILE = 200;

const defaultRoster = (modelProfile: string): ReadonlyArray<EmployeeDraft> => [
  {id: 'emp-planning', standby: true, displayName: '规划工程师', role: 'planning', modelProfile},
  {id: 'emp-backend', displayName: '后端工程师', role: 'backend', modelProfile},
  {id: 'emp-frontend', displayName: '前端工程师', role: 'frontend', modelProfile},
  {id: 'emp-review', standby: true, displayName: '独立验收员', role: 'review', modelProfile},
];

function slugifyCompanyId(value: string): string {
  return value.trim().toLowerCase().replace(/[\s._]+/g, '-').replace(/[^a-z0-9_-]/g, '').replace(/-{2,}/g, '-').replace(/^[-_]+|[-_]+$/g, '').slice(0, 80);
}

function companyIdError(value: string): string | null {
  const id = value.trim();
  if (id === '') return '请填写公司 ID';
  return COMPANY_ID_PATTERN.test(id) ? null : '只能用字母、数字、下划线和连字符，1–80 个字符';
}

function companyNameError(value: string): string | null {
  const name = value.trim();
  if (name === '') return '请填写公司名称';
  return name.length > MAX_COMPANY_NAME ? `不能超过 ${MAX_COMPANY_NAME} 个字符` : null;
}

function workspaceRootError(value: string): string | null {
  const root = value.trim();
  if (root === '') return '请填写工作区目录';
  return root.length > MAX_WORKSPACE_ROOT ? `不能超过 ${MAX_WORKSPACE_ROOT} 个字符` : null;
}

function employeeInvalid(employee: EmployeeDraft): boolean {
  const name = employee.displayName.trim();
  const role = employee.role.trim();
  const model = employee.modelProfile.trim();
  return name === '' || name.length > MAX_EMPLOYEE_LABEL || role === '' || role.length > MAX_EMPLOYEE_LABEL || model === '' || model.length > MAX_MODEL_PROFILE;
}

export function NewCompanyPage({api}: Readonly<{api: WorkbenchApi}>) {
  const [step, setStep] = useState<WizardStep>(0);
  const [selfEvolution, setSelfEvolution] = useState(false);
  const companies = useCompanyList(api);
  const existingOwner = companies.data?.find(company => company.selfEvolution === true && company.state === 'active');
  const [companyId, setCompanyId] = useState('');
  const [idTouched, setIdTouched] = useState(false);
  const [name, setName] = useState('');
  const [workspaceRoot, setWorkspaceRoot] = useState('');
  const [editedRoster, setRoster] = useState<ReadonlyArray<EmployeeDraft> | null>(null);
  const initialRoster = defaultRoster(api.mode === 'real' ? 'company-default' : 'deterministic/fake');
  const roster = editedRoster ?? (selfEvolution ? evolutionRoster(initialRoster) : initialRoster);
  const [showErrors, setShowErrors] = useState(false);
  const createCompany = useCreateCompany(api);
  const navigate = useNavigate();

  const effectiveWorkspaceRoot = workspaceRoot.trim() || (selfEvolution ? '.' : '');
  const errors = {id: companyIdError(companyId), name: companyNameError(name), root: workspaceRootError(effectiveWorkspaceRoot)};
  const canCreateOwner = api.mode === 'real' && companies.isSuccess && existingOwner === undefined;
  const companyStepInvalid = errors.id !== null || errors.name !== null || errors.root !== null || (selfEvolution && !canCreateOwner);
  const rosterStepInvalid = roster.length === 0 || roster.some(employeeInvalid);
  const firstInvalid: WizardStep | null = companyStepInvalid ? 0 : rosterStepInvalid ? 1 : null;

  function goTo(target: WizardStep): void {
    if (target > step && firstInvalid !== null && firstInvalid < target) {
      setShowErrors(true);
      setStep(firstInvalid);
      return;
    }
    setStep(target);
  }

  function selectPurpose(dedicated: boolean) {
    setSelfEvolution(dedicated);
    if (dedicated && !name.trim()) setName('Polis 自进化公司');
    if (dedicated && !companyId.trim()) {
      const existing = new Set(companies.data?.map(company => company.id));
      let id = 'polis-evolution';
      for (let number = 2; existing.has(id); number++) id = `polis-evolution-${number}`;
      setCompanyId(id);
    }
    if (!dedicated && name === 'Polis 自进化公司') setName('');
    if (!dedicated && !idTouched && /^polis-evolution(?:-\d+)?$/.test(companyId)) setCompanyId('');
  }

  async function submit(): Promise<void> {
    if (firstInvalid !== null) {
      setShowErrors(true);
      setStep(firstInvalid);
      return;
    }
    const id = companyId.trim();
    try {
      const receipt = await createCompany.mutateAsync({
        id,
        name: name.trim(),
        workspaceRoot: effectiveWorkspaceRoot,
        roster: roster.map(employee => ({...employee, displayName: employee.displayName.trim(), role: employee.role.trim(), modelProfile: employee.modelProfile.trim()})),
        selfEvolution,
        requestId: crypto.randomUUID(),
      });
      navigate(`/companies/${receipt.targetId}/${selfEvolution ? 'mission' : 'overview'}`);
    } catch {
      if (selfEvolution) void companies.refetch();
    }
  }

  const fieldError = (message: string | null) => showErrors && message !== null ? <span className={styles.fieldError} role="alert">{message}</span> : null;

  return <div className={shared.viewStack} data-od-id="new-company-view">
    <PageHeader eyebrow="集团 / 新建公司" title="新建公司" />
    <ol className={styles.wizardSteps}>
      {STEPS.map((item, index) => <li data-state={index < step ? 'done' : index === step ? 'active' : 'todo'} key={item.label}>
        <button onClick={() => goTo(index as WizardStep)} type="button">
          <span aria-hidden="true" className={styles.stepNumber}>{index < step ? <Check size={14} /> : index + 1}</span>
          <span className={styles.stepText}><strong>{item.label}</strong><small>{item.hint}</small></span>
        </button>
      </li>)}
    </ol>

    <div className={styles.wizardLayout}>
      <section className={styles.wizardMain} data-od-id="company-creation-step">
        {step === 0 ? <>
          <h2 className={styles.wizardTitle}>这家公司叫什么、在哪里工作？</h2>
          <div className={styles.fieldStack}>
            {api.mode === 'real' && <CompanyPurposeField selfEvolution={selfEvolution} canCreateOwner={canCreateOwner} onChange={selectPurpose} />}
            {existingOwner && <Link to={`/companies/${encodeURIComponent(existingOwner.id)}/mission`}>进入自进化公司使命</Link>}
            <label className={shared.formLabel}>公司名称<input autoFocus className={shared.formField} onChange={event => { setName(event.target.value); if (!idTouched) setCompanyId(slugifyCompanyId(event.target.value)); }} placeholder="例如：北辰软件" value={name} />{fieldError(errors.name)}</label>
            <label className={shared.formLabel}>公司 ID<input className={shared.formField} onChange={event => { setIdTouched(true); setCompanyId(event.target.value); }} placeholder="例如：beichen" spellCheck={false} value={companyId} /><span className={shared.formHint}>用于链接和数据隔离，默认根据名称生成。</span>{fieldError(errors.id)}</label>
            {!selfEvolution && <label className={shared.formLabel}>工作区目录<input className={shared.formField} onChange={event => setWorkspaceRoot(event.target.value)} placeholder="例如：D:\Projects\beichen" spellCheck={false} value={workspaceRoot} /><span className={shared.formHint}>员工只能在这个目录里读写代码和文件。</span>{fieldError(errors.root)}</label>}
          </div>
        </> : null}

        {step === 1 ? <>
          <h2 className={styles.wizardTitle}>组建团队</h2>
          <p className={styles.wizardLead}>默认是一支四人小队：规划、后端、前端、独立验收。可以改名、换模型、调整汇报关系，创建后也能随时修改。</p>
          <RosterEditor api={api} onChange={setRoster} roster={roster} />
          {showErrors && rosterStepInvalid ? <p className={shared.formError} role="alert">{roster.length === 0 ? '至少需要一名员工。' : '请补全每名员工的姓名、岗位和模型配置。'}</p> : null}
        </> : null}

        {step === 2 ? <>
          <h2 className={styles.wizardTitle}>确认并创建</h2>
          <div className={shared.detailRows}>
            <Row label="公司名称">{name.trim() || '未填写'}</Row>
            {selfEvolution && <Row label="公司用途">Polis 自进化公司</Row>}
            <Row label="公司 ID" mono>{companyId.trim() || '未填写'}</Row>
            {selfEvolution ? <Row label="源码">当前 Polis 版本的隔离副本</Row> : <Row label="工作区" mono>{workspaceRoot.trim() || '未填写'}</Row>}
            <Row label="团队">{roster.length} 名员工</Row>
          </div>
          <h3 className={styles.subTitle}>创建之后</h3>
          <ol className={styles.nextSteps}>
            <li><span>1</span>公司创建后处于待启动状态。</li>
            <li><span>2</span>{selfEvolution ? '在「使命」里开启全自动自进化。' : '在公司总览里给团队一个使命，员工会自己拆解任务、分工协作。'}</li>
            <li><span>3</span>在公司设置里配置模型、技能与 MCP。</li>
          </ol>
          {createCompany.isError ? <p className={shared.formError} role="alert">创建失败：{labelErrorMessage(createCompany.error.message)}</p> : null}
        </> : null}

        <div className={styles.wizardNav}>
          {step > 0 ? <button className={styles.backButton} disabled={createCompany.isPending} onClick={() => setStep((step - 1) as WizardStep)} type="button"><ArrowLeft aria-hidden="true" size={15} />上一步</button> : <span />}
          {step < 2
            ? <button className={shared.commandButton} onClick={() => goTo((step + 1) as WizardStep)} type="button">下一步<ArrowRight aria-hidden="true" size={15} /></button>
            : <button className={shared.commandButton} disabled={createCompany.isPending} onClick={() => { void submit(); }} type="button">{createCompany.isPending ? '正在创建…' : '创建公司'}<ArrowRight aria-hidden="true" size={15} /></button>}
        </div>
      </section>

      <aside aria-label="预览" className={styles.preview}>
        <span className={styles.previewLabel}>预览</span>
        <div className={styles.previewCompany}>
          <span aria-hidden="true" className={styles.companyMark}>{name.trim() === '' ? '?' : employeeInitial(name)}</span>
          <div className={styles.companyName}><strong>{name.trim() || '未命名公司'}</strong><span>{companyId.trim() || 'company-id'}</span></div>
        </div>
        <p className={styles.previewPath}><FolderOpen aria-hidden="true" size={14} />{selfEvolution ? '当前 Polis 版本的隔离副本' : workspaceRoot.trim() || '尚未选择工作区'}</p>
        <ul className={styles.previewTeam}>
          {roster.map(member => <li data-standby={member.standby === true} key={member.id}>
            <EmployeeAvatar employee={{employeeId: member.id, displayName: member.displayName || '?'}} size="sm" />
            <span className={styles.previewMember}><strong>{member.displayName.trim() || '未命名'}</strong><small>{labelRole(member.role.trim()) || '岗位未填'}{member.standby === true ? ' · 待命' : ''}</small></span>
            {employeeInvalid(member) ? <span className={styles.previewWarn}>需补全</span> : null}
          </li>)}
        </ul>
      </aside>
    </div>
  </div>;
}

/* ==================================================================================== */
/* Group resources                                                                        */
/* ==================================================================================== */

export function GroupResourcesPage({api}: Readonly<{api: WorkbenchApi}>) {
  const {list, entries} = useGroupCompanies(api);
  if (list.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="集团 / 资源" title="集团资源" /><QueryState label="正在读取各公司用量" query={list} /></div>;

  const totals = groupTotals(entries);
  const maxCalls = Math.max(1, ...entries.map(entry => toNumber(entry.overview?.resources.toolCallsUsed)));

  return <div className={shared.viewStack} data-od-id="group-resources-view">
    <PageHeader eyebrow="集团 / 资源" meta={`${entries.length} 家公司`} title="集团资源" />
    <KpiStrip items={[
      {label: '工具调用', value: String(totals.toolCalls), hint: '各公司合计', icon: Wrench},
      {label: '花费', value: formatMoneyTotals(totals.money), hint: '已上报部分', icon: Coins},
      {label: 'AI 员工', value: String(totals.employees), hint: `${totals.working} 人在工作`, icon: UsersRound, tone: totals.working > 0 ? 'live' : undefined},
      {label: '成果', value: String(totals.artifacts), icon: FileCheck2},
    ]} />
    <Panel meta="每家公司的数据单独计算，互不混合" title="各公司用量">
      {entries.length === 0 ? <EmptyNote>还没有公司。</EmptyNote> : <div className={styles.usageTable} role="table">
        <div className={styles.usageHead} role="row">
          <span role="columnheader">公司</span><span role="columnheader">员工</span><span role="columnheader">工具调用</span><span role="columnheader">花费</span><span role="columnheader">成果</span><span role="columnheader">状态</span>
        </div>
        {entries.map(({company, overview}) => {
          const calls = toNumber(overview?.resources.toolCallsUsed);
          const limit = toNumber(overview?.resources.toolCallsLimit);
          const money = overview === undefined ? null : moneyOf(overview);
          return <Link className={styles.usageRow} key={company.id} role="row" to={`/companies/${company.id}/resources`}>
            <span className={styles.usageCompany} role="cell"><span aria-hidden="true" className={styles.companyMarkSmall}>{employeeInitial(company.name)}</span><span><strong>{company.name}</strong><small>{company.workspaceRoot}</small></span></span>
            <span role="cell">{overview?.employees.length ?? company.roster.length}<small className={styles.cellHint}>{workingCount(overview) > 0 ? ` · ${workingCount(overview)} 在工作` : ''}</small></span>
            <span className={styles.usageCalls} role="cell"><span className={styles.usageBar}><span style={{width: `${Math.round((calls / maxCalls) * 100)}%`}} /></span><span>{overview === undefined ? '—' : limit > 0 ? `${calls}/${limit}` : calls}</span></span>
            <span role="cell">{money === null ? '—' : `${currencySymbol(money.currency)}${money.value.toFixed(2)}`}</span>
            <span role="cell">{overview?.artifacts.length ?? '—'}</span>
            <span role="cell"><StatusBadge compact label={company.state === 'active' ? '运行中' : '已归档'} tone={company.state === 'active' ? 'success' : 'neutral'} /></span>
          </Link>;
        })}
      </div>}
    </Panel>
  </div>;
}

/* ==================================================================================== */
/* Group settings                                                                         */
/* ==================================================================================== */

type SettingsTab = 'runtime' | 'capabilities' | 'safety';

const READINESS_LABEL: Readonly<Record<string, string>> = {
  ready: '已就绪', not_required: '无需认证', configured: '已配置', missing: '缺少配置', invalid: '配置无效', restart_required: '需要重启',
  unavailable: '不可用', deferred: '未检查', not_applicable: '不适用', reported: '已上报',
};

function readinessLabel(value: string): string {
  return READINESS_LABEL[value] ?? labelDisplayValue(value);
}

function isReady(value: RuntimeReadiness): boolean {
  return value === 'ready' || value === 'configured' || value === 'not_required' || value === 'not_applicable';
}

export function GroupSettingsPage({api, companyId}: GroupPageProps) {
  const query = useRuntimeSettings(api, companyId);
  const catalogQuery = useCapabilityCatalog(api, companyId);
  const roster = useCompanyList(api).data?.find(company => company.id === companyId)?.roster ?? [];
  const [tab, setTab] = useState<SettingsTab>('runtime');
  if (query.data === undefined) return <div className={shared.viewStack}><PageHeader eyebrow="集团 / 设置" title="集团设置" /><QueryState label="正在读取运行时" query={query} /></div>;

  const runtime = query.data;
  const ready = isReady(runtime.runtimeReadiness);
  return <div className={shared.viewStack} data-od-id="group-settings-view">
    <PageHeader actions={<StatusBadge label={ready ? '运行时就绪' : readinessLabel(runtime.runtimeReadiness)} tone={ready ? 'success' : 'warning'} />} eyebrow="集团 / 设置" title="集团设置" />
    <Tabs active={tab} onChange={setTab} tabs={[{id: 'runtime', label: '运行时'}, {id: 'capabilities', label: '技能 / MCP'}, {id: 'safety', label: '安全保障'}]} />
    {tab === 'runtime' ? <RuntimeOverview runtime={runtime} /> : null}
    {tab === 'capabilities' ? <CapabilityCatalogPanel api={api} companyId={companyId} key={companyId + roster.map(member => member.id).join(',')} query={catalogQuery} roster={roster} /> : null}
    {tab === 'safety' ? <SafetyOverview runtime={runtime} /> : null}
  </div>;
}

function RuntimeOverview({runtime}: Readonly<{runtime: RuntimeSettingsView}>) {
  const services: ReadonlyArray<Readonly<{label: string; status: RuntimeReadiness; icon: LucideIcon}>> = [
    {label: '模型认证', status: runtime.authReadiness, icon: KeyRound},
    {label: 'PostgreSQL', status: runtime.postgresqlStatus, icon: Database},
    {label: '产物存储（CAS）', status: runtime.casStatus, icon: HardDrive},
    {label: '事件流', status: runtime.eventStreamStatus, icon: Radio},
  ];
  return <>
    <section className={styles.modelCard}>
      <span aria-hidden="true" className={styles.modelIcon}><Cpu size={22} /></span>
      <div className={styles.modelText}>
        <span>默认模型</span>
        <strong>{runtime.model || '未配置'}</strong>
        <small>{[runtime.provider, runtime.effort === '' ? null : `推理强度 ${runtime.effort}`, runtime.workerMode].filter(Boolean).join(' · ')}</small>
      </div>
      <div className={styles.modelMeta}>
        <span>运行时版本</span>
        <code>{labelDisplayValue(runtime.runtimeVersion)}</code>
      </div>
    </section>
    <div className={styles.serviceGrid}>
      {services.map(service => <div className={styles.service} data-ready={isReady(service.status)} key={service.label}>
        <span aria-hidden="true" className={styles.serviceIcon}><service.icon size={18} /></span>
        <div><strong>{service.label}</strong><span>{readinessLabel(service.status)}</span></div>
        <span aria-hidden="true" className={styles.serviceDot} />
      </div>)}
    </div>
    <Panel title="运行配置">
      <div className={shared.detailRows}>
        <Row label="提供方">{runtime.provider}</Row>
        <Row label="配置档案" mono>{runtime.profile || '—'}</Row>
        <Row label="工具面资格">{labelDisplayValue(runtime.productSurfaceQualification)}</Row>
        <Row label="工作区" mono>{runtime.workspaceRoot}</Row>
      </div>
    </Panel>
  </>;
}

function SafetyOverview({runtime}: Readonly<{runtime: RuntimeSettingsView}>) {
  const guarantees: ReadonlyArray<Readonly<{icon: LucideIcon; title: string; detail: string}>> = [
    {icon: KeyRound, title: '凭据不离开本机', detail: '数据库和模型凭据只保存在本机运行时里，界面只显示是否就绪。'},
    {icon: Network, title: '公司之间相互隔离', detail: '每家公司的责任、产物和用量单独存放，集团视图只做汇总。'},
    {icon: Wrench, title: '工具权限受控', detail: `员工只能使用经过资格认证的工具。当前工具面：${labelDisplayValue(runtime.productSurfaceQualification)}。`},
    {icon: Lock, title: '对外动作需要授权', detail: '对外通知（QQ、Webhook）需要单独授权和资格验证，默认关闭。'},
  ];
  return <ul className={styles.guarantees}>
    {guarantees.map(item => <li key={item.title}>
      <span aria-hidden="true" className={styles.guaranteeIcon}><item.icon size={18} /></span>
      <strong>{item.title}</strong>
      <p>{item.detail}</p>
    </li>)}
  </ul>;
}
