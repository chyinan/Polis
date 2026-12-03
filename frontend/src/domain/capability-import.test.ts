// pattern: Functional Core

import {describe, expect, it} from 'vitest';
import {buildSkillCandidate, findSkillManifests, nextRevision, normalizeSkillDocument, parseMCPConfig, pickReferences, referencePaths, slugId, splitCommandLine, SKILL_DOCUMENT_LIMIT, SKILL_REFERENCE_LIMIT, SKILL_REFERENCES_TOTAL_LIMIT} from './capability-import';

describe('skill folder import', () => {
  const paths = [
    'skills/pdf/SKILL.md',
    'skills/pdf/scripts/fill.py',
    'skills/pdf/references/forms.md',
    'skills/pdf/references/deep/nested.md',
    'skills/pdf/references/notes.txt',
    'skills/pdf/examples/inner/SKILL.md',
    'skills/Brand Kit/SKILL.md',
    'skills/node_modules/x/SKILL.md',
    'skills/README.md',
  ];

  it('finds one manifest per skill folder and skips nested or vendored ones', () => {
    expect(findSkillManifests(paths)).toEqual(['skills/Brand Kit/SKILL.md', 'skills/pdf/SKILL.md']);
  });

  it('finds only top-level references/*.md files', () => {
    expect(referencePaths('skills/pdf/SKILL.md', paths)).toEqual(['skills/pdf/references/forms.md']);
  });

  it('notices scripts and carries references with the manifest', () => {
    const candidate = buildSkillCandidate('skills/pdf/SKILL.md', '---\nname: pdf\ndescription: Fill PDF forms\n---\n# PDF\n', 40, paths, [{path: 'skills/pdf/references/forms.md', body: '# Forms', size: 7}]);
    expect(candidate).toMatchObject({packageId: 'pdf', displayName: 'pdf', scriptsPresent: true, references: [{name: 'references/forms.md', body: '# Forms'}], referenceBytes: 7, skippedReferences: [], problem: null, normalized: false});
  });

  it('skips references over the per-file or total limit instead of failing the skill', () => {
    const big = 'a'.repeat(SKILL_REFERENCE_LIMIT);
    const inputs = [
      {path: 'r/references/huge.md', body: null, size: SKILL_REFERENCE_LIMIT * 4},
      ...Array.from({length: SKILL_REFERENCES_TOTAL_LIMIT / SKILL_REFERENCE_LIMIT + 1}, (_, index) => ({path: `r/references/part-${index}.md`, body: big, size: big.length})),
    ];
    const picked = pickReferences(inputs);
    expect(picked.references).toHaveLength(SKILL_REFERENCES_TOTAL_LIMIT / SKILL_REFERENCE_LIMIT);
    expect(picked.bytes).toBe(SKILL_REFERENCES_TOTAL_LIMIT);
    expect(picked.skipped).toEqual(['references/huge.md', `references/part-${SKILL_REFERENCES_TOTAL_LIMIT / SKILL_REFERENCE_LIMIT}.md`]);
  });

  it('derives a valid package id from the folder name', () => {
    expect(buildSkillCandidate('skills/Brand Kit/SKILL.md', '---\nname: 品牌规范\n---\n', 20, paths).packageId).toBe('brand-kit');
    expect(slugId('品牌')).toBe('');
  });

  it('flags documents over the backend limit', () => {
    const roomy = `---\nname: roomy\n---\n${'a'.repeat(30 * 1024)}`;
    expect(buildSkillCandidate('s/roomy/SKILL.md', roomy, roomy.length, []).problem).toBeNull();
    const big = `---\nname: big\n---\n${'a'.repeat(SKILL_DOCUMENT_LIMIT)}`;
    expect(buildSkillCandidate('s/big/SKILL.md', big, big.length, []).problem).toContain('超过');
    expect(buildSkillCandidate('s/huge/SKILL.md', null, 900_000, []).problem).toContain('文件过大');
  });
});

describe('front matter normalisation', () => {
  it('keeps only the keys the backend reads and folds block scalars', () => {
    const source = [
      '---',
      'name: "web-research"',
      'description: >',
      '  Search the web & summarise.',
      '  Use when <asked>.',
      'metadata:',
      '  author: someone',
      'allowed-tools:',
      '  - Read',
      '  - Bash(git:*)',
      '  - WebFetch',
      '---',
      '# Web research',
      'Body stays.',
    ].join('\r\n');
    const result = normalizeSkillDocument(source, 'fallback');
    expect(result.document).toBe('---\nname: web-research\ndescription: Search the web ＆ summarise. Use when ＜asked＞.\nallowed-tools: [Read, WebFetch]\n---\n# Web research\nBody stays.');
    expect(result.changed).toBe(true);
  });

  it('adds front matter to a plain markdown skill', () => {
    const result = normalizeSkillDocument('# Release notes\n\nWrite release notes from merged PRs.\n', 'release');
    expect(result.name).toBe('Release notes');
    expect(result.description).toBe('Write release notes from merged PRs.');
    expect(result.document.startsWith('---\nname: Release notes\ndescription: Write release notes from merged PRs.\n---\n')).toBe(true);
  });

  it('leaves an already clean document untouched', () => {
    const clean = '---\nname: pdf\ndescription: Fill forms\n---\nbody\n';
    expect(normalizeSkillDocument(clean, 'x')).toMatchObject({document: clean, changed: false});
  });
});

describe('MCP config import', () => {
  it('reads Claude Desktop / Cursor style configs', () => {
    const {servers, error} = parseMCPConfig(JSON.stringify({mcpServers: {
      filesystem: {command: 'npx', args: ['-y', '@modelcontextprotocol/server-filesystem', 'C:\\Users\\me'], env: {TOKEN: 'x'}},
      remote: {url: 'https://mcp.example.com/mcp', headers: {Authorization: 'Bearer x'}},
      legacy: {type: 'sse', url: 'https://old.example.com/sse'},
    }}));
    expect(error).toBeNull();
    expect(servers.map(server => [server.id, server.transport, server.problem === null])).toEqual([
      ['mcp-filesystem', 'stdio', true],
      ['mcp-remote', 'streamable_http', true],
      ['mcp-legacy', 'streamable_http', false],
    ]);
    expect(servers[0]?.args).toEqual(['-y', '@modelcontextprotocol/server-filesystem', 'C:\\Users\\me']);
    expect(servers[0]?.secretKeys).toEqual(['TOKEN']);
    expect(servers[1]?.secretKeys).toEqual(['Authorization']);
  });

  it('reads VS Code JSONC and Claude Code project configs', () => {
    const vscode = '{\n  // workspace servers\n  "servers": {"git": {"type": "stdio", "command": "uvx mcp-server-git",},},\n}';
    expect(parseMCPConfig(vscode).servers[0]).toMatchObject({id: 'mcp-git', command: 'uvx', args: ['mcp-server-git']});
    const claudeCode = JSON.stringify({projects: {'D:/repo': {mcpServers: {linear: {url: 'https://mcp.linear.app/mcp'}}}}});
    expect(parseMCPConfig(claudeCode).servers.map(server => server.name)).toEqual(['linear']);
  });

  it('accepts a single server object and reports unusable input', () => {
    expect(parseMCPConfig('{"command": "node", "args": ["server.js"]}', 'my tool').servers[0]?.id).toBe('mcp-my-tool');
    expect(parseMCPConfig('not json').error).not.toBeNull();
    expect(parseMCPConfig('{"theme": "dark"}').error).not.toBeNull();
  });
});

describe('helpers', () => {
  it('splits quoted command lines', () => {
    expect(splitCommandLine('npx -y "@scope/server name" --flag')).toEqual(['npx', '-y', '@scope/server name', '--flag']);
  });

  it('picks the next free revision', () => {
    expect(nextRevision([])).toBe('1');
    expect(nextRevision(['1', '2'])).toBe('3');
    expect(nextRevision(['1.0.0'])).toBe('2');
  });
});
