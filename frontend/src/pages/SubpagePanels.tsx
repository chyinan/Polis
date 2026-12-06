// pattern: Imperative Shell

import type {ReactNode} from 'react';
import type {CompanyOverviewView, EmployeeSummary, TaskSummary} from '../domain/workbench';
import type {WorkbenchApi} from '../data/workbench-api';
import {useArtifactDetail, useTaskWorkspace} from '../data/workbench-query';
import {formatEntityId} from '../domain/activity-presentation';
import {knownText, labelDisplayValue, labelRole} from '../domain/display-labels';
import {reportedCount} from '../domain/employee-presentation';
import {selectCheckpointForTask} from '../domain/checkpoint-projection';
import {ActivityTimeline} from '../components/activity-timeline/ActivityTimeline';
import {StatusBadge} from '../components/status-badge/StatusBadge';
import {EmptyNote, KpiStrip, Panel, Row, TechnicalDetails, type Tone} from '../components/page-kit/PageKit';
import styles from '../styles/workbench.module.css';

/*
 * Secondary tabs of the mission, task and employee pages. Only data is shown:
 * a field the backend does not report is left out instead of printed as a
 * placeholder.
 */

function Rows({children}: Readonly<{children: ReactNode}>) {
  return <div className={styles.detailRows}>{children}</div>;
}

/** A row that disappears when its value is unknown. */
function KnownRow({label, value, mono = false}: Readonly<{label: string; value: string | null | undefined; mono?: boolean}>) {
  const text = knownText(value);
  return text === null ? null : <Row label={label} mono={mono}>{text}</Row>;
}

function verdictTone(verdict: string): Tone {
  if (verdict === 'passed') return 'success';
  if (verdict === 'failed') return 'danger';
  return 'warning';
}

function qualificationTone(status: EmployeeSummary['qualification']['status']): Tone {
  if (status === 'supported') return 'success';
  if (status === 'limited') return 'warning';
  if (status === 'unsupported') return 'danger';
  return 'info';
}

function taskTone(task: TaskSummary): Tone {
  if (task.state === 'working') return 'info';
  if (task.state === 'candidate') return 'warning';
  if (task.state === 'completed') return 'success';
  if (task.state === 'blocked') return 'danger';
  return 'neutral';
}

function checkpointLabel(checkpoint: Readonly<{kind: string; qualificationState: string}> | null): string | null {
  return checkpoint === null ? null : `${checkpoint.kind} · ${labelDisplayValue(checkpoint.qualificationState)}`;
}

// ---- Mission ------------------------------------------------------------------------

export type MissionSubpageTab = 'inputs' | 'guidance' | 'deliveries';

export function MissionSubpage({overview, tab}: Readonly<{overview: CompanyOverviewView; tab: MissionSubpageTab}>) {
  const mission = overview.mission;
  if (tab === 'inputs') {
    const revision = mission.currentContractRevision;
    const contract = knownText(mission.contract);
    return <Panel title="资料">
      {contract === null && revision === null ? <EmptyNote>还没有资料。</EmptyNote> : <Rows>
        <KnownRow label="合同" mono value={contract} />
        {revision === null ? null : <Row label="合同版本" mono>{revision.revision} · {labelDisplayValue(revision.state)}</Row>}
      </Rows>}
    </Panel>;
  }
  if (tab === 'guidance') {
    const obligations = overview.obligations;
    return <Panel meta={obligations.length > 0 ? `${obligations.length} 条` : undefined} title="指导">
      {obligations.length === 0 ? <EmptyNote>还没有指导记录。</EmptyNote> : <div className={styles.recordList}>
        {obligations.map(item => <div className={styles.recordRow} key={item.obligationId}>
          <div className={styles.recordLead}><div><strong>{item.note || `责任 ${formatEntityId(item.obligationId)}`}</strong><span>负责人 {item.ownerEmployeeId}</span></div></div>
          <StatusBadge label={labelDisplayValue(item.state)} tone={item.state === 'fulfilled' ? 'success' : item.state === 'declined' ? 'danger' : 'warning'} />
        </div>)}
      </div>}
    </Panel>;
  }
  return <Panel meta={overview.artifacts.length > 0 ? `${overview.artifacts.length} 个` : undefined} title="交付">
    {overview.artifacts.length === 0 ? <EmptyNote>还没有交付物。</EmptyNote> : <div className={styles.recordList}>
      {overview.artifacts.map(artifact => <div className={styles.recordRow} key={artifact.artifactId}>
        <div className={styles.recordLead}><div><strong>{formatEntityId(artifact.artifactId)}</strong><span>{artifact.authorEmployeeId} · {artifact.bytes} · {labelDisplayValue(artifact.state)}</span></div></div>
        <StatusBadge label={labelDisplayValue(artifact.verdict)} tone={verdictTone(artifact.verdict)} />
      </div>)}
    </div>}
  </Panel>;
}

// ---- Task -----------------------------------------------------------------------------

export type TaskSubpageTab = 'jobs' | 'browser';

export function TaskSubpage({api, companyId, overview, task, tab}: Readonly<{api: WorkbenchApi; companyId: string; overview: CompanyOverviewView; task: TaskSummary | null; tab: TaskSubpageTab}>) {
  const workspaceQuery = useTaskWorkspace(api, companyId, task?.taskId ?? null);
  const artifactForTask = task === null ? null : overview.artifacts.find(item => item.taskId === task.taskId) ?? null;
  const artifactQuery = useArtifactDetail(api, companyId, artifactForTask?.artifactId ?? null);
  if (task === null) return <Panel><EmptyNote>先在看板里选择一个任务。</EmptyNote></Panel>;
  const checkpoint = selectCheckpointForTask(overview.checkpoints, task.taskId, artifactForTask);

  if (tab === 'jobs') {
    const taskEvents = overview.recentActivity.filter(event => event.subject.id === task.taskId);
    const workspace = workspaceQuery.data;
    return <section className={styles.detailGrid}>
      <Panel title="执行">
        <Rows>
          <Row label="状态">{labelDisplayValue(task.state)}</Row>
          <KnownRow label="工作区版本" mono value={task.workspaceRevision} />
          <KnownRow label="检查点" value={checkpointLabel(checkpoint)} />
          {workspace === undefined ? null : <>
            {workspace.changedFiles.length === 0 ? null : <Row label="变更文件">{workspace.changedFiles.join('、')}</Row>}
            <KnownRow label="内容预览" value={workspace.files[0]?.content} />
          </>}
        </Rows>
        {workspaceQuery.isError ? <p className={styles.formHint}>工作区读取失败：{workspaceQuery.error.message}</p> : null}
        <TechnicalDetails>
          <Row label="任务 ID" mono>{task.taskId}</Row>
          <Row label="生成代数" mono>{task.generation}</Row>
          {checkpoint === null ? null : <Row label="检查点 ID" mono>{checkpoint.checkpointId}</Row>}
          {workspace === undefined ? null : <Row label="内容指纹" mono>{workspace.digest}</Row>}
        </TechnicalDetails>
      </Panel>
      <Panel title="任务事件">
        {taskEvents.length === 0 ? <EmptyNote>这个任务还没有事件。</EmptyNote> : <ActivityTimeline compact events={taskEvents} />}
      </Panel>
    </section>;
  }

  const artifacts = overview.artifacts.filter(artifact => artifact.taskId === task.taskId);
  const detail = artifactQuery.data;
  return <section className={styles.detailGrid}>
    <Panel title="产物">
      {artifacts.length === 0 ? <EmptyNote>这个任务还没有产物。</EmptyNote> : <div className={styles.recordList}>
        {artifacts.map(artifact => <div className={styles.recordRow} key={artifact.artifactId}>
          <div className={styles.recordLead}><div><strong>{formatEntityId(artifact.artifactId)}</strong><span>{artifact.bytes}</span></div></div>
          <StatusBadge label={labelDisplayValue(artifact.verdict)} tone={verdictTone(artifact.verdict)} />
        </div>)}
      </div>}
      {detail !== undefined && detail.contentAvailable && knownText(detail.content) !== null ? <pre className={styles.formHint} style={{whiteSpace: 'pre-wrap', margin: 0}}>{detail.content}</pre> : null}
      {artifactQuery.isError ? <p className={styles.formHint}>产物读取失败：{artifactQuery.error.message}</p> : null}
    </Panel>
    <Panel title="验收">
      <Rows>
        <Row label="验收状态"><StatusBadge label={labelDisplayValue(task.acceptance)} tone={task.acceptance === 'passed' ? 'success' : task.acceptance === 'failed' ? 'danger' : 'neutral'} /></Row>
        <KnownRow label="合同版本" mono value={task.contractRevisionId} />
        <KnownRow label="检查点" value={checkpointLabel(checkpoint)} />
      </Rows>
    </Panel>
  </section>;
}

// ---- Employee ---------------------------------------------------------------------------

export type EmployeeSubpageTab = 'responsibilities' | 'collaboration' | 'memory' | 'handover' | 'tools' | 'workspace';

export function EmployeeSubpage({overview, employee, tab}: Readonly<{overview: CompanyOverviewView; employee: EmployeeSummary; tab: EmployeeSubpageTab}>) {
  const currentTask = employee.currentTask === null ? null : overview.tasks.find(task => task.taskId === employee.currentTask?.id) ?? null;
  const currentArtifact = currentTask === null ? null : overview.artifacts.find(artifact => artifact.taskId === currentTask.taskId) ?? null;
  const currentCheckpoint = currentTask === null ? null : selectCheckpointForTask(overview.checkpoints, currentTask.taskId, currentArtifact);
  const session = employee.sessionId === null ? '未启动' : labelDisplayValue(employee.sessionState);

  if (tab === 'responsibilities') {
    return <section className={styles.detailGrid}>
      <Panel title="职责">
        <Rows>
          <Row label="岗位">{labelRole(employee.role)}</Row>
          <Row label="当前任务">{employee.currentTask?.label ?? '无'}</Row>
          <KnownRow label="待处理责任" value={employee.openObligationCount} />
        </Rows>
        <TechnicalDetails>
          <Row label="员工 ID" mono>{employee.employeeId}</Row>
          <KnownRow label="岗位版本" mono value={employee.roleRevision} />
        </TechnicalDetails>
      </Panel>
      <Panel title="资格">
        <Rows>
          <Row label="状态"><StatusBadge label={labelDisplayValue(employee.qualification.status)} tone={qualificationTone(employee.qualification.status)} /></Row>
          <KnownRow label="证据" mono value={employee.qualification.evidenceId === null ? null : formatEntityId(employee.qualification.evidenceId)} />
          <KnownRow label="策略版本" mono value={employee.qualification.policyRevision} />
        </Rows>
      </Panel>
    </section>;
  }

  if (tab === 'collaboration') {
    const events = overview.recentActivity.filter(event => event.actor.id === employee.employeeId || event.subject.id === employee.employeeId);
    return <Panel title="消息与协作">
      {events.length === 0 ? <EmptyNote>还没有与这位员工相关的消息或协作。</EmptyNote> : <ActivityTimeline events={events} />}
    </Panel>;
  }

  if (tab === 'memory') {
    return <section className={styles.detailGrid}>
      <Panel title="会话">
        <Rows>
          <Row label="会话">{session}</Row>
          <KnownRow label="会话周期" mono value={employee.epoch} />
          <Row label="当前任务">{employee.currentTask?.label ?? '无'}</Row>
        </Rows>
        {employee.sessionId === null ? null : <TechnicalDetails><Row label="会话 ID" mono>{employee.sessionId}</Row></TechnicalDetails>}
      </Panel>
      <Panel title="检查点">
        {currentCheckpoint === null ? <EmptyNote>还没有检查点。员工工作时会定期保存进度，中断后可以从这里恢复。</EmptyNote> : <Rows>
          <Row label="最近检查点">{checkpointLabel(currentCheckpoint)}</Row>
        </Rows>}
        <TechnicalDetails>
          {currentCheckpoint === null ? null : <Row label="检查点 ID" mono>{currentCheckpoint.checkpointId}</Row>}
          <Row label="快照游标" mono>{formatEntityId(overview.meta.snapshotCursor)}</Row>
          <Row label="实体版本" mono>{overview.meta.entityRevision}</Row>
        </TechnicalDetails>
      </Panel>
    </section>;
  }

  if (tab === 'handover') {
    return <Panel title="交接">
      <Rows>
        <Row label="会话">{session}</Row>
        <KnownRow label="会话周期" mono value={employee.epoch} />
        <Row label="当前任务">{employee.currentTask?.label ?? '无'}</Row>
      </Rows>
      <TechnicalDetails><Row label="员工 ID" mono>{employee.employeeId}</Row></TechnicalDetails>
    </Panel>;
  }

  if (tab === 'tools') {
    const requests = reportedCount(employee.status.activeModelRequests);
    const tools = reportedCount(employee.status.inFlightTools);
    const used = knownText(employee.toolBudget.used);
    const limit = knownText(employee.toolBudget.limit);
    const remaining = knownText(employee.toolBudget.remaining);
    return <KpiStrip items={[
      {label: '模型配置', value: knownText(employee.profile) ?? '未配置'},
      {label: '进行中的请求', value: requests === null ? '—' : String(requests)},
      {label: '执行中的工具', value: tools === null ? '—' : String(tools)},
      {label: '工具调用', value: used === null ? '—' : limit === null ? `${used} 次 / 无上限` : `${used} / ${limit}`, ...(remaining === null ? {} : {hint: `剩余 ${remaining}`})},
    ]} />;
  }

  const ownedTasks = overview.tasks.filter(task => task.ownerEmployeeId === employee.employeeId);
  return <Panel meta={ownedTasks.length > 0 ? `${ownedTasks.length} 个` : undefined} title="负责的任务">
    {ownedTasks.length === 0 ? <EmptyNote>这位员工还没有负责的任务。</EmptyNote> : <div className={styles.recordList}>
      {ownedTasks.map(task => <div className={styles.recordRow} key={task.taskId}>
        <div className={styles.recordLead}><div><strong>{task.title}</strong><span>{labelDisplayValue(task.state)}{knownText(task.workspaceRevision) === null ? '' : ` · 工作区版本 ${task.workspaceRevision}`}</span></div></div>
        <StatusBadge label={labelDisplayValue(task.acceptance)} tone={taskTone(task)} />
      </div>)}
    </div>}
  </Panel>;
}
