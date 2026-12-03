// pattern: Functional Core

/*
 * Turns what the operator picks on their own computer — a folder of skills or an
 * MCP client config file — into import candidates the backend accepts as-is.
 * Nothing here touches the network or runs anything; it only reads text.
 */

/** Backend limits (kernel maxSkillDocument / maxSkillReferenceBytes / maxSkillReferencesTotal). */
export const SKILL_DOCUMENT_LIMIT = 64 * 1024;
export const SKILL_REFERENCE_LIMIT = 64 * 1024;
export const SKILL_REFERENCES_TOTAL_LIMIT = 512 * 1024;
const MAX_REFERENCES = 32;
const MAX_REFERENCE_NAME = 80;
const MAX_NAME_BYTES = 160;
const MAX_DESCRIPTION_BYTES = 2000;
const MAX_TOOL_TOKENS = 32;
const MAX_TARGET_BYTES = 512;
const IGNORED_SEGMENTS = new Set(['node_modules', '.git', '.venv', '__pycache__', 'dist', 'build']);

/** A references/*.md file as read from disk; `body` is null when it was too large to read. */
export type ReferenceInput = Readonly<{path: string; body: string | null; size: number}>;
export type SkillReference = Readonly<{name: string; body: string}>;

export type SkillCandidate = Readonly<{
  key: string;
  folder: string;
  displayName: string;
  description: string;
  packageId: string;
  document: string;
  bytes: number;
  scriptsPresent: boolean;
  references: ReadonlyArray<SkillReference>;
  referenceBytes: number;
  skippedReferences: ReadonlyArray<string>;
  normalized: boolean;
  problem: string | null;
}>;

export type MCPCandidate = Readonly<{
  key: string;
  id: string;
  name: string;
  transport: 'stdio' | 'streamable_http';
  command: string | null;
  args: ReadonlyArray<string>;
  endpoint: string | null;
  secretKeys: ReadonlyArray<string>;
  problem: string | null;
}>;

// ---- Skills ------------------------------------------------------------------------

/** SKILL.md paths inside a picked folder; a skill nested inside another skill is ignored. */
export function findSkillManifests(paths: ReadonlyArray<string>): ReadonlyArray<string> {
  const manifests = paths
    .map(toSlashes)
    .filter(path => baseName(path).toLowerCase() === 'skill.md' && !path.split('/').some(segment => IGNORED_SEGMENTS.has(segment)))
    .sort((a, b) => a.split('/').length - b.split('/').length || a.localeCompare(b));
  const dirs: string[] = [];
  return manifests.filter(path => {
    const dir = dirName(path);
    if (dirs.some(parent => dir.startsWith(`${parent}/`))) return false;
    dirs.push(dir);
    return true;
  });
}

/** references/*.md files directly under a skill folder — the only ones the backend accepts. */
export function referencePaths(manifestPath: string, allPaths: ReadonlyArray<string>): ReadonlyArray<string> {
  const prefix = `${dirName(toSlashes(manifestPath))}/references/`;
  return allPaths.map(toSlashes).filter(path => path.startsWith(prefix) && isReferenceName(path.slice(prefix.length))).sort();
}

function isReferenceName(name: string): boolean {
  return name.endsWith('.md') && name.length <= MAX_REFERENCE_NAME && !name.includes('/') && !name.includes('\\') && !name.includes('..');
}

/** Keeps every reference that fits the backend limits; the rest are reported, never silently dropped. */
export function pickReferences(inputs: ReadonlyArray<ReferenceInput>): Readonly<{references: ReadonlyArray<SkillReference>; bytes: number; skipped: ReadonlyArray<string>}> {
  const references: SkillReference[] = [];
  const skipped: string[] = [];
  let bytes = 0;
  for (const input of inputs) {
    const name = `references/${baseName(toSlashes(input.path))}`;
    const size = input.body === null ? input.size : byteLength(input.body);
    if (input.body === null || input.body.includes('\u0000') || size > SKILL_REFERENCE_LIMIT || bytes + size > SKILL_REFERENCES_TOTAL_LIMIT || references.length >= MAX_REFERENCES) {
      skipped.push(name);
      continue;
    }
    references.push({name, body: input.body});
    bytes += size;
  }
  return {references, bytes, skipped};
}

/** One importable skill from its SKILL.md text, its reference files and the sibling paths of the picked folder. */
export function buildSkillCandidate(manifestPath: string, text: string | null, size: number, allPaths: ReadonlyArray<string>, referenceInputs: ReadonlyArray<ReferenceInput> = []): SkillCandidate {
  const path = toSlashes(manifestPath);
  const dir = dirName(path);
  const folder = baseName(dir) || 'skill';
  const siblings = allPaths.map(toSlashes);
  const scriptsPresent = siblings.some(item => item.startsWith(`${dir}/scripts/`));
  const picked = pickReferences(referenceInputs);
  const base = {key: path, folder, scriptsPresent, references: picked.references, referenceBytes: picked.bytes, skippedReferences: picked.skipped};
  if (text === null) {
    return {...base, displayName: folder, description: '', packageId: slugId(folder) || `skill-${hashString(path)}`, document: '', bytes: size, normalized: false, problem: `文件过大（${formatBytes(size)}），上限 ${formatBytes(SKILL_DOCUMENT_LIMIT)}`};
  }
  const normalized = normalizeSkillDocument(text, folder);
  const bytes = byteLength(normalized.document);
  const packageId = slugId(folder) || slugId(normalized.name) || `skill-${hashString(path)}`;
  const problem = text.includes('\u0000') ? '文件不是文本' : bytes > SKILL_DOCUMENT_LIMIT ? `内容 ${formatBytes(bytes)}，超过 ${formatBytes(SKILL_DOCUMENT_LIMIT)} 上限` : null;
  return {...base, displayName: normalized.name, description: normalized.description, packageId, document: normalized.document, bytes, normalized: normalized.changed, problem};
}

/**
 * Rewrites the front matter to the four keys the backend reads (name, description,
 * license, allowed-tools) on single lines; the body is kept byte for byte.
 */
export function normalizeSkillDocument(text: string, fallbackName: string): Readonly<{document: string; name: string; description: string; changed: boolean}> {
  const source = text.replace(/^\uFEFF/, '').replace(/\r\n?/g, '\n');
  const split = splitFrontMatter(source);
  const fields = split === null ? new Map<string, string[]>() : readFrontMatter(split.front);
  const body = split === null ? source : split.body;
  const name = clampBytes(cleanScalar(joinValue(fields.get('name'))) || headingOf(body) || fallbackName, MAX_NAME_BYTES);
  const description = clampBytes(cleanScalar(joinValue(fields.get('description'))) || firstParagraph(body), MAX_DESCRIPTION_BYTES);
  const license = clampBytes(cleanScalar(joinValue(fields.get('license'))), MAX_NAME_BYTES);
  const tools = toolTokens(fields.get('allowed-tools') ?? fields.get('allowed_tools'));
  const lines = ['---', `name: ${name}`];
  if (description !== '') lines.push(`description: ${description}`);
  if (license !== '') lines.push(`license: ${license}`);
  if (tools.length > 0) lines.push(`allowed-tools: [${tools.join(', ')}]`);
  lines.push('---');
  const front = `${lines.join('\n')}\n`;
  const document = `${front}${body}`;
  return {document, name, description, changed: split === null || `---\n${split.front}\n---\n` !== front};
}

function splitFrontMatter(source: string): Readonly<{front: string; body: string}> | null {
  if (!source.startsWith('---\n')) return null;
  const rest = source.slice(4);
  const end = rest.indexOf('\n---\n');
  if (end >= 0) return {front: rest.slice(0, end), body: rest.slice(end + 5)};
  if (rest.endsWith('\n---')) return {front: rest.slice(0, -4), body: ''};
  return null;
}

/** Top-level YAML keys with their raw value lines; nested/indented lines join the key above. */
function readFrontMatter(front: string): Map<string, string[]> {
  const fields = new Map<string, string[]>();
  let current: string[] | null = null;
  for (const line of front.split('\n')) {
    const top = /^([A-Za-z0-9_-]+)\s*:(.*)$/.exec(line);
    if (top !== null) {
      current = [top[2]?.trim() ?? ''];
      fields.set(top[1]?.toLowerCase() ?? '', current);
    } else if (current !== null && line.trim() !== '' && !line.trim().startsWith('#')) {
      current.push(line.trim());
    }
  }
  return fields;
}

function joinValue(lines: ReadonlyArray<string> | undefined): string {
  if (lines === undefined) return '';
  const [first = '', ...rest] = lines;
  const head = /^[>|][+-]?$/.test(first) ? '' : first;
  return [head, ...rest].filter(part => part !== '').join(' ');
}

/** Single line, no quotes, and none of the characters the backend's front-matter reader rejects. */
function cleanScalar(value: string): string {
  let text = value.trim();
  if (text.length >= 2 && (text.startsWith('"') && text.endsWith('"') || text.startsWith("'") && text.endsWith("'"))) text = text.slice(1, -1);
  const fullWidth: Readonly<Record<string, string>> = {'&': '＆', '*': '＊', '!': '！', '<': '＜', '>': '＞', '|': '｜'};
  return text.replace(/[&*!<>|]/g, char => fullWidth[char] ?? char).replace(/\s+/g, ' ').trim();
}

function toolTokens(lines: ReadonlyArray<string> | undefined): ReadonlyArray<string> {
  if (lines === undefined) return [];
  const raw = lines.join(' ').replace(/[[\]]/g, ' ').replace(/(^|\s)-\s/g, ' ');
  const tokens = raw.split(/[,\s]+/).map(token => token.replace(/^["']|["']$/g, '')).filter(token => /^[A-Za-z0-9_.:-]{1,80}$/.test(token));
  return [...new Set(tokens)].slice(0, MAX_TOOL_TOKENS);
}

function headingOf(body: string): string {
  const match = /^#\s+(.+)$/m.exec(body);
  return match?.[1] === undefined ? '' : cleanScalar(match[1]);
}

function firstParagraph(body: string): string {
  const line = body.split('\n').map(item => item.trim()).find(item => item !== '' && !item.startsWith('#') && !item.startsWith('```') && !item.startsWith('---'));
  return line === undefined ? '' : cleanScalar(line);
}

/** Next revision label for a package that already has `existing` revisions. */
export function nextRevision(existing: ReadonlyArray<string>): string {
  if (existing.length === 0) return '1';
  const taken = new Set(existing);
  let next = Math.max(0, ...existing.map(item => Number.parseInt(item, 10)).filter(Number.isFinite)) + 1;
  while (taken.has(String(next))) next += 1;
  return String(next);
}

// ---- MCP -----------------------------------------------------------------------------

/**
 * Reads the MCP config formats people already have: Claude Desktop / Cursor /
 * Windsurf / Kiro (`mcpServers`), Claude Code (`~/.claude.json` incl. projects),
 * VS Code (`servers`, `mcp.servers`), or a bare `{name: {command…}}` map.
 */
export function parseMCPConfig(text: string, fallbackName = 'mcp'): Readonly<{servers: ReadonlyArray<MCPCandidate>; error: string | null}> {
  let root: unknown;
  try {
    root = JSON.parse(stripJsonComments(text));
  } catch {
    return {servers: [], error: '不是有效的 JSON。支持 Claude Desktop、Cursor、VS Code、Claude Code 等的 MCP 配置格式。'};
  }
  const entries = collectServerEntries(root, fallbackName);
  if (entries.length === 0) return {servers: [], error: '没有找到 MCP 服务器。配置里应包含 "mcpServers" 或 "servers"。'};
  const seen = new Set<string>();
  const servers: MCPCandidate[] = [];
  for (const [name, entry] of entries) {
    const candidate = toMCPCandidate(name, entry);
    if (seen.has(candidate.id)) continue;
    seen.add(candidate.id);
    servers.push(candidate);
  }
  return {servers, error: null};
}

function collectServerEntries(root: unknown, fallbackName: string): ReadonlyArray<readonly [string, Record<string, unknown>]> {
  if (!isRecord(root)) return [];
  if (looksLikeServer(root)) return [[fallbackName, root]];
  const maps: unknown[] = [root.mcpServers, root.servers, isRecord(root.mcp) ? root.mcp.servers : undefined];
  if (isRecord(root.projects)) for (const project of Object.values(root.projects)) if (isRecord(project)) maps.push(project.mcpServers);
  const found = maps.flatMap(map => isRecord(map) ? Object.entries(map).filter((pair): pair is [string, Record<string, unknown>] => looksLikeServer(pair[1])) : []);
  if (found.length > 0) return found;
  return Object.entries(root).filter((pair): pair is [string, Record<string, unknown>] => looksLikeServer(pair[1]));
}

type MCPServerEntry = Record<string, unknown> & ({command: string} | {url: string} | {serverUrl: string} | {httpUrl: string});

function looksLikeServer(value: unknown): value is MCPServerEntry {
  return isRecord(value) && (typeof value.command === 'string' || typeof value.url === 'string' || typeof value.serverUrl === 'string' || typeof value.httpUrl === 'string');
}

function toMCPCandidate(name: string, entry: Record<string, unknown>): MCPCandidate {
  const id = `mcp-${slugId(name).slice(0, 76) || hashString(name)}`;
  const secretKeys = [...Object.keys(isRecord(entry.env) ? entry.env : {}), ...Object.keys(isRecord(entry.headers) ? entry.headers : {})];
  const endpoint = firstString(entry.url, entry.serverUrl, entry.httpUrl);
  const kind = typeof entry.type === 'string' ? entry.type.toLowerCase() : typeof entry.transport === 'string' ? entry.transport.toLowerCase() : '';
  const base = {key: `${id}:${name}`, id, name: clampBytes(name.trim() || id, MAX_NAME_BYTES), secretKeys};
  if (endpoint !== null && typeof entry.command !== 'string') {
    const problem = kind === 'sse' ? '旧版 SSE 传输暂不支持，请使用服务的 Streamable HTTP 地址' : !/^https?:\/\//i.test(endpoint) ? '地址必须以 http:// 或 https:// 开头' : byteLength(endpoint) > MAX_TARGET_BYTES ? '地址过长' : null;
    return {...base, transport: 'streamable_http', command: null, args: [], endpoint, problem};
  }
  const rawArgs = Array.isArray(entry.args) ? entry.args.map(String) : [];
  const parts = rawArgs.length === 0 ? splitCommandLine(String(entry.command ?? '')) : [String(entry.command ?? '').trim(), ...rawArgs];
  const [command = '', ...args] = parts;
  const problem = command === '' ? '缺少启动命令' : byteLength(command) > MAX_TARGET_BYTES ? '启动命令过长' : null;
  return {...base, transport: 'stdio', command, args, endpoint: null, problem};
}

/** `npx -y "@scope/server" --flag` → ['npx', '-y', '@scope/server', '--flag'] */
export function splitCommandLine(line: string): ReadonlyArray<string> {
  const parts: string[] = [];
  const pattern = /"([^"]*)"|'([^']*)'|(\S+)/g;
  for (let match = pattern.exec(line); match !== null; match = pattern.exec(line)) parts.push(match[1] ?? match[2] ?? match[3] ?? '');
  return parts;
}

/** JSONC → JSON: drops // and /* *\/ comments and trailing commas, leaving strings untouched. */
function stripJsonComments(text: string): string {
  let out = '';
  let inString = false;
  for (let i = 0; i < text.length; i += 1) {
    const char = text[i];
    const next = text[i + 1];
    if (inString) {
      out += char;
      if (char === '\\') { out += next ?? ''; i += 1; } else if (char === '"') inString = false;
    } else if (char === '"') {
      inString = true;
      out += char;
    } else if (char === '/' && next === '/') {
      while (i < text.length && text[i] !== '\n') i += 1;
      out += '\n';
    } else if (char === '/' && next === '*') {
      i = text.indexOf('*/', i + 2);
      if (i < 0) break;
      i += 1;
    } else {
      out += char;
    }
  }
  return out.replace(/,(\s*[}\]])/g, '$1');
}

// ---- Shared helpers ---------------------------------------------------------------------

/** Lower-case id the backend accepts (`^[a-z0-9_-]{1,80}$`), or '' when nothing usable is left. */
export function slugId(value: string): string {
  return value.toLowerCase().replace(/[^a-z0-9_-]+/g, '-').replace(/-+/g, '-').replace(/^-|-$/g, '').slice(0, 80).replace(/-$/, '');
}

export function formatBytes(bytes: number): string {
  return bytes < 1024 ? `${bytes} B` : `${(bytes / 1024).toFixed(bytes < 10 * 1024 ? 1 : 0)} KB`;
}

function byteLength(value: string): number {
  return new TextEncoder().encode(value).length;
}

function clampBytes(value: string, limit: number): string {
  if (byteLength(value) <= limit) return value;
  let out = '';
  for (const char of value) {
    if (byteLength(out + char + '…') > limit) break;
    out += char;
  }
  return `${out}…`;
}

function hashString(value: string): string {
  let hash = 0x811c9dc5;
  for (let i = 0; i < value.length; i += 1) hash = Math.imul(hash ^ value.charCodeAt(i), 0x01000193);
  return (hash >>> 0).toString(36);
}

function firstString(...values: ReadonlyArray<unknown>): string | null {
  const found = values.find((value): value is string => typeof value === 'string' && value.trim() !== '');
  return found === undefined ? null : found.trim();
}

function toSlashes(path: string): string {
  return path.replace(/\\/g, '/');
}

function baseName(path: string): string {
  return path.slice(path.lastIndexOf('/') + 1);
}

function dirName(path: string): string {
  const index = path.lastIndexOf('/');
  return index < 0 ? '' : path.slice(0, index);
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === 'object' && value !== null && !Array.isArray(value);
}
