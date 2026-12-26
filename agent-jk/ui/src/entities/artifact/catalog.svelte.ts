import { getArtifactSettings, listArtifacts, updateArtifactSettings, type Artifact, type ArtifactSettings } from '../../shared/api/artifacts';

import { clearCardPreviews } from './card-preview';

let policy = $state<ArtifactSettings | undefined>();
let items = $state<Artifact[]>([]);
let error = $state('');
let loading = $state(false);
let generation = 0;

async function refresh() {
  const round = ++generation;
  loading = true;
  try {
    const next = await getArtifactSettings();
    const catalog = next.enabled ? await listArtifacts() : [];
    if(round === generation) { if (!next.enabled || !next.rich_previews || items.some(old => old.published && !catalog.some(a => a.id === old.id && a.published))) clearCardPreviews(); policy = next; items = catalog; error = ''; }
  } catch(cause) {
    if(round === generation) error = cause instanceof Error ? cause.message : 'Could not load artifacts.';
  } finally {
    if(round === generation) loading = false;
  }
}

async function refreshPolicy() {
  try {
    const next = await getArtifactSettings();
    if (!next.enabled || !next.rich_previews) clearCardPreviews();
    if (policy?.enabled !== next.enabled) {
      policy = next;
      if (!next.enabled) items = [];
      await refresh();
    } else policy = next;
  } catch { /* keep the last confirmed settings during a transient disconnect */ }
}

async function configure(next: ArtifactSettings) {
  const result = await updateArtifactSettings(next);
  policy = result;
  if (!result.enabled || !result.rich_previews) clearCardPreviews();
  if (!result.enabled) items = [];
  await refresh();
}

export const artifactCatalog = {
  get policy(){return policy;}, get enabled(){return policy?.enabled === true;}, get items(){return items;},
  get error(){return error;},get loading(){return loading;}, refresh, refreshPolicy, configure,
};
