import type {EmployeeModelCatalog, EmployeeModelProvider} from './workbench';

export const companyDefaultModel = 'company-default';

const transportNames: Record<EmployeeModelProvider, string> = {codex: 'Codex', opencode: 'OpenCode'};

type ModelOption = Readonly<{model: string; value: string; label: string; efforts: readonly string[]}>;
export type EmployeeModelGroup = Readonly<{provider: EmployeeModelProvider; label: string; options: ReadonlyArray<ModelOption>; unavailable?: string}>;

export function employeeModelGroups(catalog: EmployeeModelCatalog | undefined): ReadonlyArray<EmployeeModelGroup> {
  const encoder = new TextEncoder();
  return (catalog?.providers ?? []).map(group => {
    const choices = new Map<string, ModelOption>();
    for (const entry of group.models) {
      const effort = entry.defaultReasoningEffort.trim();
      const value = `${group.provider}:${entry.model}${effort ? `#${effort}` : ''}`;
      if (encoder.encode(value).length > 200 || choices.has(entry.model)) continue;
      const label = entry.displayName.toLowerCase() === entry.model.toLowerCase() ? entry.model : `${entry.displayName}（${entry.model}）`;
      choices.set(entry.model, {model: entry.model, value, label, efforts: entry.supportedReasoningEfforts.map(item => item.reasoningEffort)});
    }
    return {provider: group.provider, label: transportNames[group.provider], options: [...choices.values()], unavailable: group.unavailable};
  });
}

export function savedEmployeeModel(profile: string) {
  const split = profile.indexOf(':');
  const provider = profile.slice(0, split);
  if (split < 1 || (provider !== 'codex' && provider !== 'opencode')) return null;
  const configured = profile.slice(split + 1);
  const suffix = configured.lastIndexOf('#');
  const model = suffix === -1 ? configured : configured.slice(0, suffix);
  const effort = suffix === -1 ? '' : configured.slice(suffix + 1);
  return {provider, model, effort, label: `${transportNames[provider]} · ${model}${effort ? `（${effort}）` : ''}`};
}
