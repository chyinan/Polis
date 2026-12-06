// pattern: Functional Core

import type {EmployeeSummary, StatusKey, StatusTone} from './workbench';

const STATUS_LABELS: Readonly<Record<StatusKey, string>> = {
  working: '工作中',
  sleeping: '休眠',
  wake_pending: '等待唤醒',
  waiting_tool: '等待工具',
  waiting_peer: '等待同事',
  waiting_external: '等待外部数据',
  waiting_quota: '等待额度',
  handover: '交接中',
  paused: '已暂停',
  lost_contact: '失去联系',
  stopped: '已停止',
};

export function employeeStatusLabel(status: StatusKey, session?: string | null): string {
  if (session === 'reconcile_required') return '会话待恢复';
  return STATUS_LABELS[status] ?? status;
}

/** Visual activity level, independent of the backend's tone. */
export type ActivityLevel = 'active' | 'waiting' | 'idle' | 'alert';

export function employeeActivity(status: StatusKey, tone: StatusTone): ActivityLevel {
  if (status === 'working') return 'active';
  if (status === 'lost_contact' || tone === 'danger') return 'alert';
  if (status === 'sleeping' || status === 'paused' || status === 'stopped') return 'idle';
  return 'waiting';
}

/** Stable hue per employee so the same person keeps the same colour everywhere. */
export function employeeHue(employeeId: string): number {
  let hash = 0;
  for (const char of employeeId) hash = (hash * 31 + (char.codePointAt(0) ?? 0)) % 360;
  return hash;
}

export function employeeInitial(displayName: string): string {
  const first = [...displayName.trim()][0];
  return first === undefined ? '?' : first.toUpperCase();
}

/** Backend status reasons are English engineering strings; show them in product language. */
const REASON_LABELS: Readonly<Record<string, string>> = {
  'no active WorkerSession': '暂无任务，休眠中',
  'WorkerSession is active or validating': '正在工作',
  'WorkerSession is stopped': '会话已停止',
  'WorkerSession is transitioning': '正在切换状态',
  'WorkerSession requires reconciliation': '需要人工核对',
};

function reasonLabel(reason: string, status: StatusKey): string {
  const trimmed = reason.trim();
  if (trimmed === '') return status === 'sleeping' ? '暂无任务，休眠中' : employeeStatusLabel(status);
  const known = REASON_LABELS[trimmed];
  if (known !== undefined) return known;
  // Unknown English diagnostics stay out of the main UI; the status label says enough.
  return /^[\x20-\x7e]+$/.test(trimmed) ? employeeStatusLabel(status) : trimmed;
}

/** One line describing what the employee is doing right now. */
export function employeeActivityLine(employee: EmployeeSummary): string {
  if (employee.currentTask !== null) return employee.currentTask.label;
  return reasonLabel(employee.status.reason, employee.status.primary);
}

/**
 * Live counters (model requests, in-flight tools) arrive as strings and may be a
 * placeholder such as "不可得" when the runtime does not report them. Returns null then.
 */
export function reportedCount(value: string | null | undefined): number | null {
  if (value === null || value === undefined || value.trim() === '') return null;
  const parsed = Number(value);
  return Number.isFinite(parsed) ? parsed : null;
}
