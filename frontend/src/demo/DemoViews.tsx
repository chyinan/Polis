// pattern: Imperative Shell

import {useEffect, type CSSProperties, type ReactNode} from 'react';
import {ArrowRight, Brain, Check, FileText, FlaskConical, GitPullRequest, Hand, LogOut, Play, Rocket, RotateCcw, ShieldCheck, Sparkles, X, type LucideIcon} from 'lucide-react';
import {findArtifact, findDecision, findEmployee, findTaskTitle, formatClock, formatCost, formatElapsed, type DemoState, type EmployeeStatus, type FeedItem, type LiveEmployee} from './engine';
import type {DemoArtifact, DemoDecision, DemoEmployee, DemoModelSwap, DemoScenario} from './scenario';
import styles from './demo.module.css';

/* ---- Shared bits ------------------------------------------------------------ */

const STATUS_LABEL: Record<EmployeeStatus, string> = {
  idle: '待命',
  working: '工作中',
  reviewing: '审查中',
  waiting: '等待审查',
  blocked: '等你决定',
  swapping: '切换模型',
};

const ARTIFACT_KIND: Record<DemoArtifact['kind'], Readonly<{label: string; icon: LucideIcon}>> = {
  pr: {label: '代码合并请求', icon: GitPullRequest},
  doc: {label: '文档', icon: FileText},
  test: {label: '测试报告', icon: FlaskConical},
  report: {label: '审查报告', icon: ShieldCheck},
  release: {label: '发布记录', icon: Rocket},
};

function Avatar({employee, status, size = 'md'}: Readonly<{employee: DemoEmployee; status?: EmployeeStatus; size?: 'sm' | 'md' | 'lg'}>) {
  return <span aria-hidden="true" className={styles.avatar} data-size={size} data-status={status} style={{'--hue': employee.hue} as CSSProperties}>{employee.initials}</span>;
}

function StatusPill({status}: Readonly<{status: EmployeeStatus}>) {
  return <span className={styles.statusPill} data-status={status}>{STATUS_LABEL[status]}</span>;
}

function ModelChip({model, swapped}: Readonly<{model: string; swapped: boolean}>) {
  return <span className={styles.modelChip} data-swapped={swapped}><Brain aria-hidden="true" size={12} />{model}</span>;
}

function activityLine(scenario: DemoScenario, live: LiveEmployee): string {
  const task = findTaskTitle(scenario, live.taskId);
  if (task === null) return live.lastAction;
  if (live.status === 'reviewing') return `审查：${task}`;
  if (live.status === 'waiting') return `等待审查：${task}`;
  return task;
}

function Panel({title, meta, className, children}: Readonly<{title: string; meta?: ReactNode; className?: string; children: ReactNode}>) {
  return <section className={className === undefined ? styles.panel : `${styles.panel} ${className}`}>
    <header className={styles.panelHead}><h2>{title}</h2>{meta === undefined ? null : <span className={styles.panelMeta}>{meta}</span>}</header>
    {children}
  </section>;
}

/* ---- Intro -------------------------------------------------------------------- */

type Chapter = Readonly<{at: number; label: string}>;

export function IntroScreen({scenario, chapters, onStart, onExit}: Readonly<{scenario: DemoScenario; chapters: ReadonlyArray<Chapter>; onStart: (at: number) => void; onExit: () => void}>) {
  return <div className={styles.intro}>
    <header className={styles.introTop}>
      <span className={styles.brandName}>Polis</span>
      <button className={styles.ghostButton} onClick={onExit} type="button"><LogOut aria-hidden="true" size={15} />退出演示</button>
    </header>
    <main className={styles.introMain}>
      <span className={styles.kicker}>Polis 演示</span>
      <h1 className={styles.introTitle}>{scenario.company.name}</h1>
      <p className={styles.introTagline}>{scenario.company.tagline}</p>
      <ul className={styles.introTeam}>
        {scenario.employees.map((employee, index) => <li className={styles.introMember} key={employee.id} style={{animationDelay: `${0.15 + index * 0.08}s`}}>
          <Avatar employee={employee} size="lg" />
          <strong>{employee.name}</strong>
          <span>{employee.title}</span>
        </li>)}
      </ul>
      <div className={styles.introMission}>
        <span>今天的使命</span>
        <strong>{scenario.mission.title}</strong>
        <p>{scenario.mission.goal}</p>
      </div>
      <div className={styles.introActions}>
        <button className={`${styles.primaryButton} ${styles.primaryLarge}`} onClick={() => onStart(0)} type="button"><Play aria-hidden="true" size={18} />开始演示</button>
        <p className={styles.introPromise}>全程无人值守，人只在关键决策时出场</p>
      </div>
      {chapters.length > 0 ? <nav aria-label="直接跳到" className={styles.chapters}>
        <span>直接跳到</span>
        {chapters.map(chapter => <button className={styles.chapterButton} key={chapter.at} onClick={() => onStart(chapter.at)} type="button">{chapter.label}</button>)}
      </nav> : null}
    </main>
  </div>;
}

/* ---- Live ---------------------------------------------------------------------- */

export function LiveView({scenario, state}: Readonly<{scenario: DemoScenario; state: DemoState}>) {
  const phaseIndex = scenario.phases.findIndex(p => p.id === state.phase);
  const percent = Math.round((state.tasksDone / scenario.tasks.length) * 100);
  const busy = state.employees.filter(e => e.status === 'working' || e.status === 'reviewing').length;
  const decided = state.decisions.filter(d => d.option !== null).length;

  return <div className={styles.liveGrid}>
    <section className={`${styles.panel} ${styles.missionPanel}`}>
      <div className={styles.missionHead}>
        <div className={styles.missionCopy}>
          <span className={styles.kicker}>今日使命</span>
          <h1 className={styles.missionTitle}>{scenario.mission.title}</h1>
          <p className={styles.missionGoal}>{scenario.mission.goal}</p>
        </div>
        <div className={styles.missionPercent}><strong>{percent}<small>%</small></strong><span>{state.tasksDone}/{scenario.tasks.length} 个任务</span></div>
      </div>
      <div className={styles.progressTrack}><div className={styles.progressFill} style={{width: `${percent}%`}} /></div>
      <ol className={styles.phases}>
        {scenario.phases.map((phase, index) => {
          const phaseState = state.done || index < phaseIndex ? 'done' : index === phaseIndex ? 'active' : 'todo';
          return <li data-state={phaseState} key={phase.id}><span className={styles.phaseDot}>{phaseState === 'done' ? <Check aria-hidden="true" size={12} /> : index + 1}</span>{phase.label}</li>;
        })}
      </ol>
    </section>

    <dl className={styles.kpis}>
      <Kpi label="完成任务" value={`${state.tasksDone}/${scenario.tasks.length}`} />
      <Kpi label="成果" value={String(state.artifacts.length)} />
      <Kpi label="人工决策" value={`${decided} 次`} />
      <Kpi label="模型切换" value={`${state.swapsDone} 次`} hint={state.swapsDone > 0 ? '零中断' : undefined} />
      <Kpi label="花费" value={formatCost(state.cost)} />
      <Kpi label="已运行" value={formatElapsed(scenario, state.time)} />
    </dl>

    <Panel className={styles.feedPanel} meta={`${state.feed.length} 条`} title="实时动态">
      <ol className={styles.feed}>
        {state.feed.slice(0, 40).map(item => <FeedRow item={item} key={item.key} scenario={scenario} />)}
      </ol>
    </Panel>

    <Panel className={styles.teamPanel} meta={`${busy} 人在工作`} title="团队">
      <ul className={styles.team}>
        {state.employees.map(live => {
          const employee = findEmployee(scenario, live.id);
          return <li className={styles.member} data-status={live.status} key={live.id}>
            <Avatar employee={employee} status={live.status} />
            <div className={styles.memberBody}>
              <div className={styles.memberTop}><strong>{employee.name}</strong><span>{employee.title}</span><StatusPill status={live.status} /></div>
              <p className={styles.memberTask}>{activityLine(scenario, live)}</p>
              <ModelChip model={live.model} swapped={live.model !== employee.model} />
            </div>
          </li>;
        })}
      </ul>
    </Panel>
  </div>;
}

function Kpi({label, value, hint}: Readonly<{label: string; value: string; hint?: string}>) {
  return <div className={styles.kpi}><dt>{label}</dt><dd>{value}{hint === undefined ? null : <small>{hint}</small>}</dd></div>;
}

function FeedRow({scenario, item}: Readonly<{scenario: DemoScenario; item: FeedItem}>) {
  const actor = item.actorId === null ? null : findEmployee(scenario, item.actorId);
  const Icon = item.kind === 'human' ? Hand : item.kind === 'mission' ? Rocket : Sparkles;
  return <li className={styles.feedItem} data-kind={item.kind}>
    <time className={styles.feedTime}>{formatClock(scenario, item.at)}</time>
    {actor === null ? <span className={styles.feedIcon}><Icon aria-hidden="true" size={14} /></span> : <Avatar employee={actor} size="sm" />}
    <p>{item.text}</p>
  </li>;
}

/* ---- Org ----------------------------------------------------------------------- */

const ORG_W = 1000;
const ORG_H = 560;
const ROOT = {x: 50, y: 10};

type Point = Readonly<{x: number; y: number}>;

const toCanvas = (p: Point): Point => ({x: (p.x / 100) * ORG_W, y: (p.y / 100) * ORG_H});
const toPercent = (p: Point): Point => ({x: (p.x / ORG_W) * 100, y: (p.y / ORG_H) * 100});

function treePath(from: Point, to: Point): string {
  const a = toCanvas(from);
  const b = toCanvas(to);
  const midY = (a.y + b.y) / 2;
  return `M ${a.x} ${a.y} C ${a.x} ${midY}, ${b.x} ${midY}, ${b.x} ${b.y}`;
}

function linkGeometry(from: Point, to: Point): Readonly<{path: string; label: Point}> {
  const a = toCanvas(from);
  const b = toCanvas(to);
  const dx = b.x - a.x;
  const dy = b.y - a.y;
  const bend = 0.22;
  const control = {x: (a.x + b.x) / 2 - dy * bend, y: (a.y + b.y) / 2 + dx * bend};
  const label = {x: (a.x + 2 * control.x + b.x) / 4, y: (a.y + 2 * control.y + b.y) / 4};
  return {path: `M ${a.x} ${a.y} Q ${control.x} ${control.y} ${b.x} ${b.y}`, label: toPercent(label)};
}

export function OrgView({scenario, state}: Readonly<{scenario: DemoScenario; state: DemoState}>) {
  const position = (id: string): Point => findEmployee(scenario, id).pos;
  const links = state.links.map(link => ({...link, ...linkGeometry(position(link.from), position(link.to)), opacity: Math.max(0, 1 - link.age / 6)}));

  return <Panel className={styles.orgPanel} meta="线条表示正在发生的派活与沟通" title="组织">
    <div className={styles.orgScroll}>
      <div className={styles.orgCanvas}>
        <svg aria-hidden="true" className={styles.orgLines} preserveAspectRatio="none" viewBox={`0 0 ${ORG_W} ${ORG_H}`}>
          {scenario.employees.map(employee => <path className={styles.orgTreeLine} d={treePath(employee.managerId === null ? ROOT : position(employee.managerId), employee.pos)} key={employee.id} />)}
          {links.map(link => <path className={styles.orgLink} d={link.path} data-alert={link.alert} key={link.key} style={{opacity: link.opacity}} />)}
        </svg>
        <div className={styles.orgRoot} style={{left: `${ROOT.x}%`, top: `${ROOT.y}%`}}>
          <span className={styles.orgRootMark}>{scenario.company.initials}</span>
          <div><strong>{scenario.company.name}</strong><span>{scenario.mission.title}</span></div>
        </div>
        {state.employees.map(live => {
          const employee = findEmployee(scenario, live.id);
          return <div className={styles.orgNode} data-status={live.status} key={live.id} style={{left: `${employee.pos.x}%`, top: `${employee.pos.y}%`}}>
            <div className={styles.orgNodeHead}><Avatar employee={employee} status={live.status} /><div><strong>{employee.name}</strong><span>{employee.title}</span></div></div>
            <StatusPill status={live.status} />
            <p className={styles.orgNodeTask}>{activityLine(scenario, live)}</p>
            <ModelChip model={live.model} swapped={live.model !== employee.model} />
          </div>;
        })}
        {links.map(link => <span className={styles.orgLinkLabel} data-alert={link.alert} key={`${link.key}-label`} style={{left: `${link.label.x}%`, top: `${link.label.y}%`, opacity: link.opacity}}>{link.text}</span>)}
      </div>
    </div>
  </Panel>;
}

/* ---- Artifacts ------------------------------------------------------------------- */

export function ArtifactsView({scenario, state, onOpen}: Readonly<{scenario: DemoScenario; state: DemoState; onOpen: (id: string) => void}>) {
  return <div className={styles.view}>
    <header className={styles.viewHead}>
      <h1>成果</h1>
      <p>已产出 {state.artifacts.length}/{scenario.artifacts.length} 个。每一个都能追溯到作者、审查人、用时和花费。</p>
    </header>
    {state.artifacts.length === 0 ? <div className={styles.empty}>员工完成工作后，成果会出现在这里。</div> : <div className={styles.artifactGrid}>
      {state.artifacts.map(({id}) => {
        const artifact = findArtifact(scenario, id);
        const kind = ARTIFACT_KIND[artifact.kind];
        const author = findEmployee(scenario, artifact.byId);
        const reviewer = artifact.reviewerId === null ? null : findEmployee(scenario, artifact.reviewerId);
        return <button className={styles.artifactCard} key={id} onClick={() => onOpen(id)} type="button">
          <span className={styles.artifactKind} data-kind={artifact.kind}><kind.icon aria-hidden="true" size={14} />{kind.label}</span>
          <strong className={styles.artifactTitle}>{artifact.title}</strong>
          <p className={styles.artifactSummary}>{artifact.summary}</p>
          <span className={styles.artifactStat}>{artifact.stat}</span>
          <span className={styles.artifactFoot}>
            <Avatar employee={author} size="sm" />{author.name}
            {reviewer === null ? null : <span className={styles.reviewedBy}><ShieldCheck aria-hidden="true" size={13} />{reviewer.name} 审查</span>}
            <span className={styles.artifactCost}>{formatCost(artifact.cost)} · {artifact.minutes} 分钟</span>
          </span>
        </button>;
      })}
    </div>}
  </div>;
}

export function ArtifactDrawer({scenario, artifactId, producedAt, onClose}: Readonly<{scenario: DemoScenario; artifactId: string; producedAt: number | null; onClose: () => void}>) {
  useEffect(() => {
    function onKey(event: KeyboardEvent): void {
      if (event.key === 'Escape') onClose();
    }
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [onClose]);

  const artifact = findArtifact(scenario, artifactId);
  const kind = ARTIFACT_KIND[artifact.kind];
  const author = findEmployee(scenario, artifact.byId);
  const reviewer = artifact.reviewerId === null ? null : findEmployee(scenario, artifact.reviewerId);

  return <div className={styles.drawerBackdrop} onClick={onClose}>
    <aside aria-label={artifact.title} aria-modal="true" className={styles.drawer} onClick={event => event.stopPropagation()} role="dialog">
      <header className={styles.drawerHead}>
        <div>
          <span className={styles.artifactKind} data-kind={artifact.kind}><kind.icon aria-hidden="true" size={14} />{kind.label}</span>
          <h2>{artifact.title}</h2>
        </div>
        <button aria-label="关闭" className={styles.iconButton} onClick={onClose} type="button"><X aria-hidden="true" size={18} /></button>
      </header>
      <p className={styles.drawerSummary}>{artifact.summary}</p>
      <dl className={styles.provenance}>
        <div><dt>作者</dt><dd><Avatar employee={author} size="sm" />{author.name} · {author.title}</dd></div>
        <div><dt>审查</dt><dd>{reviewer === null ? '无需审查' : <><Avatar employee={reviewer} size="sm" />{reviewer.name} · 已批准</>}</dd></div>
        <div><dt>关联任务</dt><dd>{findTaskTitle(scenario, artifact.taskId)}</dd></div>
        <div><dt>产出时间</dt><dd>{producedAt === null ? '—' : formatClock(scenario, producedAt)}</dd></div>
        <div><dt>用时</dt><dd>{artifact.minutes} 分钟</dd></div>
        <div><dt>花费</dt><dd>{formatCost(artifact.cost)}</dd></div>
        <div><dt>规模</dt><dd>{artifact.stat}</dd></div>
      </dl>
      <div className={styles.preview}>
        {artifact.preview.map((line, index) => line.kind === 'h'
          ? <h3 className={styles.previewHeading} key={index}>{line.text}</h3>
          : line.kind === 'p'
            ? <p className={styles.previewText} key={index}>{line.text}</p>
            : <div className={styles.codeLine} data-kind={line.kind} key={index}><span>{line.kind === 'add' ? '+' : line.kind === 'del' ? '−' : ' '}</span><code>{line.text}</code></div>)}
      </div>
    </aside>
  </div>;
}

/* ---- Decisions ---------------------------------------------------------------------- */

function DecisionActions({decision, onResolve}: Readonly<{decision: DemoDecision; onResolve: (decisionId: string, optionId: string) => void}>) {
  return <div className={styles.decisionActions}>
    {decision.options.map(option => <button className={option.primary === true ? styles.primaryButton : styles.secondaryButton} key={option.id} onClick={() => onResolve(decision.id, option.id)} type="button">{option.label}</button>)}
  </div>;
}

export function DecisionBanner({scenario, decision, onResolve}: Readonly<{scenario: DemoScenario; decision: DemoDecision; onResolve: (decisionId: string, optionId: string) => void}>) {
  const requester = findEmployee(scenario, decision.requesterId);
  return <div className={styles.decisionBanner} role="alert">
    <span className={styles.bannerIcon}><Hand aria-hidden="true" size={18} /></span>
    <div className={styles.bannerBody}>
      <strong>{requester.name} 需要你的决定：{decision.title}</strong>
      <p>{decision.detail}</p>
    </div>
    <DecisionActions decision={decision} onResolve={onResolve} />
  </div>;
}

export function DecisionsView({scenario, state, onResolve}: Readonly<{scenario: DemoScenario; state: DemoState; onResolve: (decisionId: string, optionId: string) => void}>) {
  return <div className={styles.view}>
    <header className={styles.viewHead}>
      <h1>人工决策</h1>
      <p>遇到超出授权的事，AI 组织会停下来等你决定。其余时间它自己运转。</p>
    </header>
    {state.decisions.length === 0 ? <div className={styles.empty}>还没有需要你决定的事。</div> : <ul className={styles.decisionList}>
      {[...state.decisions].reverse().map(record => {
        const decision = findDecision(scenario, record.id);
        const requester = findEmployee(scenario, decision.requesterId);
        const chosen = decision.options.find(option => option.id === record.option) ?? null;
        return <li className={styles.decisionCard} data-pending={chosen === null} key={record.id}>
          <div className={styles.decisionHead}>
            <Avatar employee={requester} />
            <div><strong>{decision.title}</strong><span>{requester.name} · {formatClock(scenario, record.at)}</span></div>
          </div>
          <p>{decision.detail}</p>
          <span className={styles.decisionImpact}>{decision.impact}</span>
          {chosen === null ? <DecisionActions decision={decision} onResolve={onResolve} /> : <span className={styles.decisionResult}><Check aria-hidden="true" size={14} />你选择了「{chosen.label}」</span>}
        </li>;
      })}
    </ul>}
  </div>;
}

/* ---- Moments -------------------------------------------------------------------------- */

export function ContinuityOverlay({scenario, swap, onContinue}: Readonly<{scenario: DemoScenario; swap: DemoModelSwap; onContinue: () => void}>) {
  const employee = findEmployee(scenario, swap.employeeId);
  return <div className={styles.overlay}>
    <div aria-labelledby="demo-continuity-title" aria-modal="true" className={styles.moment} role="dialog">
      <span className={styles.kicker}>连续性交接</span>
      <h2 id="demo-continuity-title">{employee.name} 换了模型，还是同一个员工</h2>
      <p className={styles.momentLead}>{swap.reason}</p>
      <div className={styles.swapModels}>
        <Avatar employee={employee} size="lg" />
        <span className={styles.modelOld}>{swap.fromModel}</span>
        <ArrowRight aria-hidden="true" size={18} />
        <span className={styles.modelNew}>{swap.toModel}</span>
      </div>
      <ul className={styles.carried}>
        {swap.carried.map((item, index) => <li key={item.label} style={{animationDelay: `${0.4 + index * 0.35}s`}}>
          <span className={styles.carriedCheck}><Check aria-hidden="true" size={13} /></span>
          <span>{item.label}</span>
          <strong>{item.value}</strong>
        </li>)}
      </ul>
      <p className={styles.momentFoot}>会话周期 #{employee.epoch} → #{swap.epochTo}。身份、记忆和责任属于员工，不属于模型。</p>
      <button autoFocus className={`${styles.primaryButton} ${styles.primaryLarge}`} onClick={onContinue} type="button">继续工作<ArrowRight aria-hidden="true" size={16} /></button>
    </div>
  </div>;
}

export function FinaleOverlay({scenario, state, onClose, onRestart, onShowArtifacts}: Readonly<{scenario: DemoScenario; state: DemoState; onClose: () => void; onRestart: () => void; onShowArtifacts: () => void}>) {
  const decided = state.decisions.filter(d => d.option !== null).length;
  return <div className={styles.overlay}>
    <div aria-labelledby="demo-finale-title" aria-modal="true" className={`${styles.moment} ${styles.finale}`} role="dialog">
      <span className={styles.finaleIcon}><Rocket aria-hidden="true" size={26} /></span>
      <span className={styles.kicker}>使命完成</span>
      <h2 id="demo-finale-title">{scenario.mission.title}</h2>
      <p className={styles.momentLead}>{scenario.company.name}的 {scenario.employees.length} 名 AI 员工用 {formatElapsed(scenario, state.time)}（公司时间）完成了这个使命。</p>
      <dl className={styles.finaleStats}>
        <div><dt>完成任务</dt><dd>{state.tasksDone}/{scenario.tasks.length}</dd></div>
        <div><dt>成果</dt><dd>{state.artifacts.length}</dd></div>
        <div><dt>人工决策</dt><dd>{decided} 次</dd></div>
        <div><dt>模型切换</dt><dd>{state.swapsDone} 次<small>零中断</small></dd></div>
        <div><dt>总花费</dt><dd>{formatCost(state.cost)}</dd></div>
      </dl>
      <div className={styles.finaleActions}>
        <button className={styles.primaryButton} onClick={onShowArtifacts} type="button">查看成果</button>
        <button className={styles.secondaryButton} onClick={onRestart} type="button"><RotateCcw aria-hidden="true" size={15} />重新演示</button>
        <button className={styles.ghostButton} onClick={onClose} type="button">关闭</button>
      </div>
    </div>
  </div>;
}
