// pattern: Imperative Shell

import type {CSSProperties, ReactNode} from 'react';
import {CircleAlert, Radio, type LucideIcon} from 'lucide-react';
import {labelErrorMessage} from '../../domain/display-labels';
import shared from '../../styles/workbench.module.css';
import styles from './PageKit.module.css';

/*
 * Building blocks every workbench page uses: header, tabs, loading/error,
 * KPI strip, panels, label/value rows and the collapsed "技术信息" block.
 */

export type Tone = 'info' | 'neutral' | 'success' | 'warning' | 'danger';

export function PageHeader({eyebrow, title, meta, actions}: Readonly<{eyebrow: string; title: string; meta?: ReactNode; actions?: ReactNode}>) {
  return <div className={shared.viewHeader}>
    <div><p className={shared.eyebrow}>{eyebrow}</p><h1 className={shared.pageTitle}>{title}</h1></div>
    {meta === undefined && actions === undefined ? null : <div className={styles.headerSide}>{meta === undefined ? null : <span className={styles.headerMeta}>{meta}</span>}{actions}</div>}
  </div>;
}

export function Tabs<T extends string>({tabs, active, onChange}: Readonly<{tabs: ReadonlyArray<Readonly<{id: T; label: string; count?: number}>>; active: T; onChange: (tab: T) => void}>) {
  return <div className={shared.tabBar} role="tablist">
    {tabs.map(tab => <button aria-selected={active === tab.id} className={`${shared.tabButton} ${active === tab.id ? shared.tabButtonActive : ''}`} key={tab.id} onClick={() => onChange(tab.id)} role="tab" type="button">
      {tab.label}{tab.count === undefined ? null : <span className={styles.tabCount}>{tab.count}</span>}
    </button>)}
  </div>;
}

export function LoadingState({label}: Readonly<{label: string}>) {
  return <div className={shared.emptyState} role="status"><Radio aria-hidden="true" className={shared.loadingIcon} size={18} /><span>{label}</span></div>;
}

export function ErrorState({message, title = '数据读取失败'}: Readonly<{message: string; title?: string}>) {
  return <div className={shared.errorState} role="alert"><CircleAlert aria-hidden="true" size={18} /><div><strong>{title}</strong><p>{labelErrorMessage(message)}</p></div></div>;
}

/** Loading or error placeholder for a react-query result that has no data yet. */
export function QueryState({query, label}: Readonly<{query: Readonly<{isError: boolean; error: Error | null}>; label: string}>) {
  return query.isError && query.error !== null ? <ErrorState message={query.error.message} /> : <LoadingState label={label} />;
}

export function Panel({title, meta, actions, tone, children, className}: Readonly<{title?: string; meta?: ReactNode; actions?: ReactNode; tone?: 'alert' | 'success'; children: ReactNode; className?: string}>) {
  return <section className={className === undefined ? styles.panel : `${styles.panel} ${className}`} data-tone={tone}>
    {title === undefined ? null : <header className={styles.panelHead}><h2>{title}</h2>{meta === undefined ? null : <span className={styles.panelMeta}>{meta}</span>}{actions === undefined ? null : <div className={styles.panelActions}>{actions}</div>}</header>}
    {children}
  </section>;
}

export function EmptyNote({children}: Readonly<{children: ReactNode}>) {
  return <div className={styles.emptyNote}>{children}</div>;
}

export type KpiItem = Readonly<{label: string; value: string; hint?: string; icon?: LucideIcon; tone?: 'live' | 'alert' | 'success'; meter?: number}>;

export function KpiStrip({items}: Readonly<{items: ReadonlyArray<KpiItem>}>) {
  return <dl className={styles.kpis} style={{'--kpi-columns': items.length} as CSSProperties}>
    {items.map(item => <div className={styles.kpi} data-tone={item.tone} key={item.label}>
      <dt>{item.icon === undefined ? null : <item.icon aria-hidden="true" size={14} />}{item.label}</dt>
      <dd>{item.value}</dd>
      {item.meter === undefined ? null : <Meter value={item.meter} />}
      {item.hint === undefined ? null : <span className={styles.kpiHint}>{item.hint}</span>}
    </div>)}
  </dl>;
}

/** 0–100 usage bar; turns amber at 70 and red at 90. */
export function Meter({value}: Readonly<{value: number}>) {
  const clamped = Math.max(0, Math.min(100, value));
  return <div aria-hidden="true" className={styles.meter}><div data-level={clamped >= 90 ? 'high' : clamped >= 70 ? 'mid' : 'low'} style={{width: `${clamped}%`}} /></div>;
}

export function Row({label, children, mono = false}: Readonly<{label: string; children: ReactNode; mono?: boolean}>) {
  return <div className={shared.detailRow}><span className={shared.fieldLabel}>{label}</span><span className={mono ? shared.detailValueMono : shared.detailValue}>{children}</span></div>;
}

export function TechnicalDetails({children, label = '技术信息'}: Readonly<{children: ReactNode; label?: string}>) {
  return <details className={styles.technical}><summary>{label}</summary><div className={shared.detailRows}>{children}</div></details>;
}

/** Accessible on/off switch backed by a native checkbox. */
export function Switch({checked, onChange, label, hint, disabled = false}: Readonly<{checked: boolean; onChange: (next: boolean) => void; label: string; hint?: ReactNode; disabled?: boolean}>) {
  return <label className={styles.switchRow} data-disabled={disabled}>
    <span className={styles.switchText}><strong>{label}</strong>{hint === undefined ? null : <small>{hint}</small>}</span>
    <input checked={checked} className={styles.switchInput} disabled={disabled} onChange={event => onChange(event.target.checked)} role="switch" type="checkbox" />
    <span aria-hidden="true" className={styles.switchTrack}><span /></span>
  </label>;
}

/** Sticky bar that appears while a form has unsaved changes. */
export function SaveBar({visible, saving, onSave, onDiscard, label = '有未保存的更改', saveLabel = '保存更改', disabled = false}: Readonly<{visible: boolean; saving: boolean; onSave: () => void; onDiscard?: () => void; label?: ReactNode; saveLabel?: string; disabled?: boolean}>) {
  if (!visible) return null;
  return <div className={styles.saveBar} role="region" aria-label="保存更改">
    <span className={styles.saveBarLabel}><span aria-hidden="true" className={styles.saveBarDot} />{label}</span>
    {onDiscard === undefined ? null : <button className={styles.saveBarDiscard} disabled={saving} onClick={onDiscard} type="button">撤销</button>}
    <button className={shared.commandButton} disabled={saving || disabled} onClick={onSave} type="button">{saving ? '正在保存…' : saveLabel}</button>
  </div>;
}

