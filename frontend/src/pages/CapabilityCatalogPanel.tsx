// pattern: Imperative Shell

import {useRef, useState, type CSSProperties, type ReactElement, type ReactNode} from 'react';
import {BookOpen, Check, Copy, FileJson, FolderOpen, Globe, Plug, Plus, Terminal, X} from 'lucide-react';
import {CommandApiError, type WorkbenchApi} from '../data/workbench-api';
import {useApproveSkill, useCapabilityCatalog, useDescribeVisibleTool, useGetMCPToolCallReceipt, useImportSkillDocument, useListMCPToolCallQualifications, useListMCPToolCallReceipts, useListVisibleResources, useListVisibleSkills, useListVisibleTools, useLoadSkill, useQualifyMCP, useReadSkillReference, useRegisterMCP, useRevokeSkill, useUpsertCapabilityBinding, useUpsertMCPToolCallQualification} from '../data/workbench-query';
import type {CapabilityCatalogView, MCPServerDefinitionView, MCPToolCallQualificationView, MCPToolCallReceiptView, SkillLoadView, SkillRevisionView, SkillSummaryPage, ToolDescriptorView, ToolSummaryPage, VisibleResourcePage} from '../domain/workbench';
import {buildSkillCandidate, findSkillManifests, formatBytes, nextRevision, normalizeSkillDocument, parseMCPConfig, referencePaths, slugId, SKILL_REFERENCE_LIMIT, type MCPCandidate, type SkillCandidate} from '../domain/capability-import';
import {employeeHue, employeeInitial} from '../domain/employee-presentation';
import {labelTransport} from '../domain/display-labels';
import {StatusBadge} from '../components/status-badge/StatusBadge';
import {EmptyNote, ErrorState, LoadingState, Panel, Switch} from '../components/page-kit/PageKit';
import shared from '../styles/workbench.module.css';
import styles from './CapabilityCatalogPanel.module.css';

/*
 * 技能 / MCP: import what already lives on this computer (skill folders, MCP client
 * configs), approve it, and hand it to employees. Debug tooling sits in a closed
 * "高级" section at the bottom.
 */

type EmployeeOption = Readonly<{id: string; label: string}>;
type Run = (action: () => Promise<void>, success: string) => Promise<void>;
type Preview =
  | Readonly<{kind: 'skills'; origin: 'folder' | 'paste'; source: string; items: ReadonlyArray<SkillCandidate>}>
  | Readonly<{kind: 'mcp'; source: string; items: ReadonlyArray<MCPCandidate>}>;
type ItemResult = Readonly<{ok: true} | {ok: false; message: string}>;

const MAX_SKILLS_PER_SCAN = 64;
const MAX_READ_BYTES = 256 * 1024;
const IS_WINDOWS = typeof navigator !== 'undefined' && /windows/i.test(navigator.userAgent);
const SKILL_LOCATIONS: ReadonlyArray<Readonly<{label: string; path: string}>> = IS_WINDOWS
  ? [{label: 'Claude Code', path: '%USERPROFILE%\\.claude\\skills'}, {label: 'Codex', path: '%USERPROFILE%\\.codex\\skills'}]
  : [{label: 'Claude Code', path: '~/.claude/skills'}, {label: 'Codex', path: '~/.codex/skills'}];
const MCP_LOCATIONS: ReadonlyArray<Readonly<{label: string; path: string}>> = IS_WINDOWS
  ? [
    {label: 'Claude Desktop', path: '%APPDATA%\\Claude\\claude_desktop_config.json'},
    {label: 'Claude Code', path: '%USERPROFILE%\\.claude.json'},
    {label: 'Cursor', path: '%USERPROFILE%\\.cursor\\mcp.json'},
    {label: 'VS Code', path: '%APPDATA%\\Code\\User\\mcp.json'},
    {label: 'Kiro', path: '%USERPROFILE%\\.kiro\\settings\\mcp.json'},
  ]
  : [
    {label: 'Claude Desktop', path: '~/Library/Application Support/Claude/claude_desktop_config.json'},
    {label: 'Claude Code', path: '~/.claude.json'},
    {label: 'Cursor', path: '~/.cursor/mcp.json'},
    {label: 'Kiro', path: '~/.kiro/settings/mcp.json'},
  ];

export function CapabilityCatalogPanel({api, companyId, query, roster}: Readonly<{roster: ReadonlyArray<{id: string; displayName: string}>; api: WorkbenchApi; companyId: string; query: ReturnType<typeof useCapabilityCatalog>}>): ReactElement {
  const employees = roster.map(member => ({id: member.id, label: member.displayName}));
  if (query.isPending) return <LoadingState label="正在读取能力库" />;
  if (query.isError) return <ErrorState message={query.error.message} title="能力库读取失败" />;
  const catalog = query.data;
  return <div className={styles.page}>
    <ImportSection api={api} catalog={catalog} companyId={companyId} />
    <LibrarySection api={api} catalog={catalog} companyId={companyId} />
    <AssignSection api={api} catalog={catalog} companyId={companyId} employees={employees} />
    <details className={styles.advanced}>
      <summary>高级：技能载入测试与工具调用审计</summary>
      <AdvancedTools api={api} catalog={catalog} companyId={companyId} employees={employees} />
    </details>
  </div>;
}

// ---- Import -------------------------------------------------------------------------------

function ImportSection({api, catalog, companyId}: Readonly<{api: WorkbenchApi; catalog: CapabilityCatalogView; companyId: string}>) {
  const importDocument = useImportSkillDocument(api, companyId);
  const approveSkill = useApproveSkill(api, companyId);
  const registerMCP = useRegisterMCP(api, companyId);
  const folderInput = useRef<HTMLInputElement | null>(null);
  const mcpInput = useRef<HTMLInputElement | null>(null);
  const [preview, setPreview] = useState<Preview | null>(null);
  const [selected, setSelected] = useState<ReadonlySet<string>>(new Set());
  const [results, setResults] = useState<Readonly<Record<string, ItemResult>>>({});
  const [busy, setBusy] = useState(false);
  const [scanning, setScanning] = useState(false);
  const [autoApprove, setAutoApprove] = useState(true);
  const [paste, setPaste] = useState<'skill' | 'mcp' | 'manual' | null>(null);
  const [pasteText, setPasteText] = useState('');
  const [manualName, setManualName] = useState('');
  const [manualTarget, setManualTarget] = useState('');
  const [notice, setNotice] = useState<Readonly<{tone: 'info' | 'danger'; text: string}> | null>(null);

  const skillExists = (packageId: string) => catalog.skills.some(skill => skill.packageId === packageId && skill.status !== 'revoked');
  const mcpExists = (id: string) => catalog.mcpServers.some(server => server.id === id);
  const selectable = (item: SkillCandidate | MCPCandidate) => item.problem === null && results[item.key]?.ok !== true && (('packageId' in item) || !mcpExists(item.id));

  function show(next: Preview) {
    setPreview(next);
    setResults({});
    setNotice(null);
    const fresh: ReadonlyArray<SkillCandidate | MCPCandidate> = next.kind === 'skills' ? next.items.filter(item => item.problem === null && !skillExists(item.packageId)) : next.items.filter(item => item.problem === null && !mcpExists(item.id));
    setSelected(new Set(fresh.map(item => item.key)));
  }

  async function onFolderPicked(files: FileList | null) {
    if (files === null || files.length === 0) return;
    setScanning(true);
    try {
      const list = Array.from(files);
      const paths = list.map(file => (file.webkitRelativePath || file.name).replace(/\\/g, '/'));
      const byPath = new Map(list.map((file, index) => [paths[index] ?? file.name, file]));
      const manifests = findSkillManifests(paths).slice(0, MAX_SKILLS_PER_SCAN);
      const readText = async (path: string, limit: number) => {
        const file = byPath.get(path);
        return file === undefined || file.size > limit ? null : file.text();
      };
      const items = await Promise.all(manifests.map(async path => {
        const references = await Promise.all(referencePaths(path, paths).map(async reference => ({
          path: reference,
          body: await readText(reference, SKILL_REFERENCE_LIMIT),
          size: byPath.get(reference)?.size ?? 0,
        })));
        return buildSkillCandidate(path, await readText(path, MAX_READ_BYTES), byPath.get(path)?.size ?? 0, paths, references);
      }));
      show({kind: 'skills', origin: 'folder', source: paths[0]?.split('/')[0] ?? '所选文件夹', items});
    } finally {
      setScanning(false);
      if (folderInput.current !== null) folderInput.current.value = '';
    }
  }

  async function onConfigPicked(files: FileList | null) {
    const file = files?.[0];
    if (file === undefined) return;
    const text = await file.text();
    if (mcpInput.current !== null) mcpInput.current.value = '';
    openMCPText(text, file.name);
  }

  function openMCPText(text: string, source: string) {
    const parsed = parseMCPConfig(text, source.replace(/\.json$/i, ''));
    if (parsed.error !== null) {
      setNotice({tone: 'danger', text: parsed.error});
      return;
    }
    show({kind: 'mcp', source, items: parsed.servers});
  }

  function parsePaste() {
    if (paste === 'skill') {
      const probe = normalizeSkillDocument(pasteText, 'pasted-skill');
      const folder = slugId(probe.name) || 'pasted-skill';
      show({kind: 'skills', origin: 'paste', source: '粘贴的内容', items: [buildSkillCandidate(`${folder}/SKILL.md`, pasteText, pasteText.length, [])]});
    } else if (paste === 'mcp') {
      openMCPText(pasteText, '粘贴的配置');
    } else if (paste === 'manual') {
      const target = manualTarget.trim();
      const entry = /^https?:\/\//i.test(target) ? {url: target} : {command: target};
      openMCPText(JSON.stringify({mcpServers: {[manualName.trim() || 'mcp']: entry}}), '手动添加');
    }
    setPaste(null);
    setPasteText('');
  }

  async function importSelected() {
    if (preview === null) return;
    setBusy(true);
    const outcome: Record<string, ItemResult> = {...results};
    const chosen = previewItems(preview).filter(item => selected.has(item.key));
    for (const item of chosen) {
      try {
        if (preview.kind === 'skills' && 'packageId' in item) {
          const revisions = catalog.skills.filter(skill => skill.packageId === item.packageId).map(skill => skill.revision);
          const saved = await importDocument.mutateAsync({
            publisherScope: 'company', packageId: item.packageId, revision: nextRevision(revisions),
            sourceRef: preview.origin === 'paste' ? 'operator-paste' : `local://${item.key}`.slice(0, 512), document: item.document,
            ...(item.scriptsPresent ? {scriptsPresent: true} : {}), ...(item.references.length > 0 ? {references: item.references} : {}), requestId: requestId('skill-import', companyId),
          });
          if (autoApprove && isRecord(saved) && typeof saved.id === 'string') await approveSkill.mutateAsync({skillId: saved.id, requestId: requestId('skill-approve', companyId)});
        } else if (!('packageId' in item)) {
          await registerMCP.mutateAsync({id: item.id, name: item.name, transport: item.transport, command: item.command, endpoint: item.endpoint, args: item.args, requestId: requestId('mcp-import', companyId)});
        }
        outcome[item.key] = {ok: true};
      } catch (error) {
        outcome[item.key] = {ok: false, message: friendlyError(error)};
      }
      setResults({...outcome});
    }
    const failed = chosen.filter(item => outcome[item.key]?.ok === false).length;
    const done = chosen.length - failed;
    setSelected(new Set());
    setBusy(false);
    setNotice(failed === 0 ? {tone: 'info', text: `已导入 ${done} 个${preview.kind === 'mcp' ? '，在下方能力库中点「检查连接」读取工具列表' : autoApprove ? '并已批准，可以分配给员工' : '，批准后才能分配给员工'}。`} : {tone: 'danger', text: `导入 ${done} 个，${failed} 个失败，原因见列表。`});
  }

  async function copyPath(path: string) {
    try {
      await navigator.clipboard.writeText(path);
      setNotice({tone: 'info', text: `已复制 ${path}，在选择窗口的地址栏粘贴即可直达。`});
    } catch {
      setNotice({tone: 'info', text: `位置：${path}`});
    }
  }

  return <section aria-label="导入技能和 MCP" className={styles.importSection}>
    <div className={styles.importGrid}>
      <article className={styles.importCard}>
        <span aria-hidden="true" className={styles.importIcon}><FolderOpen size={20} /></span>
        <div className={styles.importText}>
          <h2>从电脑导入技能</h2>
          <p>选择包含 <code>SKILL.md</code> 的文件夹，可以是整个技能目录，也可以是单个技能。</p>
        </div>
        <Locations items={SKILL_LOCATIONS} onCopy={path => { void copyPath(path); }} />
        <div className={styles.importActions}>
          <button className={shared.commandButton} disabled={scanning || busy} onClick={() => folderInput.current?.click()} type="button"><FolderOpen aria-hidden="true" size={16} />{scanning ? '正在读取…' : '选择文件夹'}</button>
          <button className={styles.secondaryButton} onClick={() => { setPaste(paste === 'skill' ? null : 'skill'); setPasteText(''); }} type="button">粘贴 SKILL.md</button>
        </div>
        <input className={styles.hiddenInput} multiple onChange={event => { void onFolderPicked(event.target.files); }} ref={element => { folderInput.current = element; element?.setAttribute('webkitdirectory', ''); }} tabIndex={-1} type="file" />
      </article>
      <article className={styles.importCard}>
        <span aria-hidden="true" className={styles.importIcon} data-variant="mcp"><Plug size={20} /></span>
        <div className={styles.importText}>
          <h2>导入 MCP 服务器</h2>
          <p>选择 Claude、Cursor、VS Code、Kiro 等应用的 MCP 配置文件，自动列出其中的服务器。</p>
        </div>
        <Locations items={MCP_LOCATIONS} onCopy={path => { void copyPath(path); }} />
        <div className={styles.importActions}>
          <button className={shared.commandButton} disabled={busy} onClick={() => mcpInput.current?.click()} type="button"><FileJson aria-hidden="true" size={16} />选择配置文件</button>
          <button className={styles.secondaryButton} onClick={() => { setPaste(paste === 'mcp' ? null : 'mcp'); setPasteText(''); }} type="button">粘贴 JSON</button>
          <button className={styles.secondaryButton} onClick={() => { setPaste(paste === 'manual' ? null : 'manual'); setManualName(''); setManualTarget(''); }} type="button"><Plus aria-hidden="true" size={14} />手动添加</button>
        </div>
        <input accept=".json,application/json" className={styles.hiddenInput} onChange={event => { void onConfigPicked(event.target.files); }} ref={mcpInput} tabIndex={-1} type="file" />
      </article>
    </div>

    {paste === null ? null : <div className={styles.pasteBox}>
      {paste === 'manual' ? <div className={styles.manualGrid}>
        <label className={styles.field}><span>名称</span><input className={shared.formField} onChange={event => setManualName(event.target.value)} placeholder="例如 github" value={manualName} /></label>
        <label className={styles.field}><span>启动命令或服务地址</span><input className={shared.formField} onChange={event => setManualTarget(event.target.value)} placeholder="npx -y @modelcontextprotocol/server-github 或 https://…/mcp" value={manualTarget} /></label>
      </div> : <label className={styles.field}>
        <span>{paste === 'skill' ? 'SKILL.md 内容' : 'MCP 配置 JSON'}</span>
        <textarea className={`${shared.formField} ${styles.pasteArea}`} onChange={event => setPasteText(event.target.value)} placeholder={paste === 'skill' ? '---\nname: my-skill\ndescription: 什么时候使用这个技能\n---\n\n技能说明…' : '{\n  "mcpServers": {\n    "github": {"command": "npx", "args": ["-y", "@modelcontextprotocol/server-github"]}\n  }\n}'} rows={8} spellCheck={false} value={pasteText} />
      </label>}
      <div className={styles.pasteActions}>
        <button className={styles.secondaryButton} onClick={() => setPaste(null)} type="button">取消</button>
        <button className={shared.commandButton} disabled={paste === 'manual' ? manualTarget.trim() === '' : pasteText.trim() === ''} onClick={parsePaste} type="button">{paste === 'manual' ? '预览' : '解析'}</button>
      </div>
    </div>}

    {notice === null ? null : <div className={styles.notice} data-tone={notice.tone} role="status">{notice.text}<button aria-label="关闭提示" className={styles.iconButton} onClick={() => setNotice(null)} type="button"><X size={14} /></button></div>}

    {preview === null ? null : <ImportPreview
      autoApprove={autoApprove} busy={busy} isExisting={item => 'packageId' in item ? skillExists(item.packageId) : mcpExists(item.id)}
      onClose={() => { setPreview(null); setResults({}); }} onImport={() => { void importSelected(); }} onToggle={(key, on) => setSelected(toggleSet(selected, key, on))}
      onToggleAll={on => setSelected(new Set(on ? previewItems(preview).filter(selectable).map(item => item.key) : []))}
      preview={preview} results={results} selectable={selectable} selected={selected} setAutoApprove={setAutoApprove} />}
  </section>;
}

function Locations({items, onCopy}: Readonly<{items: ReadonlyArray<Readonly<{label: string; path: string}>>; onCopy: (path: string) => void}>) {
  return <div className={styles.locations}>
    <span className={styles.locationsLabel}>常见位置（点击复制）</span>
    <div className={styles.locationList}>
      {items.map(item => <button className={styles.location} key={item.path} onClick={() => onCopy(item.path)} title={item.path} type="button"><strong>{item.label}</strong><code>{item.path}</code><Copy aria-hidden="true" size={12} /></button>)}
    </div>
  </div>;
}

function ImportPreview({preview, selected, results, busy, autoApprove, setAutoApprove, selectable, isExisting, onToggle, onToggleAll, onImport, onClose}: Readonly<{
  preview: Preview; selected: ReadonlySet<string>; results: Readonly<Record<string, ItemResult>>; busy: boolean; autoApprove: boolean; setAutoApprove: (next: boolean) => void;
  selectable: (item: SkillCandidate | MCPCandidate) => boolean; isExisting: (item: SkillCandidate | MCPCandidate) => boolean;
  onToggle: (key: string, on: boolean) => void; onToggleAll: (on: boolean) => void; onImport: () => void; onClose: () => void;
}>) {
  const items = previewItems(preview);
  const selectableCount = items.filter(selectable).length;
  const allOn = selectableCount > 0 && items.filter(selectable).every(item => selected.has(item.key));
  const noun = preview.kind === 'skills' ? '技能' : 'MCP 服务器';
  const title = items.length === 0 ? `「${preview.source}」里没有找到${noun}` : `在「${preview.source}」中找到 ${items.length} 个${noun}`;
  return <section aria-label="导入预览" className={styles.preview}>
    <header className={styles.previewHead}>
      <div><h3>{title}</h3>{items.length === 0 ? null : <span>勾选要导入的项目。已在能力库中的默认不勾选。</span>}</div>
      {selectableCount > 1 ? <button className={shared.textButton} onClick={() => onToggleAll(!allOn)} type="button">{allOn ? '全不选' : '全选'}</button> : null}
      <button aria-label="关闭预览" className={styles.iconButton} onClick={onClose} type="button"><X size={16} /></button>
    </header>
    {items.length === 0 ? <p className={styles.previewEmpty}>{preview.kind === 'skills' ? '请选择技能目录（例如 .claude\\skills），或某个含有 SKILL.md 的技能文件夹。' : '这个文件里没有可识别的 MCP 服务器配置。'}</p> : <ul className={styles.previewList}>
      {items.map(item => {
        const result = results[item.key];
        const enabled = selectable(item) && !busy;
        return <li className={styles.previewRow} data-state={result === undefined ? (item.problem === null ? 'ready' : 'blocked') : result.ok ? 'done' : 'failed'} key={item.key}>
          <input aria-label={`导入 ${'packageId' in item ? item.displayName : item.name}`} checked={selected.has(item.key)} disabled={!enabled} onChange={event => onToggle(item.key, event.target.checked)} type="checkbox" />
          {'packageId' in item ? <SkillPreview existing={isExisting(item)} item={item} /> : <MCPPreview existing={isExisting(item)} item={item} />}
          <span className={styles.previewStatus}>{result === undefined ? null : result.ok ? <StatusBadge icon={Check} label="已导入" tone="success" /> : <span className={styles.failText}>{result.message}</span>}</span>
        </li>;
      })}
    </ul>}
    {items.length === 0 ? null : <footer className={styles.previewFoot}>
      {preview.kind === 'skills' ? <div className={styles.approveSwitch}><Switch checked={autoApprove} hint="批准后才能分配给员工" label="导入后直接批准" onChange={setAutoApprove} /></div> : <span className={styles.footHint}>导入后在能力库中点「检查连接」读取工具列表。</span>}
      <button className={shared.commandButton} disabled={busy || selected.size === 0} onClick={onImport} type="button">{busy ? '正在导入…' : `导入 ${selected.size} 个${noun}`}</button>
    </footer>}
  </section>;
}

function SkillPreview({item, existing}: Readonly<{item: SkillCandidate; existing: boolean}>) {
  return <div className={styles.previewMain}>
    <div className={styles.previewTitle}><BookOpen aria-hidden="true" size={15} /><strong>{item.displayName}</strong><code>{item.packageId}</code></div>
    {item.description === '' ? null : <p className={styles.previewDesc}>{item.description}</p>}
    <div className={styles.chips}>
      <Chip>{formatBytes(item.bytes)}</Chip>
      {item.scriptsPresent ? <Chip tone="warning">含脚本 · 不会执行</Chip> : null}
      {item.references.length > 0 ? <Chip>{item.references.length} 个参考文档 · {formatBytes(item.referenceBytes)}</Chip> : null}
      {item.skippedReferences.length > 0 ? <Chip tone="warning">{item.skippedReferences.length} 个参考文档超出大小上限，未导入：{item.skippedReferences.map(name => name.replace(/^references\//, '')).join('、')}</Chip> : null}
      {item.normalized ? <Chip>已整理头部字段</Chip> : null}
      {existing ? <Chip tone="info">已在能力库 · 将作为新版本</Chip> : null}
      {item.problem === null ? null : <Chip tone="danger">{item.problem}</Chip>}
    </div>
  </div>;
}

function MCPPreview({item, existing}: Readonly<{item: MCPCandidate; existing: boolean}>) {
  const target = item.transport === 'stdio' ? [item.command ?? '', ...item.args].join(' ') : item.endpoint ?? '';
  return <div className={styles.previewMain}>
    <div className={styles.previewTitle}>{item.transport === 'stdio' ? <Terminal aria-hidden="true" size={15} /> : <Globe aria-hidden="true" size={15} />}<strong>{item.name}</strong><Chip>{item.transport === 'stdio' ? '本地命令' : '远程 HTTP'}</Chip></div>
    <code className={styles.previewTarget} title={target}>{target}</code>
    <div className={styles.chips}>
      {item.secretKeys.length > 0 ? <Chip tone="warning">未导入 {item.secretKeys.join('、')}：密钥请在系统环境变量中配置</Chip> : null}
      {existing ? <Chip tone="info">已在能力库</Chip> : null}
      {item.problem === null ? null : <Chip tone="danger">{item.problem}</Chip>}
    </div>
  </div>;
}

function Chip({children, tone = 'neutral'}: Readonly<{children: ReactNode; tone?: 'neutral' | 'info' | 'warning' | 'danger'}>) {
  return <span className={styles.chip} data-tone={tone}>{children}</span>;
}

// ---- Library ------------------------------------------------------------------------------

function LibrarySection({api, catalog, companyId}: Readonly<{api: WorkbenchApi; catalog: CapabilityCatalogView; companyId: string}>) {
  const approveSkill = useApproveSkill(api, companyId);
  const revokeSkill = useRevokeSkill(api, companyId);
  const qualifyMCP = useQualifyMCP(api, companyId);
  const [message, setMessage] = useState<string | null>(null);
  const [checking, setChecking] = useState<string | null>(null);
  const skills = catalog.skills.filter(skill => skill.status !== 'revoked');
  const revokedCount = catalog.skills.length - skills.length;
  const candidates = skills.filter(skill => skill.status === 'candidate');

  async function act(action: () => Promise<unknown>, success: string) {
    setMessage(null);
    try {
      await action();
      setMessage(success);
    } catch (error) {
      setMessage(friendlyError(error));
    }
  }

  async function approveAll() {
    for (const skill of candidates) await approveSkill.mutateAsync({skillId: skill.id, requestId: requestId('skill-approve', companyId)});
  }

  return <div className={styles.libraryGrid}>
    <Panel actions={candidates.length > 0 ? <button className={styles.secondaryButton} disabled={approveSkill.isPending} onClick={() => { void act(approveAll, `已批准 ${candidates.length} 个技能。`); }} type="button"><Check aria-hidden="true" size={14} />全部批准（{candidates.length}）</button> : undefined} meta={`${skills.length} 个${revokedCount > 0 ? ` · ${revokedCount} 个已撤销` : ''}`} title="技能">
      {skills.length === 0 ? <EmptyNote>还没有技能。用上方「选择文件夹」导入电脑上已有的技能。</EmptyNote> : <ul className={styles.libraryList}>
        {skills.map(skill => <li className={styles.libraryRow} key={skill.id}>
          <span aria-hidden="true" className={styles.rowIcon}><BookOpen size={16} /></span>
          <div className={styles.rowMain}>
            <strong>{skill.displayName}</strong>
            {skillDescription(skill) === '' ? null : <p>{skillDescription(skill)}</p>}
            <span className={styles.rowMeta}>{skill.packageId} · 第 {skill.revision} 版{skillReferenceCount(skill) > 0 ? ` · ${skillReferenceCount(skill)} 个参考文档` : ''}{skillHasScripts(skill) ? ' · 含脚本（不会执行）' : ''}</span>
          </div>
          <div className={styles.rowActions}>
            <StatusBadge compact label={skill.status === 'approved' ? '已批准' : '待批准'} tone={skill.status === 'approved' ? 'success' : 'warning'} />
            {skill.status === 'candidate' ? <button className={styles.secondaryButton} disabled={approveSkill.isPending} onClick={() => { void act(() => approveSkill.mutateAsync({skillId: skill.id, requestId: requestId('skill-approve', companyId)}), `已批准「${skill.displayName}」。`); }} type="button">批准</button> : null}
            <button className={styles.quietButton} disabled={revokeSkill.isPending} onClick={() => { void act(() => revokeSkill.mutateAsync({skillId: skill.id, requestId: requestId('skill-revoke', companyId)}), `已撤销「${skill.displayName}」，它会从新的分配中移除。`); }} type="button">撤销</button>
          </div>
        </li>)}
      </ul>}
    </Panel>
    <Panel meta={`${catalog.mcpServers.length} 个`} title="MCP 服务器">
      {catalog.mcpServers.length === 0 ? <EmptyNote>还没有 MCP 服务器。用上方「选择配置文件」导入 Claude、Cursor 等应用里的配置。</EmptyNote> : <ul className={styles.libraryList}>
        {catalog.mcpServers.map(server => <MCPLibraryRow checking={checking === server.id} key={server.id} onCheck={() => { setChecking(server.id); void act(() => qualifyMCP.mutateAsync({mcpId: server.id, requestId: requestId('mcp-qualify', companyId)}), `「${server.name}」连接正常，已读取工具列表（没有调用任何工具）。`).finally(() => setChecking(null)); }} server={server} />)}
      </ul>}
    </Panel>
    {message === null ? null : <div className={styles.notice} data-tone="info" role="status">{message}<button aria-label="关闭提示" className={styles.iconButton} onClick={() => setMessage(null)} type="button"><X size={14} /></button></div>}
  </div>;
}

function MCPLibraryRow({server, checking, onCheck}: Readonly<{server: MCPServerDefinitionView; checking: boolean; onCheck: () => void}>) {
  const target = server.transport === 'stdio' ? [server.command ?? '', ...server.args].join(' ') : server.endpoint ?? '';
  const tools = probedTools(server.qualification);
  const status = server.status === 'revoked' ? {label: '已撤销', tone: 'danger' as const} : tools !== null ? {label: `${tools.length} 个工具`, tone: 'success' as const} : {label: '未检查', tone: 'warning' as const};
  return <li className={styles.libraryRow}>
    <span aria-hidden="true" className={styles.rowIcon} data-variant="mcp">{server.transport === 'stdio' ? <Terminal size={16} /> : <Globe size={16} />}</span>
    <div className={styles.rowMain}>
      <strong>{server.name}</strong>
      <code className={styles.rowTarget} title={target}>{target || '未配置目标'}</code>
      <span className={styles.rowMeta}>{labelTransport(server.transport)}{tools !== null && tools.length > 0 ? ` · ${tools.slice(0, 4).join('、')}${tools.length > 4 ? ' 等' : ''}` : ''}</span>
    </div>
    <div className={styles.rowActions}>
      <StatusBadge compact label={status.label} tone={status.tone} />
      {server.status === 'revoked' ? null : <button className={styles.secondaryButton} disabled={checking} onClick={onCheck} type="button">{checking ? '检查中…' : tools === null ? '检查连接' : '重新检查'}</button>}
    </div>
  </li>;
}

// ---- Assign -------------------------------------------------------------------------------

function AssignSection({api, catalog, companyId, employees}: Readonly<{api: WorkbenchApi; catalog: CapabilityCatalogView; companyId: string; employees: ReadonlyArray<EmployeeOption>}>) {
  const saveBinding = useUpsertCapabilityBinding(api, companyId);
  const [employeeId, setEmployeeId] = useState(employees[0]?.id ?? '');
  const [draft, setDraft] = useState<Readonly<{skills: ReadonlyArray<string>; mcps: ReadonlyArray<string>}> | null>(null);
  const [message, setMessage] = useState<Readonly<{tone: 'info' | 'danger'; text: string}> | null>(null);
  const approved = catalog.skills.filter(skill => skill.status === 'approved');
  const servers = catalog.mcpServers.filter(server => server.status !== 'revoked');
  const bindingOf = (id: string) => catalog.bindings.find(binding => binding.employeeId === id && binding.status !== 'revoked');
  const assignedOf = (id: string): Readonly<{skills: ReadonlyArray<string>; mcps: ReadonlyArray<string>}> => {
    const binding = bindingOf(id);
    if (binding === undefined || binding.status === 'disabled') return {skills: [], mcps: []};
    return {skills: binding.skillRevisionIds.filter(skillId => approved.some(skill => skill.id === skillId)), mcps: binding.mcpDefinitionIds.filter(mcpId => servers.some(server => server.id === mcpId))};
  };
  const saved = assignedOf(employeeId);
  const current = draft ?? saved;
  const dirty = draft !== null && (!sameSet(draft.skills, saved.skills) || !sameSet(draft.mcps, saved.mcps));
  const empty = current.skills.length === 0 && current.mcps.length === 0;

  if (employees.length === 0) return <Panel title="分配给员工"><EmptyNote>这家公司还没有员工。先在「公司与团队」里添加员工。</EmptyNote></Panel>;

  function pick(id: string) {
    setEmployeeId(id);
    setDraft(null);
    setMessage(null);
  }

  async function save() {
    setMessage(null);
    try {
      await saveBinding.mutateAsync({employeeId, skillRevisionIds: current.skills, mcpDefinitionIds: current.mcps, status: empty ? 'disabled' : 'approved', requestId: requestId('binding', companyId)});
      setDraft(null);
      setMessage({tone: 'info', text: empty ? '已清空这位员工的能力。' : '已保存。员工下次开始任务时即可使用这些技能和 MCP。'});
    } catch (error) {
      setMessage({tone: 'danger', text: friendlyError(error)});
    }
  }

  const employee = employees.find(item => item.id === employeeId) ?? employees[0];
  return <Panel meta="员工只能使用分配给自己的技能和 MCP" title="分配给员工">
    <div className={styles.people} role="tablist">
      {employees.map(item => {
        const assigned = assignedOf(item.id);
        const count = assigned.skills.length + assigned.mcps.length;
        return <button aria-selected={item.id === employeeId} className={styles.person} key={item.id} onClick={() => pick(item.id)} role="tab" style={{'--person-hue': employeeHue(item.id)} as CSSProperties} type="button">
          <span aria-hidden="true" className={styles.personMark}>{employeeInitial(item.label)}</span>
          <span className={styles.personName}>{item.label}</span>
          <span className={styles.personCount}>{count}</span>
        </button>;
      })}
    </div>
    <div className={styles.assignGrid}>
      <fieldset className={styles.assignGroup}>
        <legend>技能 <span>{current.skills.length}/{approved.length}</span></legend>
        {approved.length === 0 ? <p className={styles.groupEmpty}>批准后的技能会出现在这里。</p> : approved.map(skill => <CheckCard checked={current.skills.includes(skill.id)} description={skillDescription(skill)} icon={<BookOpen size={15} />} key={skill.id} label={skill.displayName} onChange={on => setDraft({...current, skills: toggleList(current.skills, skill.id, on)})} />)}
      </fieldset>
      <fieldset className={styles.assignGroup}>
        <legend>MCP 服务器 <span>{current.mcps.length}/{servers.length}</span></legend>
        {servers.length === 0 ? <p className={styles.groupEmpty}>导入的 MCP 服务器会出现在这里。</p> : servers.map(server => <CheckCard checked={current.mcps.includes(server.id)} description={probedTools(server.qualification) === null ? '尚未检查连接' : `${probedTools(server.qualification)?.length ?? 0} 个工具`} icon={server.transport === 'stdio' ? <Terminal size={15} /> : <Globe size={15} />} key={server.id} label={server.name} onChange={on => setDraft({...current, mcps: toggleList(current.mcps, server.id, on)})} />)}
      </fieldset>
    </div>
    <footer className={styles.assignFoot}>
      <span className={message === null ? styles.footHint : styles.footMessage} data-tone={message?.tone}>{message?.text ?? (dirty ? `有未保存的更改 · ${employee?.label ?? ''}` : `${employee?.label ?? ''}：${saved.skills.length} 个技能 · ${saved.mcps.length} 个 MCP`)}</span>
      {dirty ? <button className={styles.secondaryButton} onClick={() => setDraft(null)} type="button">撤销更改</button> : null}
      <button className={shared.commandButton} disabled={!dirty || saveBinding.isPending || (empty && bindingOf(employeeId) === undefined)} onClick={() => { void save(); }} type="button">{saveBinding.isPending ? '正在保存…' : '保存分配'}</button>
    </footer>
  </Panel>;
}

function CheckCard({label, description, icon, checked, onChange}: Readonly<{label: string; description: string; icon: ReactNode; checked: boolean; onChange: (on: boolean) => void}>) {
  return <label className={styles.checkCard} data-checked={checked}>
    <input checked={checked} onChange={event => onChange(event.target.checked)} type="checkbox" />
    <span aria-hidden="true" className={styles.checkIcon}>{icon}</span>
    <span className={styles.checkText}><strong>{label}</strong>{description === '' ? null : <small>{description}</small>}</span>
  </label>;
}

// ---- Advanced (operator debugging) ------------------------------------------------------------

function AdvancedTools({api, catalog, companyId, employees}: Readonly<{api: WorkbenchApi; catalog: CapabilityCatalogView; companyId: string; employees: ReadonlyArray<EmployeeOption>}>) {
  const loadSkill = useLoadSkill(api, companyId);
  const listVisible = useListVisibleSkills(api, companyId);
  const listTools = useListVisibleTools(api, companyId);
  const listResources = useListVisibleResources(api, companyId);
  const describeTool = useDescribeVisibleTool(api, companyId);
  const readReference = useReadSkillReference(api, companyId);
  const listCallQualifications = useListMCPToolCallQualifications(api, companyId);
  const listCallReceipts = useListMCPToolCallReceipts(api, companyId);
  const getCallReceipt = useGetMCPToolCallReceipt(api, companyId);
  const upsertCallQualification = useUpsertMCPToolCallQualification(api, companyId);
  const [employeeId, setEmployeeId] = useState(employees[0]?.id ?? '');
  const [loadTask, setLoadTask] = useState('');
  const [loadSkillId, setLoadSkillId] = useState('');
  const [summaries, setSummaries] = useState<SkillSummaryPage | null>(null);
  const [tools, setTools] = useState<ToolSummaryPage | null>(null);
  const [resourceServer, setResourceServer] = useState('');
  const [resources, setResources] = useState<VisibleResourcePage | null>(null);
  const [callBindingId, setCallBindingId] = useState('');
  const [callQualifications, setCallQualifications] = useState<ReadonlyArray<MCPToolCallQualificationView>>([]);
  const [callReceipts, setCallReceipts] = useState<ReadonlyArray<MCPToolCallReceiptView>>([]);
  const [callReceiptDetail, setCallReceiptDetail] = useState<MCPToolCallReceiptView | null>(null);
  const [qualHandle, setQualHandle] = useState('');
  const [qualStatus, setQualStatus] = useState<'draft' | 'approved' | 'disabled' | 'revoked'>('draft');
  const [qualEffect, setQualEffect] = useState<'read' | 'idempotent' | 'effectful' | 'unknown'>('read');
  const [qualAuth, setQualAuth] = useState('');
  const [qualNotes, setQualNotes] = useState('');
  const [message, setMessage] = useState<string | null>(null);
  const approved = catalog.skills.filter(skill => skill.status === 'approved');
  const servers = catalog.mcpServers.filter(server => server.status !== 'revoked');
  const employeeLabel = (id: string) => employees.find(item => item.id === id)?.label ?? id;

  const run: Run = async (action, success) => {
    setMessage(null);
    try {
      await action();
      setMessage(success);
    } catch (error) {
      setMessage(friendlyError(error));
    }
  };

  return <div className={styles.advancedBody}>
    <div className={styles.advancedGrid}>
      <section className={shared.formStack}>
        <h4 className={styles.advancedTitle}>技能载入测试</h4>
        <label className={shared.formLabel}>员工<select className={shared.formField} onChange={event => setEmployeeId(event.target.value)} value={employeeId}>{employees.map(item => <option key={item.id} value={item.id}>{item.label}</option>)}</select></label>
        <label className={shared.formLabel}>任务标识<input className={shared.formField} onChange={event => setLoadTask(event.target.value)} value={loadTask} /></label>
        <label className={shared.formLabel}>已批准技能<select className={shared.formField} onChange={event => setLoadSkillId(event.target.value)} value={loadSkillId}><option value="">选择技能</option>{approved.map(skill => <option key={skill.id} value={skill.id}>{skill.displayName} · {skill.revision}</option>)}</select></label>
        <div className={styles.buttonRow}>
          <button className={styles.secondaryButton} disabled={loadSkill.isPending || loadSkillId === '' || loadTask.trim() === ''} onClick={() => { void run(() => loadSkill.mutateAsync({taskId: loadTask.trim(), employeeId, skillId: loadSkillId, requestId: requestId('skill-load', companyId)}).then(() => undefined), '已把技能正文载入该任务。没有执行脚本，也没有新增权限。'); }} type="button">载入正文</button>
          <button className={styles.secondaryButton} disabled={listVisible.isPending} onClick={() => { void run(() => listVisible.mutateAsync({employeeId, cursor: '', limit: 32, requestId: requestId('skill-list', companyId)}).then(page => { setSummaries(page); }), '已列出该员工可见的技能摘要。'); }} type="button">查看可见摘要</button>
          <button className={styles.secondaryButton} disabled={listTools.isPending} onClick={() => { void run(() => listTools.mutateAsync({employeeId, cursor: '', limit: 32, requestId: requestId('tool-list', companyId)}).then(page => { setTools(page); }), '已列出缓存中的工具名称。没有调用工具。'); }} type="button">查看可见工具</button>
        </div>
        <label className={shared.formLabel}>已绑定服务<select className={shared.formField} onChange={event => setResourceServer(event.target.value)} value={resourceServer}><option value="">选择服务</option>{servers.map(server => <option key={server.id} value={server.id}>{server.name}</option>)}</select></label>
        <div className={styles.buttonRow}>
          <button className={styles.secondaryButton} disabled={listResources.isPending || resourceServer === ''} onClick={() => { void run(() => listResources.mutateAsync({employeeId, serverId: resourceServer, cursor: '', limit: 32, requestId: requestId('resource-list', companyId)}).then(page => { setResources(page); }), '已列出该服务缓存中的资源名称。'); }} type="button">查看可见资源</button>
        </div>
        {summaries === null ? null : <div className={shared.recordList}>{summaries.items.length === 0 ? <div className={shared.emptyState}>当前员工没有可见的已批准技能。</div> : summaries.items.map(item => <div className={shared.recordRow} key={item.id}><div className={shared.recordLead}><div><strong>{item.displayName}</strong><span>{item.purpose} · {item.revision}</span></div></div><StatusBadge label="未执行" tone="info" /></div>)}</div>}
        {tools === null ? null : <div className={shared.recordList}>{tools.items.length === 0 ? <div className={shared.emptyState}>当前员工没有已缓存的可见工具。</div> : tools.items.map(item => <ToolSummaryRow companyId={companyId} describeTool={describeTool} employeeId={employeeId} handle={item.handle} key={item.handle} onPick={() => setQualHandle(item.handle)} run={run} serverName={item.serverName} toolName={item.toolName} />)}</div>}
        {resources === null ? null : <div className={shared.recordList}>{resources.items.length === 0 ? <div className={shared.emptyState}>当前服务没有已缓存的可见资源。</div> : resources.items.map(item => <div className={shared.recordRow} key={item.uri}><div className={shared.recordLead}><div><strong>{item.name}</strong><span>{item.uri}</span></div></div><StatusBadge label="未读取" tone="info" /></div>)}</div>}
        {catalog.loads.length === 0 ? null : <div className={shared.recordList}>{catalog.loads.map(load => <LoadRow companyId={companyId} key={load.id} load={load} readReference={readReference} run={run} />)}</div>}
      </section>
      <section className={shared.formStack}>
        <h4 className={styles.advancedTitle}>工具调用资格与回执</h4>
        <label className={shared.formLabel}>员工绑定<select className={shared.formField} onChange={event => setCallBindingId(event.target.value)} value={callBindingId}><option value="">全部（按公司）</option>{catalog.bindings.map(binding => <option key={binding.id} value={binding.id}>{employeeLabel(binding.employeeId)} · {binding.id}</option>)}</select></label>
        <label className={shared.formLabel}>工具 handle<input className={shared.formField} onChange={event => setQualHandle(event.target.value)} placeholder="serverId:toolName（可从左侧「查看可见工具」填入）" value={qualHandle} /></label>
        <div className={styles.buttonRow}>
          <label className={shared.formLabel}>状态<select className={shared.formField} onChange={event => setQualStatus(event.target.value as typeof qualStatus)} value={qualStatus}><option value="draft">草案</option><option value="approved">批准</option><option value="disabled">停用</option><option value="revoked">撤销</option></select></label>
          <label className={shared.formLabel}>影响<select className={shared.formField} onChange={event => setQualEffect(event.target.value as typeof qualEffect)} value={qualEffect}><option value="read">只读</option><option value="idempotent">幂等</option><option value="effectful">有副作用</option><option value="unknown">未知</option></select></label>
        </div>
        <label className={shared.formLabel}>授权引用（可选）<input className={shared.formField} onChange={event => setQualAuth(event.target.value)} value={qualAuth} /></label>
        <label className={shared.formLabel}>备注<input className={shared.formField} onChange={event => setQualNotes(event.target.value)} value={qualNotes} /></label>
        <div className={styles.buttonRow}>
          <button className={styles.secondaryButton} disabled={upsertCallQualification.isPending} onClick={() => { void run(async () => { if (callBindingId === '' || qualHandle.trim() === '') throw new Error('请先选择员工绑定并填写工具 handle'); const saved = await upsertCallQualification.mutateAsync({bindingId: callBindingId, handle: qualHandle.trim(), status: qualStatus, effectClass: qualEffect, authorizationRef: qualAuth.trim() || undefined, notes: qualNotes.trim() || undefined, requestId: requestId('call-qual-upsert', companyId)}); setCallQualifications(previous => [saved, ...previous.filter(item => item.id !== saved.id)]); }, '已保存调用资格（不执行工具）。'); }} type="button">保存调用资格</button>
          <button className={styles.secondaryButton} disabled={listCallQualifications.isPending} onClick={() => { void run(async () => { setCallQualifications(await listCallQualifications.mutateAsync({bindingId: callBindingId || undefined, requestId: requestId('call-qual-list', companyId)})); }, '已加载调用资格。'); }} type="button">加载资格</button>
          <button className={styles.secondaryButton} disabled={listCallReceipts.isPending} onClick={() => { void run(async () => { setCallReceipts(await listCallReceipts.mutateAsync({bindingId: callBindingId || undefined, requestId: requestId('call-receipt-list', companyId)})); }, '已加载调用回执。'); }} type="button">加载回执</button>
        </div>
        {callQualifications.length === 0 ? null : <div className={shared.recordList}>{callQualifications.map(item => <div className={shared.recordRow} key={item.id}><div className={shared.recordLead}><div><strong>{item.handle}</strong><span>{item.effectClass} · {item.transport} · policy {item.policyRevision}</span></div></div><StatusBadge label={item.status} tone={item.status === 'approved' ? 'success' : item.status === 'revoked' || item.status === 'disabled' ? 'danger' : 'warning'} /></div>)}</div>}
        {callReceipts.length === 0 ? null : <div className={shared.recordList}>{callReceipts.map(item => <div className={shared.recordRow} key={item.id}><div className={shared.recordLead}><div><strong>{item.handle}</strong><span>{item.outcome}{item.code ? ` · ${item.code}` : ''} · {item.effectClass} · {item.createdAt}</span></div></div><div className={shared.recordMeta}><button className={styles.quietButton} disabled={getCallReceipt.isPending} onClick={() => { void run(async () => { setCallReceiptDetail(await getCallReceipt.mutateAsync({receiptId: item.id, requestId: requestId('call-receipt', companyId)})); }, '已加载回执详情（已脱敏）。'); }} type="button">详情</button><StatusBadge label={item.outcome} tone={item.outcome === 'completed' ? 'success' : item.outcome === 'denied' ? 'warning' : 'danger'} /></div></div>)}</div>}
        {callReceiptDetail === null ? null : <div className={shared.recordList}><div className={shared.recordRow}><div className={shared.recordLead}><div><strong>回执 {callReceiptDetail.id}</strong><span>{callReceiptDetail.handle} · {callReceiptDetail.outcome}</span></div></div><button className={styles.quietButton} onClick={() => setCallReceiptDetail(null)} type="button">关闭</button></div><pre className={styles.receipt}>{JSON.stringify({session: callReceiptDetail.sessionId ? {sessionId: callReceiptDetail.sessionId, sessionEpoch: callReceiptDetail.sessionEpoch ?? null, sessionIncarnation: callReceiptDetail.sessionIncarnation ?? ''} : null, resultJson: callReceiptDetail.resultJson ?? null, errorJson: callReceiptDetail.errorJson ?? null, processObserved: callReceiptDetail.processObserved, egressObserved: callReceiptDetail.egressObserved}, null, 2)}</pre></div>}
      </section>
    </div>
    {message === null ? null : <div className={styles.notice} data-tone="info" role="status">{message}</div>}
  </div>;
}

function ToolSummaryRow({companyId, describeTool, employeeId, handle, run, serverName, toolName, onPick}: Readonly<{companyId: string; describeTool: ReturnType<typeof useDescribeVisibleTool>; employeeId: string; handle: string; run: Run; serverName: string; toolName: string; onPick: () => void}>): ReactElement {
  const [described, setDescribed] = useState<ToolDescriptorView | null>(null);
  return <div className={shared.recordRow}>
    <div className={shared.recordLead}><div><strong>{toolName}</strong><span>{serverName} · 未调用</span>{described !== null ? <span>{described.description} · {JSON.stringify(described.inputSchema)}</span> : null}</div></div>
    <div className={shared.recordMeta}>
      <button className={styles.quietButton} onClick={onPick} type="button">填入</button>
      <button className={styles.quietButton} disabled={describeTool.isPending} onClick={() => { void run(() => describeTool.mutateAsync({employeeId, handle, requestId: requestId('tool-describe', companyId)}).then(item => { setDescribed(item); }), '已读取冻结的工具描述。'); }} type="button">描述</button>
    </div>
  </div>;
}

function LoadRow({companyId, load, readReference, run}: Readonly<{companyId: string; load: SkillLoadView; readReference: ReturnType<typeof useReadSkillReference>; run: Run}>): ReactElement {
  const [reference, setReference] = useState(load.references[0] ?? '');
  const [body, setBody] = useState('');
  return <div className={shared.recordRow}>
    <div className={shared.recordLead}><div><strong>{load.taskId}</strong><span>{load.employeeId} · {load.contentDigest.slice(0, 18)}…</span>{body !== '' ? <span>{body}</span> : null}</div></div>
    <div className={shared.recordMeta}>
      {load.references.length > 0 ? <select className={shared.formField} onChange={event => setReference(event.target.value)} value={reference}>{load.references.map(item => <option key={item} value={item}>{item}</option>)}</select> : null}
      <button className={styles.quietButton} disabled={readReference.isPending || reference === ''} onClick={() => { void run(() => readReference.mutateAsync({taskId: load.taskId, employeeId: load.employeeId, skillId: load.skillRevisionId, reference, requestId: requestId('skill-reference', companyId)}).then(item => { setBody(item.body); }), '已读取冻结的引用正文。'); }} type="button">读取引用</button>
      <StatusBadge label={load.repeated ? '重复载入' : '已载入'} tone="info" />
    </div>
  </div>;
}

// ---- Helpers ------------------------------------------------------------------------------

function friendlyError(error: unknown): string {
  const code = error instanceof CommandApiError ? error.code : '';
  const text = error instanceof Error ? error.message : String(error);
  const all = `${code} ${text}`;
  if (all.includes('REVISION_CONFLICT') || /conflict/i.test(all)) return '能力库中已有同名项目';
  if (all.includes('INPUT_TOO_LARGE') || /too large|request body too large/i.test(all)) return '内容超过大小上限';
  if (all.includes('MALFORMED_INPUT')) return '格式不被接受（检查名称和头部字段）';
  if (all.includes('POLICY_DENIED')) return '被安全策略拒绝';
  if (all.includes('SIMULATED_MODE')) return '演示数据模式下不能导入';
  return text;
}

function skillDescription(skill: SkillRevisionView): string {
  return isRecord(skill.manifest) && typeof skill.manifest.description === 'string' ? skill.manifest.description : '';
}

function skillHasScripts(skill: SkillRevisionView): boolean {
  return isRecord(skill.manifest) && skill.manifest.scriptsPresent === true;
}

function skillReferenceCount(skill: SkillRevisionView): number {
  return isRecord(skill.manifest) && Array.isArray(skill.manifest.references) ? skill.manifest.references.length : 0;
}

function probedTools(qualification: unknown): ReadonlyArray<string> | null {
  if (!isRecord(qualification) || qualification.probeStatus !== 'passed' || !Array.isArray(qualification.toolNames)) return null;
  return qualification.toolNames.filter((name): name is string => typeof name === 'string');
}

function requestId(prefix: string, companyId: string): string {
  return `${prefix}-${companyId}-${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

function toggleSet(current: ReadonlySet<string>, key: string, on: boolean): ReadonlySet<string> {
  const next = new Set(current);
  if (on) next.add(key); else next.delete(key);
  return next;
}

function toggleList(current: ReadonlyArray<string>, id: string, on: boolean): ReadonlyArray<string> {
  return on ? [...current.filter(item => item !== id), id] : current.filter(item => item !== id);
}

function sameSet(a: ReadonlyArray<string>, b: ReadonlyArray<string>): boolean {
  return a.length === b.length && a.every(item => b.includes(item));
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}

function previewItems(preview: Preview): ReadonlyArray<SkillCandidate | MCPCandidate> {
  return preview.items;
}
