import type {EmployeeDraft} from './workbench';

export function evolutionRoster(roster: ReadonlyArray<EmployeeDraft>): ReadonlyArray<EmployeeDraft> {
  return roster.map(employee => employee.id === 'emp-backend' || employee.id === 'emp-frontend'
    ? {...employee, managerId: 'emp-planning'} : employee);
}

export type MaintenanceEvidence = Readonly<{
  baseCommit: string;
  candidateCommit: string;
  diff: string;
  testEvidence: string;
  passed: boolean;
}>;

export type MaintenanceCase = Readonly<{
  id: string;
  companyId: string;
  title: string;
  description: string;
  category: string;
  status: 'queued' | 'candidate' | 'verification_failed' | 'approved' | 'rejected' | 'no_change' | 'failed';
  isEvolution?: boolean;
  occurrences: number;
  missionId: string;
  managerName?: string;
  missionState: string;
  taskState: string;
  autoAttemptStatus?: string;
  autoAttemptReason?: string;
  autoAttemptAt?: string | null;
  trialStatus?: '' | 'testing' | 'promoted' | 'failed';
  trialReason?: string;
  inspectionSummary?: string;
  updatedAt?: string;
  evidence: MaintenanceEvidence;
}>;

export type MaintenanceQueue = Readonly<{
  groupRuntime?: string;
  githubStatus?: string;
  configured: boolean;
  readiness: string;
  autoDispatch: AutoDispatchPolicy;
  evolution?: EvolutionState;
  cases: ReadonlyArray<MaintenanceCase>;
}>;

export type EvolutionState = Readonly<{
  enabled: boolean;
  baseCommit?: string;
  baseCaseId?: string;
  pendingCaseId?: string;
  nextAttemptAt?: string | null;
  failures: number;
  latestReason?: string;
}>;

export type AutoDispatchPolicy = Readonly<{
  enabled: boolean;
  latestCaseId?: string;
  latestState?: string;
  latestMessage?: string;
  latestAttemptAt?: string | null;
}>;

export type CreateMaintenanceRequest = Readonly<{companyId: string; requestId: string; title: string; description: string}>;
export type MaintenanceCaseScope = Readonly<{companyId: string; caseId: string}>;
export type StartMaintenanceRequest = MaintenanceCaseScope & Readonly<{requestId: string}>;
export type ApproveMaintenanceRequest = StartMaintenanceRequest & Readonly<{candidateCommit: string}>;
export type SetMaintenancePolicyRequest = Readonly<{companyId: string; enabled: boolean; requestId: string}>;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

export function parseMaintenanceCase(value: unknown, companyId: string, caseId?: string): MaintenanceCase {
  if (!isRecord(value) || typeof value.id !== 'string' || !/^[a-zA-Z0-9_-]{1,80}$/.test(value.id) ||
      value.companyId !== companyId || (caseId !== undefined && value.id !== caseId) ||
      typeof value.title !== 'string' || typeof value.description !== 'string' ||
      typeof value.category !== 'string' || typeof value.missionId !== 'string' ||
      typeof value.missionState !== 'string' || typeof value.taskState !== 'string' ||
      typeof value.occurrences !== 'number' || !Number.isSafeInteger(value.occurrences) || value.occurrences < 1 ||
      !['queued', 'candidate', 'verification_failed', 'approved', 'rejected', 'no_change', 'failed'].includes(String(value.status)) ||
      (value.isEvolution !== undefined && typeof value.isEvolution !== 'boolean') ||
      (value.autoAttemptStatus !== undefined && typeof value.autoAttemptStatus !== 'string') ||
      (value.autoAttemptReason !== undefined && typeof value.autoAttemptReason !== 'string') ||
      (value.autoAttemptAt != null && typeof value.autoAttemptAt !== 'string') ||
      (value.trialStatus !== undefined && !['', 'testing', 'promoted', 'failed'].includes(String(value.trialStatus))) ||
      (value.trialReason !== undefined && typeof value.trialReason !== 'string') ||
      (value.inspectionSummary !== undefined && typeof value.inspectionSummary !== 'string') ||
      (value.updatedAt !== undefined && typeof value.updatedAt !== 'string') ||
      !isRecord(value.evidence) || typeof value.evidence.baseCommit !== 'string' ||
      typeof value.evidence.candidateCommit !== 'string' || typeof value.evidence.diff !== 'string' ||
      typeof value.evidence.testEvidence !== 'string' || typeof value.evidence.passed !== 'boolean') {
    throw new Error('维修工单数据不完整，请刷新后重试');
  }
  return value as MaintenanceCase;
}

export function parseMaintenanceQueue(value: unknown, companyId: string): MaintenanceQueue {
  if (!isRecord(value) || typeof value.configured !== 'boolean' || typeof value.readiness !== 'string' || !Array.isArray(value.cases)) {
    throw new Error('维修队列数据不完整，请刷新后重试');
  }
  return {
    groupRuntime: typeof value.groupRuntime === 'string' ? value.groupRuntime : undefined,
    githubStatus: typeof value.githubStatus === 'string' ? value.githubStatus : undefined,
    configured: value.configured, readiness: value.readiness, autoDispatch: parseAutoDispatch(value.autoDispatch),
    evolution: value.evolution === undefined ? undefined : parseEvolutionState(value.evolution),
    cases: value.cases.map(item => parseMaintenanceCase(item, companyId)),
  };
}

export function parseEvolutionState(value: unknown): EvolutionState {
  if (!isRecord(value) || typeof value.enabled !== 'boolean' || !Number.isSafeInteger(value.failures) ||
      ['baseCommit', 'baseCaseId', 'pendingCaseId', 'latestReason'].some(key => value[key] !== undefined && typeof value[key] !== 'string') ||
      (value.nextAttemptAt != null && typeof value.nextAttemptAt !== 'string')) {
    throw new Error('自进化状态不完整，请刷新后重试');
  }
  return value as EvolutionState;
}

export function parseAutoDispatch(value: unknown): AutoDispatchPolicy {
  if (!isRecord(value) || typeof value.enabled !== 'boolean' ||
      ['latestCaseId', 'latestState', 'latestMessage'].some(key => value[key] !== undefined && typeof value[key] !== 'string') ||
      (value.latestAttemptAt != null && typeof value.latestAttemptAt !== 'string')) {
    throw new Error('自动派工设置不完整，请刷新后重试');
  }
  return value as AutoDispatchPolicy;
}
