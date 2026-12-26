import type { components, paths } from './schema';

export type SharedSkillSource = components['schemas']['SharedSkillSource'];

const route = '/api/skill-sources/shared' satisfies keyof paths;

async function request(init?: RequestInit): Promise<SharedSkillSource> {
  const response = await fetch(route, { cache: 'no-store', ...init });
  if (!response.ok) throw new Error((await response.json().catch(()=>null))?.message ?? 'Could not load shared skill settings.');
  return response.json();
}

export const getSharedSkillSource = () => request();
export const putSharedSkillSource = (enabled: boolean) => request({
  method: 'PUT', headers: { 'Content-Type': 'application/json' }, body: JSON.stringify({ enabled }),
});
