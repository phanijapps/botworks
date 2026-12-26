export const sections = ['Appearance', 'Providers', 'Speech', 'Artifacts', 'MCP', 'Skills', 'Components', 'Logging', 'Advanced'] as const;
export type Section = typeof sections[number];
