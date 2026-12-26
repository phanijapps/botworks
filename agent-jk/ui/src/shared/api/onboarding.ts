import type { components, paths } from './schema';

export type OnboardingState = components['schemas']['OnboardingState'];
export type OnboardingUpdate = components['schemas']['OnboardingUpdate'];
export type OnboardingCollection = components['schemas']['OnboardingCollection'];
type SkillInstallResult = components['schemas']['SkillInstallResult'];

const route = '/api/onboarding' satisfies keyof paths;
const skillsRoute = '/api/onboarding/skills' satisfies keyof paths;

async function request<T>(path: string, init?: RequestInit): Promise<T> {
  const response = await fetch(path, {cache:'no-store', ...init});
  if (!response.ok) {
    const body = await response.json().catch(() => null);
    throw new Error(body?.message || body?.error?.message || 'Could not reach assistant setup.');
  }
  return response.json();
}
export const getOnboarding = () => request<OnboardingState>(route);
export const putOnboarding = (body: OnboardingUpdate) => request<OnboardingState>(route, {
  method:'PUT', headers:{'Content-Type':'application/json'}, body:JSON.stringify(body),
});
export const installOnboardingSkills = (skills: string[]) => request<SkillInstallResult>(skillsRoute, {
  method:'POST', headers:{'Content-Type':'application/json'}, body:JSON.stringify({skills}),
});
