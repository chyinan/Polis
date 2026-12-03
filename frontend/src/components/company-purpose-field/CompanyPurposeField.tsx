import shared from '../../styles/workbench.module.css';

export function CompanyPurposeField({selfEvolution, onChange, canCreateOwner, disabled = false}: Readonly<{
  selfEvolution: boolean; onChange: (dedicated: boolean) => void; canCreateOwner: boolean; disabled?: boolean;
}>) {
  return <label className={shared.formLabel}>公司用途
    <select className={shared.formField} value={selfEvolution ? 'self-evolution' : 'ordinary'} disabled={disabled}
      onChange={event => onChange(event.target.value === 'self-evolution')}>
      <option value="ordinary">普通公司</option>
      <option value="self-evolution" disabled={!canCreateOwner}>Polis 自进化公司</option>
    </select>
    {selfEvolution && <span className={shared.formHint}>这家公司持续接收问题和改进需求，验证并交付 Polis 的下一版。</span>}
  </label>;
}
