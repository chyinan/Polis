import {describe, expect, it} from 'vitest';
import {employeeModelGroups, savedEmployeeModel} from './employee-model-options';
import type {CodexModelOptionView} from './workbench';

const model = (id: string, effort: string): CodexModelOptionView => ({
  model: id, displayName: id, description: '', isDefault: false, defaultReasoningEffort: effort,
  supportedReasoningEfforts: ['low', 'medium', 'high'].map(reasoningEffort => ({reasoningEffort, description: ''})),
});

describe('employee model options', () => {
  it('returns one selection per model and retains provider-qualified OpenCode IDs', () => {
    const groups = employeeModelGroups({defaultProvider: 'codex', defaultModel: 'code', providers: [
      {provider: 'codex', models: [model('code', 'high'), model('code', 'high'), model('second', '')]},
      {provider: 'opencode', models: [model('vendor/nested/model:turbo', 'default')]},
    ]});
    expect(groups.flatMap(group => group.options.map(option => option.value))).toEqual(['codex:code#high', 'codex:second', 'opencode:vendor/nested/model:turbo#default']);
  });

  it('reads saved explicit effort and retains existing inheritance semantics for legacy roster strings', () => {
    expect(savedEmployeeModel('opencode:vendor/nested/model:turbo#high')).toMatchObject({provider: 'opencode', model: 'vendor/nested/model:turbo'});
    expect(savedEmployeeModel('codex:old')).toMatchObject({provider: 'codex', model: 'old'});
    expect(savedEmployeeModel('company-default')).toBeNull();
    expect(savedEmployeeModel('deterministic/fake')).toBeNull();
  });
});
