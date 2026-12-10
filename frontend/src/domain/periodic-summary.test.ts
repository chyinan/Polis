// pattern: Functional Core

import {describe, expect, it} from 'vitest';
import {isPeriodicSummary} from './workbench-validation';

const summary = {
  headline: '近 24 小时：已完成 1 项，进行中 1 项，协作事项 0 项，需要关注 0 项。',
  windowStart: '2026-12-09T03:00:00Z',
  windowEnd: '2026-12-10T03:00:00Z',
  completed: [{title: '产物已通过：artifact-1', detail: '员工 emp-backend 提交的产物已通过验证。'}],
  inProgress: [{title: '进行中：实现重启', detail: '由员工 emp-backend 负责。'}],
  collaboration: [],
  attention: [],
};

describe('Periodic summary validation', () => {
  it('accepts a summary with empty categories', () => {
    expect(isPeriodicSummary(summary)).toBe(true);
  });

  it('rejects a summary whose category is null instead of an array', () => {
    expect(isPeriodicSummary({...summary, attention: null})).toBe(false);
  });

  it('rejects an item without a detail string', () => {
    expect(isPeriodicSummary({...summary, completed: [{title: 'only title'}]})).toBe(false);
  });
});
