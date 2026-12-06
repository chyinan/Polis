// pattern: Functional Core

import {describe, expect, it} from 'vitest';
import {computeState, defaultResolutionsBefore, formatClock, playbackLimit, SWAP_ACK, timelineMarkers} from './engine';
import {demoScenario} from './scenario';

const allResolved = {'d-budget': 'approve', 's-forge': SWAP_ACK, 'd-release': 'canary'};

describe('demo engine', () => {
  it('starts with the planning phase and nobody busy before the first task', () => {
    const state = computeState(demoScenario, 0, {});
    expect(state.phase).toBe('plan');
    expect(state.employees.every(e => e.status === 'idle')).toBe(true);
    expect(state.tasksDone).toBe(0);
  });

  it('stops at the first unresolved decision', () => {
    expect(playbackLimit(demoScenario, {})).toBe(40);
    const state = computeState(demoScenario, 120, {});
    expect(state.gate).toEqual({kind: 'decision', id: 'd-budget', at: 40});
    expect(state.time).toBe(40);
    expect(state.employees.find(e => e.id === 'forge')?.status).toBe('blocked');
    expect(state.artifacts.map(a => a.id)).toEqual(['a-plan']);
  });

  it('applies only the branch the presenter chose', () => {
    const approved = computeState(demoScenario, 45, {'d-budget': 'approve'});
    const mocked = computeState(demoScenario, 45, {'d-budget': 'mock'});
    expect(approved.cost - mocked.cost).toBeCloseTo(38);
    expect(approved.feed.some(item => item.text.includes('真实支付沙箱'))).toBe(true);
    expect(mocked.feed.some(item => item.text.includes('模拟网关'))).toBe(true);
  });

  it('holds on the model swap until acknowledged, then carries the employee over', () => {
    const resolutions = {'d-budget': 'approve'};
    expect(playbackLimit(demoScenario, resolutions)).toBe(62);
    const holding = computeState(demoScenario, 90, resolutions);
    expect(holding.gate?.kind).toBe('model_swap');
    expect(holding.employees.find(e => e.id === 'forge')?.status).toBe('swapping');

    const after = computeState(demoScenario, 70, {...resolutions, 's-forge': SWAP_ACK});
    const forge = after.employees.find(e => e.id === 'forge');
    expect(forge?.model).toBe('Nova 6');
    expect(forge?.taskId).toBe('t-api');
    expect(after.swapsDone).toBe(1);
  });

  it('finishes the mission when every gate is resolved', () => {
    const state = computeState(demoScenario, demoScenario.duration, allResolved);
    expect(state.done).toBe(true);
    expect(state.gate).toBeNull();
    expect(state.tasksDone).toBe(demoScenario.tasks.length);
    expect(state.artifacts).toHaveLength(demoScenario.artifacts.length);
    expect(state.decisions.every(d => d.option !== null)).toBe(true);
  });

  it('lists gates as timeline markers and resolves them for chapter jumps', () => {
    expect(timelineMarkers(demoScenario).map(m => m.at)).toEqual([40, 62, 114]);
    expect(defaultResolutionsBefore(demoScenario, 100)).toEqual({'d-budget': 'approve', 's-forge': SWAP_ACK});
  });

  it('maps playback seconds to the company clock', () => {
    expect(formatClock(demoScenario, 0)).toBe('09:00');
    expect(formatClock(demoScenario, 45)).toBe('10:30');
  });

  it('references only known employees, tasks and artifacts', () => {
    expect(() => computeState(demoScenario, demoScenario.duration, allResolved)).not.toThrow();
    const times = demoScenario.events.map(e => e.at);
    expect([...times].sort((a, b) => a - b)).toEqual(times);
  });
});
