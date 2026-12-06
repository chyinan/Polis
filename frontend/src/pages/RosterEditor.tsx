import {useMemo} from 'react';
import type {WorkbenchApi} from '../data/workbench-api';
import {useEmployeeModelCatalog} from '../data/workbench-query';
import {companyDefaultModel, employeeModelGroups, savedEmployeeModel, type EmployeeModelGroup} from '../domain/employee-model-options';
import type {EmployeeDraft} from '../domain/workbench';
import styles from '../styles/workbench.module.css';

type Props = Readonly<{
  api: WorkbenchApi;
  companyId?: string;
  roster: ReadonlyArray<EmployeeDraft>;
  onChange: (next: ReadonlyArray<EmployeeDraft>) => void;
  disabled?: boolean;
}>;

export function RosterEditor({api, companyId, roster, onChange, disabled}: Props) {
  const catalog = useEmployeeModelCatalog(api, companyId);
  const groups = useMemo(() => employeeModelGroups(catalog.data), [catalog.data]);
  const unavailable = groups.filter(group => group.unavailable);
  const empty = catalog.isSuccess && !groups.some(group => group.options.length > 0) && unavailable.length === 0;
  const defaultLabel = api.mode === 'simulated' ? '模拟执行' : catalog.data?.defaultModel && catalog.data.defaultModel !== 'deterministic/fake'
    ? `跟随公司默认（${catalog.data.defaultModel}）` : '跟随公司默认';
  function edit(id: string, changes: Partial<EmployeeDraft>) {
    onChange(roster.map(member => member.id === id ? {...member, ...changes} : member));
  }

  function remove(member: EmployeeDraft) {
    onChange(roster.filter(other => other.id !== member.id).map(other =>
      other.managerId === member.id ? {...other, managerId: member.managerId} : other));
  }

  function canReportTo(employeeId: string, manager: EmployeeDraft) {
    let current: EmployeeDraft | undefined = manager;
    while (current) {
      if (current.id === employeeId) return false;
      const parent: string | undefined = current.managerId;
      current = parent ? roster.find(member => member.id === parent) : undefined;
    }
    return true;
  }

  return <fieldset disabled={disabled} className={styles.rosterFieldset}>
    <legend className={styles.rosterLegend}>员工编制<span className={styles.rosterCount}>{roster.length} 人</span></legend>
    <div className={styles.rosterList}>
      {api.mode === 'real' && (catalog.isFetching || catalog.isError || unavailable.length > 0 || empty) && <div className={styles.formHint} role="status">
        {catalog.isFetching ? '正在读取可用模型…' : <>
          {catalog.isError ? `模型目录读取失败：${catalog.error.message} ` : unavailable.map(group => `${group.label} · ${group.unavailable}`).join('；')}
          {empty && '当前运行环境仅提供公司默认配置。'}
          <button type="button" className={styles.textButton} onClick={() => { void catalog.refetch(); }}>刷新模型</button>
        </>}
      </div>}
      {roster.map(member => <div key={member.id} className={styles.rosterCard}>
        <div className={styles.rosterFields}>
          <label className={styles.formLabel}>姓名<input className={styles.formField} maxLength={120} value={member.displayName} onChange={e => edit(member.id, {displayName: e.target.value})} /></label>
          <label className={styles.formLabel}>岗位<input className={styles.formField} maxLength={120} value={member.role} onChange={e => edit(member.id, {role: e.target.value})} /></label>
          <label className={styles.formLabel}>直属负责人<select className={styles.formField} value={member.managerId ?? ''} onChange={e => edit(member.id, {managerId: e.target.value})}>
            <option value="">直接向公司汇报</option>
            {roster.filter(other => canReportTo(member.id, other)).map(other => <option key={other.id} value={other.id}>{other.displayName}</option>)}
          </select></label>
          <EmployeeModelSelect profile={member.modelProfile} groups={groups} defaultLabel={defaultLabel} onChange={modelProfile => edit(member.id, {modelProfile})} />
        </div>
        <div className={styles.rosterFooter}>
          <label className={styles.checkboxLabel}><input type="checkbox" checked={!member.standby} onChange={e => edit(member.id, {standby: !e.target.checked})} />参与使命执行</label>
          <button className={styles.textButton} type="button" onClick={() => remove(member)}>移除员工</button>
        </div>
      </div>)}
      <button className={`${styles.commandButton} ${styles.rosterAdd}`} type="button" onClick={() => onChange([...roster, {id: 'emp-' + crypto.randomUUID(), displayName: '', role: '', modelProfile: api.mode === 'simulated' ? 'deterministic/fake' : companyDefaultModel}])}>添加员工</button>
    </div>
  </fieldset>;
}

function EmployeeModelSelect({profile, groups, defaultLabel, onChange}: Readonly<{
  profile: string; groups: ReadonlyArray<EmployeeModelGroup>; defaultLabel: string; onChange: (profile: string) => void;
}>) {
  const saved = savedEmployeeModel(profile);
  const legacy = saved === null && profile !== '' && profile !== companyDefaultModel && profile !== 'deterministic/fake';
  const selected = groups.find(group => group.provider === saved?.provider)?.options.find(option => option.model === saved?.model);
  const efforts = selected?.efforts ?? [];
  function setEffort(value: string) {
    if (saved) onChange(`${saved.provider}:${saved.model}${value ? `#${value}` : ''}`);
  }
  return <div className={styles.employeeModelFields}><label className={styles.formLabel}>模型配置
    <select className={styles.formField} value={saved !== null || legacy ? profile : companyDefaultModel} onChange={event => onChange(event.target.value)}>
      <option value={companyDefaultModel}>{defaultLabel}</option>
      {legacy && <option value={profile}>旧配置 · {profile}（跟随公司默认）</option>}
      {saved !== null && !selected && <option value={profile}>已保存 · {saved.label}</option>}
      {groups.filter(group => group.options.length > 0).map(group => <optgroup key={group.provider} label={group.label}>
        {group.options.map(option => <option key={option.model} value={saved?.provider === group.provider && saved.model === option.model ? profile : option.value}>{option.label}</option>)}
      </optgroup>)}
    </select>
  </label>
  <label className={styles.formLabel}>推理强度
    {!saved ? <select className={styles.formField} disabled><option>跟随公司</option></select>
      : efforts.length ? <select className={styles.formField} value={saved.effort} onChange={e => setEffort(e.target.value)}>
        {!efforts.includes(saved.effort) && <option value={saved.effort}>{saved.effort || '默认'}</option>}
        {efforts.map(level => <option key={level} value={level}>{level}</option>)}
      </select>
      : <input className={styles.formField} value={saved.effort} placeholder="默认" onChange={e => setEffort(e.target.value.trim())} />}
  </label></div>;
}
