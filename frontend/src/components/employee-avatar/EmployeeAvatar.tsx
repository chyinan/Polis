// pattern: Imperative Shell

import type {CSSProperties} from 'react';
import type {EmployeeSummary} from '../../domain/workbench';
import {employeeActivity, employeeHue, employeeInitial} from '../../domain/employee-presentation';
import styles from './EmployeeAvatar.module.css';

type EmployeeAvatarProps = Readonly<{
  employee: Pick<EmployeeSummary, 'employeeId' | 'displayName'> & Partial<Pick<EmployeeSummary, 'status'>>;
  size?: 'sm' | 'md' | 'lg';
}>;

/** Coloured initial with a live status dot. Colour is stable per employee id. */
export function EmployeeAvatar({employee, size = 'md'}: EmployeeAvatarProps) {
  const activity = employee.status === undefined ? undefined : employeeActivity(employee.status.primary, employee.status.tone);
  return <span aria-hidden="true" className={styles.avatar} data-activity={activity} data-size={size} style={{'--hue': employeeHue(employee.employeeId)} as CSSProperties}>
    {employeeInitial(employee.displayName)}
  </span>;
}
