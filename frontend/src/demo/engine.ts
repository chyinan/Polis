// pattern: Functional Core

import type {DemoArtifact, DemoDecision, DemoEmployee, DemoEvent, DemoModelSwap, DemoScenario, DemoTask, PhaseId} from './scenario';

/*
 * Derives the whole demo screen from (scenario, playback time, human choices).
 * Pure: the player re-runs it every tick, which makes seeking backwards free.
 *
 * Gates: a `decision` or `model_swap` event stops the playback until the
 * presenter resolves it. Events after an unresolved gate are not applied.
 */

export type Resolutions = Readonly<Record<string, string>>;

export const SWAP_ACK = 'ack';
const LINK_WINDOW_SECONDS = 6;

export type EmployeeStatus = 'idle' | 'working' | 'reviewing' | 'waiting' | 'blocked' | 'swapping';
export type TaskStatus = 'todo' | 'active' | 'review' | 'done';

export type LiveEmployee = Readonly<{
  id: string;
  status: EmployeeStatus;
  taskId: string | null;
  model: string;
  epoch: number;
  lastAction: string;
}>;

export type FeedKind = 'phase' | 'note' | 'task' | 'done' | 'handoff' | 'message' | 'alert' | 'artifact' | 'review' | 'approved' | 'changes' | 'decision' | 'human' | 'swap' | 'swapped' | 'mission';

export type FeedItem = Readonly<{key: string; at: number; kind: FeedKind; actorId: string | null; text: string}>;

export type LiveLink = Readonly<{key: string; from: string; to: string; text: string; age: number; alert: boolean}>;

export type DecisionRecord = Readonly<{id: string; at: number; option: string | null}>;

export type Gate = Readonly<{kind: 'decision' | 'model_swap'; id: string; at: number}>;

export type DemoState = Readonly<{
  time: number;
  phase: PhaseId;
  employees: ReadonlyArray<LiveEmployee>;
  tasks: Readonly<Record<string, TaskStatus>>;
  feed: ReadonlyArray<FeedItem>;
  artifacts: ReadonlyArray<Readonly<{id: string; at: number}>>;
  decisions: ReadonlyArray<DecisionRecord>;
  links: ReadonlyArray<LiveLink>;
  gate: Gate | null;
  swapsDone: number;
  cost: number;
  tasksDone: number;
  done: boolean;
}>;

type MutableEmployee = {-readonly [K in keyof LiveEmployee]: LiveEmployee[K]};

function applies(event: DemoEvent, resolutions: Resolutions): boolean {
  return event.when === undefined || resolutions[event.when.decision] === event.when.option;
}

function gateOf(event: DemoEvent): Gate | null {
  if (event.kind === 'decision') return {kind: 'decision', id: event.decision, at: event.at};
  if (event.kind === 'model_swap') return {kind: 'model_swap', id: event.swap, at: event.at};
  return null;
}

/** Furthest time the playback may reach before a presenter action is needed. */
export function playbackLimit(scenario: DemoScenario, resolutions: Resolutions): number {
  for (const event of scenario.events) {
    if (!applies(event, resolutions)) continue;
    const gate = gateOf(event);
    if (gate !== null && resolutions[gate.id] === undefined) return gate.at;
  }
  return scenario.duration;
}

export function computeState(scenario: DemoScenario, time: number, resolutions: Resolutions): DemoState {
  const employees = new Map<string, MutableEmployee>(scenario.employees.map((e): [string, MutableEmployee] => [e.id, {id: e.id, status: 'idle', taskId: null, model: e.model, epoch: e.epoch, lastAction: e.focus}]));
  const tasks: Record<string, TaskStatus> = Object.fromEntries(scenario.tasks.map((t): [string, TaskStatus] => [t.id, 'todo']));
  const feed: FeedItem[] = [];
  const artifacts: Array<{id: string; at: number}> = [];
  const decisions: DecisionRecord[] = [];
  const links: LiveLink[] = [];
  let phase: PhaseId = scenario.phases[0]?.id ?? 'plan';
  let gate: Gate | null = null;
  let swapsDone = 0;
  let cost = 0;
  let tasksDone = 0;
  let done = false;

  const person = (id: string): MutableEmployee => {
    const found = employees.get(id);
    if (found === undefined) throw new Error(`demo scenario references unknown employee ${id}`);
    return found;
  };
  const resume = (employee: MutableEmployee): void => {
    employee.status = employee.taskId === null ? 'idle' : 'working';
  };
  const push = (key: string, at: number, kind: FeedKind, actorId: string | null, text: string): void => {
    feed.push({key, at, kind, actorId, text});
    if (actorId !== null) person(actorId).lastAction = text;
  };

  for (const [index, event] of scenario.events.entries()) {
    if (event.at > time) break;
    if (!applies(event, resolutions)) continue;
    const key = `e${index}`;
    cost += event.cost ?? 0;

    switch (event.kind) {
      case 'phase': {
        phase = event.phase;
        const label = scenario.phases.find(p => p.id === event.phase)?.label ?? event.phase;
        feed.push({key, at: event.at, kind: 'phase', actorId: null, text: `进入阶段：${label}`});
        break;
      }
      case 'note':
        push(key, event.at, 'note', event.by, event.text);
        break;
      case 'task_start': {
        const task = findTask(scenario, event.task);
        const owner = person(task.ownerId);
        owner.status = 'working';
        owner.taskId = task.id;
        tasks[task.id] = 'active';
        push(key, event.at, 'task', owner.id, event.text);
        break;
      }
      case 'task_done': {
        const task = findTask(scenario, event.task);
        const owner = person(task.ownerId);
        owner.status = 'idle';
        owner.taskId = null;
        tasks[task.id] = 'done';
        tasksDone += 1;
        push(key, event.at, 'done', owner.id, event.text);
        break;
      }
      case 'handoff':
      case 'message': {
        const alert = event.kind === 'message' && event.alert === true;
        const age = time - event.at;
        if (age <= LINK_WINDOW_SECONDS) links.push({key, from: event.from, to: event.to, text: event.text, age, alert});
        push(key, event.at, alert ? 'alert' : event.kind, event.from, event.text);
        break;
      }
      case 'artifact': {
        const artifact = findArtifact(scenario, event.artifact);
        artifacts.push({id: artifact.id, at: event.at});
        cost += artifact.cost;
        push(key, event.at, 'artifact', artifact.byId, event.text);
        break;
      }
      case 'review_start': {
        const task = findTask(scenario, event.task);
        const reviewer = person(event.by);
        reviewer.status = 'reviewing';
        reviewer.taskId = task.id;
        const owner = person(task.ownerId);
        owner.status = 'waiting';
        owner.taskId = task.id;
        tasks[task.id] = 'review';
        push(key, event.at, 'review', reviewer.id, event.text);
        break;
      }
      case 'review': {
        const task = findTask(scenario, event.task);
        const reviewer = person(event.by);
        reviewer.status = 'idle';
        reviewer.taskId = null;
        const owner = person(task.ownerId);
        if (event.verdict === 'changes') {
          owner.status = 'working';
          tasks[task.id] = 'active';
        }
        push(key, event.at, event.verdict === 'approved' ? 'approved' : 'changes', reviewer.id, event.text);
        break;
      }
      case 'decision': {
        const decision = findDecision(scenario, event.decision);
        const requester = person(decision.requesterId);
        const option = resolutions[decision.id] ?? null;
        decisions.push({id: decision.id, at: event.at, option});
        push(key, event.at, 'decision', requester.id, `${nameOf(scenario, requester.id)} 请你决定：${decision.title}`);
        if (option === null) {
          requester.status = 'blocked';
          gate = {kind: 'decision', id: decision.id, at: event.at};
        } else {
          const label = decision.options.find(o => o.id === option)?.label ?? option;
          feed.push({key: `${key}-r`, at: event.at, kind: 'human', actorId: null, text: `你选择了「${label}」`});
          resume(requester);
        }
        break;
      }
      case 'model_swap': {
        const swap = findSwap(scenario, event.swap);
        const employee = person(swap.employeeId);
        push(key, event.at, 'swap', employee.id, `${swap.fromModel} 服务异常，Polis 正在为 ${nameOf(scenario, employee.id)} 切换模型`);
        if (resolutions[swap.id] === undefined) {
          employee.status = 'swapping';
          gate = {kind: 'model_swap', id: swap.id, at: event.at};
        } else {
          employee.model = swap.toModel;
          employee.epoch = swap.epochTo;
          swapsDone += 1;
          resume(employee);
          push(`${key}-r`, event.at, 'swapped', employee.id, `${nameOf(scenario, employee.id)} 已切换到 ${swap.toModel}，记忆、责任与进行中任务完整交接`);
        }
        break;
      }
      case 'mission_done':
        done = true;
        for (const employee of employees.values()) {
          employee.status = 'idle';
          employee.taskId = null;
        }
        feed.push({key, at: event.at, kind: 'mission', actorId: null, text: event.text});
        break;
    }

    if (gate !== null) break;
  }

  return {
    time: gate === null ? Math.min(time, scenario.duration) : gate.at,
    phase,
    employees: scenario.employees.map(e => person(e.id)),
    tasks,
    feed: feed.reverse(),
    artifacts: artifacts.reverse(),
    decisions,
    links,
    gate,
    swapsDone,
    cost,
    tasksDone,
    done,
  };
}

/* ---- Lookups -------------------------------------------------------------- */

function findTask(scenario: DemoScenario, id: string): DemoTask {
  const task = scenario.tasks.find(t => t.id === id);
  if (task === undefined) throw new Error(`demo scenario references unknown task ${id}`);
  return task;
}

export function findArtifact(scenario: DemoScenario, id: string): DemoArtifact {
  const artifact = scenario.artifacts.find(a => a.id === id);
  if (artifact === undefined) throw new Error(`demo scenario references unknown artifact ${id}`);
  return artifact;
}

export function findDecision(scenario: DemoScenario, id: string): DemoDecision {
  const decision = scenario.decisions.find(d => d.id === id);
  if (decision === undefined) throw new Error(`demo scenario references unknown decision ${id}`);
  return decision;
}

export function findSwap(scenario: DemoScenario, id: string): DemoModelSwap {
  const swap = scenario.swaps.find(s => s.id === id);
  if (swap === undefined) throw new Error(`demo scenario references unknown model swap ${id}`);
  return swap;
}

export function findEmployee(scenario: DemoScenario, id: string): DemoEmployee {
  const employee = scenario.employees.find(e => e.id === id);
  if (employee === undefined) throw new Error(`demo scenario references unknown employee ${id}`);
  return employee;
}

export function findTaskTitle(scenario: DemoScenario, id: string | null): string | null {
  return id === null ? null : scenario.tasks.find(t => t.id === id)?.title ?? null;
}

function nameOf(scenario: DemoScenario, id: string): string {
  return findEmployee(scenario, id).name;
}

/* ---- Timeline helpers ------------------------------------------------------ */

export type TimelineMarker = Readonly<{at: number; kind: 'decision' | 'model_swap'; label: string}>;

export function timelineMarkers(scenario: DemoScenario): ReadonlyArray<TimelineMarker> {
  return scenario.events.flatMap((event): TimelineMarker[] => {
    if (event.kind === 'decision') return [{at: event.at, kind: 'decision', label: findDecision(scenario, event.decision).chapter}];
    if (event.kind === 'model_swap') {
      const swap = findSwap(scenario, event.swap);
      return [{at: event.at, kind: 'model_swap', label: swap.chapter}];
    }
    return [];
  });
}

/** Default answers for every gate before `at`, so a chapter jump lands cleanly. */
export function defaultResolutionsBefore(scenario: DemoScenario, at: number): Resolutions {
  const result: Record<string, string> = {};
  for (const event of scenario.events) {
    if (event.at >= at) break;
    if (event.kind === 'decision') {
      const decision = findDecision(scenario, event.decision);
      result[decision.id] = (decision.options.find(o => o.primary) ?? decision.options[0])?.id ?? '';
    }
    if (event.kind === 'model_swap') result[event.swap] = SWAP_ACK;
  }
  return result;
}

/* ---- Formatting ------------------------------------------------------------ */

export function companyMinutes(scenario: DemoScenario, time: number): number {
  return scenario.clock.startMinutes + time * scenario.clock.minutesPerSecond;
}

export function formatClock(scenario: DemoScenario, time: number): string {
  const total = Math.floor(companyMinutes(scenario, time));
  const hours = Math.floor(total / 60) % 24;
  const minutes = total % 60;
  return `${String(hours).padStart(2, '0')}:${String(minutes).padStart(2, '0')}`;
}

export function formatElapsed(scenario: DemoScenario, time: number): string {
  const total = Math.floor(time * scenario.clock.minutesPerSecond);
  const hours = Math.floor(total / 60);
  const minutes = total % 60;
  return hours === 0 ? `${minutes} 分钟` : `${hours} 小时 ${minutes} 分`;
}

export function formatCost(value: number): string {
  return `¥${value.toFixed(2)}`;
}
