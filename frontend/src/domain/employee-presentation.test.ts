// pattern: Functional Core

import {describe, expect, it} from 'vitest';
import {employeeActivity, employeeActivityLine, employeeHue, employeeInitial, employeeStatusLabel, reportedCount} from './employee-presentation';
import type {EmployeeSummary} from './workbench';

describe('employee presentation', () => {
  it('labels every status in Chinese', () => {
    expect(employeeStatusLabel('working')).toBe('工作中');
    expect(employeeStatusLabel('lost_contact')).toBe('失去联系');
  });

  it('maps status to an activity level', () => {
    expect(employeeActivity('working', 'success')).toBe('active');
    expect(employeeActivity('sleeping', 'neutral')).toBe('idle');
    expect(employeeActivity('waiting_peer', 'info')).toBe('waiting');
    expect(employeeActivity('lost_contact', 'warning')).toBe('alert');
  });

  it('gives each employee a stable hue and an initial', () => {
    expect(employeeHue('emp-backend')).toBe(employeeHue('emp-backend'));
    expect(employeeHue('emp-backend')).toBeGreaterThanOrEqual(0);
    expect(employeeHue('emp-backend')).toBeLessThan(360);
    expect(employeeInitial('backend')).toBe('B');
    expect(employeeInitial('后端工程师')).toBe('后');
    expect(employeeInitial('  ')).toBe('?');
  });

  it('translates backend status reasons and hides unknown English diagnostics', () => {
    const base = {currentTask: null, status: {primary: 'sleeping', tone: 'neutral', reason: 'no active WorkerSession'}} as unknown as EmployeeSummary;
    expect(employeeActivityLine(base)).toBe('暂无任务，休眠中');
    const unknown = {...base, status: {...base.status, primary: 'waiting_peer', reason: 'blocked on peer reply'}} as unknown as EmployeeSummary;
    expect(employeeActivityLine(unknown)).toBe('等待同事');
    const chinese = {...base, status: {...base.status, reason: '等待额度恢复'}} as unknown as EmployeeSummary;
    expect(employeeActivityLine(chinese)).toBe('等待额度恢复');
  });

  it('treats non-numeric counters as unreported', () => {
    expect(reportedCount('3')).toBe(3);
    expect(reportedCount('0')).toBe(0);
    expect(reportedCount('不可得')).toBeNull();
    expect(reportedCount(null)).toBeNull();
  });
});
