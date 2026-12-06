// pattern: Imperative Shell

import {useCallback, useEffect, useMemo, useState, type CSSProperties} from 'react';
import {Inbox, LayoutDashboard, LogOut, Moon, Network, Package, Pause, Play, RotateCcw, Sun, type LucideIcon} from 'lucide-react';
import {computeState, defaultResolutionsBefore, findDecision, findSwap, formatClock, formatElapsed, playbackLimit, SWAP_ACK, timelineMarkers, type Resolutions, type TimelineMarker} from './engine';
import {demoScenario as scenario} from './scenario';
import {exitDemo} from './demo-entry';
import {ArtifactDrawer, ArtifactsView, ContinuityOverlay, DecisionBanner, DecisionsView, FinaleOverlay, IntroScreen, LiveView, OrgView} from './DemoViews';
import styles from './demo.module.css';

type View = 'live' | 'org' | 'artifacts' | 'decisions';
type Speed = 1 | 2 | 4;
type Theme = 'light' | 'dark';

const TICK_SECONDS = 0.1;
const SPEEDS: ReadonlyArray<Speed> = [1, 2, 4];
const MARKERS = timelineMarkers(scenario);
const CHAPTERS = MARKERS.map(marker => ({at: marker.at, label: marker.label}));
/** Chapter jumps land a few seconds early so the audience sees the lead-up. */
const CHAPTER_LEAD_SECONDS = 4;

const TABS: ReadonlyArray<Readonly<{id: View; label: string; icon: LucideIcon}>> = [
  {id: 'live', label: '实时', icon: LayoutDashboard},
  {id: 'org', label: '组织', icon: Network},
  {id: 'artifacts', label: '成果', icon: Package},
  {id: 'decisions', label: '人工决策', icon: Inbox},
];

function readTheme(): Theme {
  return window.localStorage.getItem('polis-theme') === 'light' ? 'light' : 'dark';
}

export function DemoApp() {
  const [theme, setTheme] = useState<Theme>(readTheme);
  const [started, setStarted] = useState(false);
  const [time, setTime] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState<Speed>(1);
  const [resolutions, setResolutions] = useState<Resolutions>({});
  const [view, setView] = useState<View>('live');
  const [artifactId, setArtifactId] = useState<string | null>(null);
  const [finaleClosed, setFinaleClosed] = useState(false);

  const limit = useMemo(() => playbackLimit(scenario, resolutions), [resolutions]);
  const state = useMemo(() => computeState(scenario, time, resolutions), [time, resolutions]);

  useEffect(() => {
    document.documentElement.dataset.theme = theme;
    document.documentElement.style.colorScheme = theme;
    window.localStorage.setItem('polis-theme', theme);
  }, [theme]);

  useEffect(() => {
    if (!playing) return;
    const id = window.setInterval(() => setTime(current => Math.min(current + TICK_SECONDS * speed, limit)), TICK_SECONDS * 1000);
    return () => window.clearInterval(id);
  }, [playing, speed, limit]);

  // Space toggles playback, unless a control has focus (it handles Space itself).
  useEffect(() => {
    if (!started) return;
    function onKey(event: KeyboardEvent): void {
      if (event.code !== 'Space') return;
      if (event.target instanceof Element && event.target.closest('button, input, select, textarea')) return;
      event.preventDefault();
      setPlaying(current => !current);
    }
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  }, [started]);

  const start = useCallback((at: number) => {
    setResolutions(defaultResolutionsBefore(scenario, at));
    setTime(Math.max(0, at === 0 ? 0 : at - CHAPTER_LEAD_SECONDS));
    setView('live');
    setArtifactId(null);
    setFinaleClosed(false);
    setStarted(true);
    setPlaying(true);
  }, []);

  const restart = useCallback(() => start(0), [start]);
  const closeArtifact = useCallback(() => setArtifactId(null), []);
  const resolve = useCallback((id: string, option: string) => setResolutions(current => ({...current, [id]: option})), []);

  if (!started) return <IntroScreen chapters={CHAPTERS} onExit={exitDemo} onStart={start} scenario={scenario} />;

  const pendingDecision = state.gate?.kind === 'decision' ? findDecision(scenario, state.gate.id) : null;
  const pendingSwap = state.gate?.kind === 'model_swap' ? findSwap(scenario, state.gate.id) : null;
  const producedAt = artifactId === null ? null : state.artifacts.find(a => a.id === artifactId)?.at ?? null;
  const live = playing && state.gate === null && !state.done;

  function togglePlay(): void {
    if (state.done) restart();
    else setPlaying(current => !current);
  }

  return <div className={styles.app}>
    <header className={styles.topbar}>
      <div className={styles.brand}>
        <span className={styles.brandName}>Polis</span>
        <span className={styles.brandDivider} />
        <span className={styles.companyName}>{scenario.company.name}</span>
        <span className={styles.liveBadge} data-live={live}>{state.done ? '已完成' : state.gate !== null ? '等你操作' : playing ? '实时运行' : '已暂停'}</span>
      </div>
      <nav aria-label="演示视图" className={styles.tabs}>
        {TABS.map(tab => {
          const count = tab.id === 'artifacts' ? state.artifacts.length : tab.id === 'decisions' && pendingDecision !== null ? 1 : 0;
          return <button aria-current={view === tab.id ? 'page' : undefined} className={view === tab.id ? `${styles.tab} ${styles.tabActive}` : styles.tab} key={tab.id} onClick={() => setView(tab.id)} type="button">
            <tab.icon aria-hidden="true" size={15} />{tab.label}
            {count > 0 ? <span className={styles.tabCount} data-alert={tab.id === 'decisions'}>{count}</span> : null}
          </button>;
        })}
      </nav>
      <div className={styles.topbarRight}>
        <span className={styles.clock}><small>公司时间</small><strong>{formatClock(scenario, state.time)}</strong></span>
        <button aria-label={theme === 'dark' ? '切换为浅色' : '切换为深色'} className={styles.iconButton} onClick={() => setTheme(current => current === 'dark' ? 'light' : 'dark')} type="button">{theme === 'dark' ? <Sun aria-hidden="true" size={16} /> : <Moon aria-hidden="true" size={16} />}</button>
        <button className={styles.ghostButton} onClick={exitDemo} type="button"><LogOut aria-hidden="true" size={15} />退出演示</button>
      </div>
    </header>

    <main className={styles.main}>
      {pendingDecision !== null && view !== 'decisions' ? <DecisionBanner decision={pendingDecision} onResolve={resolve} scenario={scenario} /> : null}
      {view === 'live' ? <LiveView scenario={scenario} state={state} /> : null}
      {view === 'org' ? <OrgView scenario={scenario} state={state} /> : null}
      {view === 'artifacts' ? <ArtifactsView onOpen={setArtifactId} scenario={scenario} state={state} /> : null}
      {view === 'decisions' ? <DecisionsView onResolve={resolve} scenario={scenario} state={state} /> : null}
    </main>

    <PlayerBar
      done={state.done}
      duration={scenario.duration}
      elapsed={formatElapsed(scenario, state.time)}
      markers={MARKERS}
      onRestart={restart}
      onSeek={next => setTime(Math.max(0, Math.min(next, limit)))}
      onSpeed={setSpeed}
      onToggle={togglePlay}
      playing={playing}
      speed={speed}
      time={state.time}
      waiting={state.gate !== null}
    />

    {pendingSwap !== null ? <ContinuityOverlay onContinue={() => resolve(pendingSwap.id, SWAP_ACK)} scenario={scenario} swap={pendingSwap} /> : null}
    {state.done && !finaleClosed ? <FinaleOverlay onClose={() => setFinaleClosed(true)} onRestart={restart} onShowArtifacts={() => { setFinaleClosed(true); setView('artifacts'); }} scenario={scenario} state={state} /> : null}
    {artifactId !== null ? <ArtifactDrawer artifactId={artifactId} onClose={closeArtifact} producedAt={producedAt} scenario={scenario} /> : null}
  </div>;
}

type PlayerBarProps = Readonly<{
  time: number;
  duration: number;
  elapsed: string;
  playing: boolean;
  waiting: boolean;
  done: boolean;
  speed: Speed;
  markers: ReadonlyArray<TimelineMarker>;
  onToggle: () => void;
  onRestart: () => void;
  onSeek: (time: number) => void;
  onSpeed: (speed: Speed) => void;
}>;

function PlayerBar({time, duration, elapsed, playing, waiting, done, speed, markers, onToggle, onRestart, onSeek, onSpeed}: PlayerBarProps) {
  const progress = `${(time / duration) * 100}%`;
  return <footer className={styles.player}>
    <button aria-label={done ? '重新播放' : playing ? '暂停' : '播放'} className={styles.playButton} onClick={onToggle} title="空格键 播放 / 暂停" type="button">
      {playing && !done ? <Pause aria-hidden="true" size={18} /> : <Play aria-hidden="true" size={18} />}
    </button>
    <button aria-label="从头开始" className={styles.iconButton} onClick={onRestart} title="从头开始" type="button"><RotateCcw aria-hidden="true" size={16} /></button>
    <div className={styles.timeline}>
      <input aria-label="演示进度" className={styles.scrubber} max={duration} min={0} onChange={event => onSeek(Number(event.target.value))} step={0.1} style={{'--progress': progress} as CSSProperties} type="range" value={time} />
      {markers.map(marker => <button aria-label={`跳到：${marker.label}`} className={styles.marker} data-kind={marker.kind} key={marker.at} onClick={() => onSeek(marker.at - CHAPTER_LEAD_SECONDS)} style={{left: `${(marker.at / duration) * 100}%`}} title={marker.label} type="button" />)}
    </div>
    <span className={styles.playerStatus} data-waiting={waiting}>{done ? '使命完成' : waiting ? '等你操作' : `已运行 ${elapsed}`}</span>
    <div aria-label="播放速度" className={styles.speedGroup} role="group">
      {SPEEDS.map(option => <button aria-pressed={speed === option} className={speed === option ? `${styles.speedButton} ${styles.speedButtonActive}` : styles.speedButton} key={option} onClick={() => onSpeed(option)} type="button">{option}×</button>)}
    </div>
  </footer>;
}
