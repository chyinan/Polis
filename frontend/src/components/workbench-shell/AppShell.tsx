// pattern: Imperative Shell

import {useEffect, useState, type ReactNode} from 'react';
import {NavLink, useLocation, useNavigate} from 'react-router-dom';
import {Activity, BadgeCheck, Bell, Boxes, Building2, ChevronDown, Gauge, Inbox, Landmark, Layers3, MessageSquareText, MessagesSquare, Moon, Network, Plus, Presentation, Settings, Sun, Target, UsersRound, ListChecks, type LucideIcon} from 'lucide-react';
import type {ActivityStreamStatus} from '../../data/workbench-api';
import type {DataMode, Freshness} from '../../domain/workbench';
import {labelDataMode, labelFreshness, labelRecoveryState} from '../../domain/display-labels';
import {enterDemo} from '../../demo/demo-entry';
import styles from '../../styles/workbench.module.css';

type ThemeMode = 'dark' | 'light';

type AppShellProps = Readonly<{
  children: ReactNode;
  companyId: string;
  companyName: string;
  dataMode: DataMode;
  freshness: Freshness;
  observedAt: string | null;
  recoveryState: 'operational' | 'recovery_required' | 'unknown';
  streamStatus: ActivityStreamStatus;
  /** Open items that need a human; shown as a badge on 待决事项. */
  attentionCount?: number;
}>;

type NavigationItem = Readonly<{label: string; path: string; icon: LucideIcon}>;
type NavigationGroup = Readonly<{label: string; items: ReadonlyArray<NavigationItem>}>;

const companyNavigation: ReadonlyArray<NavigationGroup> = [
  {label: '工作台', items: [
    {label: '公司总览', path: 'overview', icon: Gauge},
    {label: '使命', path: 'mission', icon: Target},
    {label: '任务', path: 'tasks', icon: ListChecks},
    {label: '员工', path: 'employees', icon: UsersRound},
    {label: '组织关系', path: 'org-chart', icon: Network},
  ]},
  {label: '运营', items: [
    {label: '活动', path: 'activity', icon: Activity},
    {label: '协作', path: 'collaboration', icon: MessagesSquare},
    {label: '运行与资源', path: 'operations', icon: Boxes},
    {label: '资源', path: 'resources', icon: Layers3},
    {label: '证据', path: 'evidence', icon: BadgeCheck},
  ]},
  {label: '治理', items: [
    {label: '待决事项', path: 'decisions', icon: Inbox},
    {label: '反馈', path: 'feedback', icon: MessageSquareText},
    {label: '通知', path: 'notifications', icon: Bell},
    {label: '设置', path: 'settings', icon: Settings},
  ]},
];

const groupNavigation: ReadonlyArray<NavigationGroup> = [
  {label: '集团', items: [
    {label: '公司总览', path: 'overview', icon: Building2},
    {label: '新建公司', path: 'new-company', icon: Plus},
    {label: '集团资源', path: 'resources', icon: Layers3},
    {label: '集团设置', path: 'settings', icon: Settings},
  ]},
];

type LiveState = Readonly<{label: string; tone: 'live' | 'pending' | 'warning' | 'idle'}>;

function liveState(streamStatus: ActivityStreamStatus, recoveryState: AppShellProps['recoveryState']): LiveState {
  if (recoveryState === 'recovery_required') return {label: '需要恢复', tone: 'warning'};
  if (streamStatus === 'open') return {label: '实时同步', tone: 'live'};
  if (streamStatus === 'connecting') return {label: '连接中', tone: 'pending'};
  if (streamStatus === 'reconnecting') return {label: '重新连接中', tone: 'warning'};
  return {label: '快照', tone: 'idle'};
}

/**
 * EventSource reconnects on its own after a dropped connection; only report
 * "reconnecting" once it has lasted long enough to matter.
 */
const RECONNECT_GRACE_MS = 8_000;

function useStableStreamStatus(status: ActivityStreamStatus): ActivityStreamStatus {
  const [stable, setStable] = useState(status);
  useEffect(() => {
    if (status !== 'reconnecting') {
      setStable(status);
      return undefined;
    }
    const timer = window.setTimeout(() => setStable('reconnecting'), RECONNECT_GRACE_MS);
    return () => window.clearTimeout(timer);
  }, [status]);
  return stable;
}

function readThemePreference(): ThemeMode {
  if (typeof window === 'undefined') return 'dark';
  return window.localStorage.getItem('polis-theme') === 'light' ? 'light' : 'dark';
}

function formatObservedAt(iso: string | null): string {
  if (iso === null) return '未同步';
  const date = new Date(iso);
  return Number.isNaN(date.getTime()) ? '未知' : new Intl.DateTimeFormat('zh-CN', {month: 'numeric', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false, timeZone: 'Asia/Shanghai'}).format(date);
}

export function AppShell({children, companyId, companyName, dataMode, freshness, observedAt, recoveryState, streamStatus, attentionCount = 0}: AppShellProps) {
  const location = useLocation();
  const navigate = useNavigate();
  const [theme, setTheme] = useState<ThemeMode>(readThemePreference);
  const [scopeOpen, setScopeOpen] = useState(false);
  const stableStreamStatus = useStableStreamStatus(streamStatus);
  const isGroupScope = location.pathname.startsWith('/group/');
  const groups = isGroupScope ? groupNavigation : companyNavigation;
  const basePath = isGroupScope ? '/group/' : `/companies/${companyId}/`;
  const currentItem = groups.flatMap(group => group.items).find(item => location.pathname.startsWith(basePath + item.path)) ?? null;

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    document.documentElement.style.colorScheme = theme;
    window.localStorage.setItem('polis-theme', theme);
  }, [theme]);

  useEffect(() => {
    if (!scopeOpen) return;
    function closeOnEscape(event: KeyboardEvent): void {
      if (event.key === 'Escape') setScopeOpen(false);
    }
    window.addEventListener('keydown', closeOnEscape);
    return () => window.removeEventListener('keydown', closeOnEscape);
  }, [scopeOpen]);

  function switchScope(nextScope: 'company' | 'group'): void {
    setScopeOpen(false);
    navigate(nextScope === 'company' ? `/companies/${companyId}/overview` : '/group/overview');
  }

  const live = liveState(stableStreamStatus, recoveryState);
  const liveTitle = `${labelDataMode(dataMode)} · ${labelFreshness(freshness)} · 更新于 ${formatObservedAt(observedAt)} · ${labelRecoveryState(recoveryState)}`;
  const ThemeIcon = theme === 'dark' ? Sun : Moon;

  return (
    <div className={styles.appShell} data-theme={theme}>
      <a className={styles.skipLink} href="#main-content">跳到主要内容</a>
      <aside className={styles.sidebar} aria-label={isGroupScope ? '集团导航' : '公司工作台导航'}>
        <div className={styles.brandBlock}>
          <span aria-hidden="true" className={styles.brandMark}><Landmark size={16} strokeWidth={2.2} /></span>
          <strong className={styles.brandName}>Polis</strong>
        </div>

        <div className={styles.scopeBlock}>
          <button aria-expanded={scopeOpen} aria-haspopup="menu" aria-label={isGroupScope ? '当前集团作用域' : '当前作用域公司'} className={styles.workspaceSelector} data-od-id="workspace-selector" onClick={() => setScopeOpen(open => !open)} type="button">
            <span className={styles.workspaceDot} />
            <span className={styles.workspaceCopy}><strong>{isGroupScope ? '集团' : companyName}</strong><small>{isGroupScope ? '跨公司视图' : 'AI 公司'}</small></span>
            <ChevronDown className={styles.icon} aria-hidden="true" size={14} />
          </button>
          {scopeOpen ? <div className={styles.scopeMenu} id="scope-menu" role="menu">
            <button className={!isGroupScope ? styles.scopeOptionActive : styles.scopeOption} onClick={() => switchScope('company')} role="menuitem" type="button"><Building2 aria-hidden="true" size={15} /><span>公司工作台<small>{companyName}</small></span></button>
            <button className={isGroupScope ? styles.scopeOptionActive : styles.scopeOption} onClick={() => switchScope('group')} role="menuitem" type="button"><Layers3 aria-hidden="true" size={15} /><span>集团总览<small>跨公司入口</small></span></button>
          </div> : null}
        </div>

        <nav className={styles.navSection} aria-label={isGroupScope ? '集团导航' : '公司工作台'}>
          {groups.map(group => <div className={styles.navGroup} key={group.label}>
            <span className={styles.navLabel}>{group.label}</span>
            <div className={styles.navList}>
              {group.items.map(item => {
                const Icon = item.icon;
                const badge = !isGroupScope && item.path === 'decisions' && attentionCount > 0 ? attentionCount : null;
                return <NavLink aria-label={badge === null ? item.label : `${item.label}（${badge} 项待处理）`} className={({isActive}) => `${styles.navButton} ${isActive ? styles.navButtonActive : ''}`} end key={item.path} to={basePath + item.path}>
                  <span className={styles.navIcon}><Icon aria-hidden="true" size={16} /></span>
                  <span>{item.label}</span>
                  {badge === null ? null : <span aria-hidden="true" className={styles.navBadge}>{badge}</span>}
                </NavLink>;
              })}
            </div>
          </div>)}
        </nav>

        <div className={styles.sidebarFooter}>
          <button className={styles.themeToggle} onClick={enterDemo} type="button">
            <Presentation className={styles.icon} aria-hidden="true" size={16} /><span>演示模式</span>
          </button>
          <button aria-label={theme === 'dark' ? '切换为浅色主题' : '切换为深色主题'} className={styles.themeToggle} onClick={() => setTheme(current => current === 'dark' ? 'light' : 'dark')} type="button">
            <ThemeIcon className={styles.icon} aria-hidden="true" size={16} /><span>{theme === 'dark' ? '浅色主题' : '深色主题'}</span>
          </button>
        </div>
      </aside>

      <div className={styles.appFrame}>
        <header className={styles.topbar}>
          <div className={styles.breadcrumbs}>
            <span>{isGroupScope ? '集团' : companyName}</span>
            {currentItem === null ? null : <><span aria-hidden="true">/</span><strong>{currentItem.label}</strong></>}
          </div>
          <div className={styles.topbarActions}>
            <span className={styles.liveIndicator} data-tone={live.tone} title={liveTitle}><span aria-hidden="true" className={styles.liveDot} />{live.label}</span>
            <span className={styles.syncTime}>更新于 {formatObservedAt(observedAt)}</span>
          </div>
        </header>
        <main className={styles.content} id="main-content">{children}</main>
      </div>
    </div>
  );
}
