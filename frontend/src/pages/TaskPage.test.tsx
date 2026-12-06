import {Children, isValidElement, type ReactNode} from 'react';
import {renderToStaticMarkup} from 'react-dom/server';
import {beforeEach, describe, expect, it, vi} from 'vitest';
import type {WorkbenchApi} from '../data/workbench-api';
import type {TaskSummary} from '../domain/workbench';
import {TaskPage} from './TeamPages';

const {overviewQuery, state} = vi.hoisted(() => ({
  overviewQuery: vi.fn(),
  state: {cursor: 0, values: [] as unknown[]},
}));

vi.mock('../data/workbench-query', async importOriginal => ({
  ...await importOriginal<typeof import('../data/workbench-query')>(),
  useCompanyOverview: overviewQuery,
}));

// Preserve TaskPage's state across renders in Vitest's Node environment.
vi.mock('react', async importOriginal => ({
  ...await importOriginal<typeof import('react')>(),
  useState: (initial: unknown) => {
    const index = state.cursor++;
    if (!(index in state.values)) state.values[index] = initial;
    return [state.values[index], (value: unknown) => { state.values[index] = value; }];
  },
}));

function task(state: TaskSummary['state'], title: string): TaskSummary {
  return {
    taskId: state, title, state, kind: 'compat', ownerEmployeeId: 'employee',
    generation: '1', contractRevisionId: null, workspaceRevision: null,
    acceptance: 'not_started', dependencyLabel: null,
  };
}

const working = task('working', '实现任务');
const completed = task('completed', '交付任务');

function setTasks(tasks: TaskSummary[]) {
  overviewQuery.mockReturnValue({data: {tasks, employees: [], artifacts: [], checkpoints: []}});
}

function renderPage() {
  state.cursor = 0;
  const tree = TaskPage({api: {} as WorkbenchApi, companyId: 'company'});
  return {tree, html: renderToStaticMarkup(tree)};
}

function findCard(node: ReactNode, taskState: TaskSummary['state']): (() => void) | undefined {
  if (!isValidElement<{children?: ReactNode; 'data-task-state'?: string; onClick?: () => void}>(node)) return;
  if (node.type === 'button' && node.props['data-task-state'] === taskState) return node.props.onClick;
  for (const child of Children.toArray(node.props.children)) {
    const click = findCard(child, taskState);
    if (click) return click;
  }
}

function columnStates(html: string) {
  return Array.from(html.matchAll(/<section [^>]*data-state="([^"]+)"/g), match => match[1]);
}

describe('TaskPage board', () => {
  beforeEach(() => {
    state.values = [];
  });

  it('renders one empty message after an empty response', () => {
    setTasks([]);
    const {html} = renderPage();
    expect(html.match(/暂无任务/g)).toHaveLength(1);
    expect(columnStates(html)).toEqual([]);
    expect(html).not.toContain('data-task-state=');
  });

  it('renders only populated columns in board order with one card per task', () => {
    setTasks([completed, working]);
    const {html} = renderPage();
    expect(columnStates(html)).toEqual(['working', 'completed']);
    expect(html.match(/实现任务/g)).toHaveLength(1);
    expect(html.match(/交付任务/g)).toHaveLength(1);
    expect(html).not.toContain('暂无');
  });

  it('opens the corresponding detail when either task card is clicked', () => {
    setTasks([working, completed]);
    for (const item of [completed, working]) {
      const click = findCard(renderPage().tree, item.state);
      expect(click).toBeTypeOf('function');
      click?.();
      const {html} = renderPage();
      expect(html).toContain(`aria-label="${item.title}" aria-modal="true"`);
      expect(html).toContain('role="dialog"');
      expect(html).toContain(`<h2>${item.title}</h2>`);
    }
  });

  it('shows a previously empty column after refreshed data assigns it a task', () => {
    setTasks([working]);
    expect(columnStates(renderPage().html)).toEqual(['working']);
    setTasks([task('ready', '新增任务'), working]);
    const {html} = renderPage();
    expect(columnStates(html)).toEqual(['ready', 'working']);
    expect(html.match(/新增任务/g)).toHaveLength(1);
  });
});
