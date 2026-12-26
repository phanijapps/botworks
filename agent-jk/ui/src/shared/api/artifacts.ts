import type { components, paths } from './schema';
import { getJSON } from './client';

export type Artifact = components['schemas']['Artifact'];
export type ArtifactRevision = components['schemas']['ArtifactRevision'];
export type ArtifactSettings = components['schemas']['ArtifactSettings'];

export async function getArtifactSettings(): Promise<ArtifactSettings> {
  return await getJSON('/api/artifacts/settings' satisfies keyof paths) as ArtifactSettings;
}

export async function listArtifacts(session?: string): Promise<Artifact[]> {
  const path = '/api/artifacts' satisfies keyof paths;
  return await getJSON(path + (session ? '?session_id=' + encodeURIComponent(session) : '')) as Artifact[];
}

export async function updateArtifactSettings(settings: ArtifactSettings): Promise<ArtifactSettings> {
  const path = '/api/artifacts/settings' satisfies keyof paths;
  const response = await fetch(path, {method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify(settings)});
  if(!response.ok) throw new Error('Could not update artifact settings.');
  return await response.json() as ArtifactSettings;
}

export function artifactViewer(id: string, revision?: string) {
  return '/a/'+encodeURIComponent(id)+(revision?'/v/'+encodeURIComponent(revision):'');
}

export function artifactReference(path: string): { id: string; revision: string } | undefined {
  const match = /^\/a\/([^/]+)(?:\/v\/([^/]+))?\/?$/.exec(path);
  if (!match) return;
  try {
    return { id: decodeURIComponent(match[1]), revision: match[2] ? decodeURIComponent(match[2]) : '' };
  } catch { return; }
}

export function artifactContent(id: string, revision?: string, preview=false) {
  const root='/api/artifacts/'+encodeURIComponent(id);
  return revision ? root+'/revisions/'+encodeURIComponent(revision)+'/content'+(preview?'?preview=true':'') : root+'/content';
}

export async function setArtifactPublication(id: string, revision: string, published: boolean): Promise<Artifact> {
  const response=await fetch('/api/artifacts/'+encodeURIComponent(id)+'/publication',{method:'PUT',headers:{'Content-Type':'application/json'},body:JSON.stringify({revision_id:revision,published})});
  if(!response.ok)throw new Error('Could not update publication.');
  return await response.json() as Artifact;
}

export async function deleteArtifact(id: string): Promise<void> {
  const response=await fetch('/api/artifacts/'+encodeURIComponent(id),{method:'DELETE'});
  if(!response.ok)throw new Error('Could not delete artifact.');
}

export async function readArtifactText(id:string, revision:string, signal:AbortSignal):Promise<string>{
  const response=await fetch(artifactContent(id,revision),{signal});
  if(!response.ok)throw new Error('Artifact preview unavailable.');
  const size=Number(response.headers.get('Content-Length')||0);
  if(size>4*1024*1024)throw new Error('Artifact is too large to preview.');
  const body=await response.blob();
  if(body.size>4*1024*1024)throw new Error('Artifact is too large to preview.');
  return body.text();
}

export type ArtifactInteractiveSession=components['schemas']['ArtifactInteractiveSession'];
export type ArtifactInteractiveInput=components['schemas']['ArtifactInteractiveInput'];
export type ArtifactShare=components['schemas']['ArtifactShare'];
export type ArtifactShareReceipt=components['schemas']['ArtifactShareReceipt'];

function revisionPath(id:string,revision:string){return '/api/artifacts/'+encodeURIComponent(id)+'/revisions/'+encodeURIComponent(revision);}
export function isOffice(filename:string){return /\.(pptx?|docx?|xlsx?|odp|odt|ods)$/i.test(filename);}
export async function officePreview(id:string,revision:string,signal:AbortSignal):Promise<Blob>{
 const response=await fetch(revisionPath(id,revision)+'/preview',{signal});
 if(!response.ok)throw new Error('Office preview unavailable. Download the original.');
 return response.blob();
}
export async function startInteractive(id:string,revision:string,width:number,height:number,signal:AbortSignal):Promise<ArtifactInteractiveSession>{
 const response=await fetch(revisionPath(id,revision)+'/interactive',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({width,height}),signal});
 if(!response.ok)throw new Error('Interactive preview unavailable.');
 return response.json() as Promise<ArtifactInteractiveSession>;
}
export async function interactiveFrame(session:ArtifactInteractiveSession,input?:ArtifactInteractiveInput,signal?:AbortSignal):Promise<Blob>{
 const path='/api/artifacts/interactive/'+encodeURIComponent(session.id)+(input?'/input':'');
 const response=await fetch(path,{method:input?'POST':'GET',headers:{'X-Artifact-Token':session.token,...(input?{'Content-Type':'application/json'}:{})},body:input?JSON.stringify(input):undefined,signal});
 if(!response.ok)throw new Error('Interactive session ended. Reopen the preview.');
 return response.blob();
}
export async function closeInteractive(session:ArtifactInteractiveSession):Promise<void>{
 await fetch('/api/artifacts/interactive/'+encodeURIComponent(session.id),{method:'DELETE',headers:{'X-Artifact-Token':session.token}}).catch(()=>undefined);
}
export async function listShares(id:string):Promise<ArtifactShare[]>{
 return await getJSON('/api/artifacts/'+encodeURIComponent(id)+'/shares') as ArtifactShare[];
}
export async function createShare(id:string,revision:string,hours:number):Promise<ArtifactShareReceipt>{
 const response=await fetch('/api/artifacts/'+encodeURIComponent(id)+'/shares',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({revision_id:revision,hours})});
 if(!response.ok)throw new Error('Could not create guest link. Check artifact sharing settings.');
 return response.json() as Promise<ArtifactShareReceipt>;
}
export async function revokeShare(id:string,share:string):Promise<void>{
 const response=await fetch('/api/artifacts/'+encodeURIComponent(id)+'/shares/'+encodeURIComponent(share),{method:'DELETE'});
 if(!response.ok)throw new Error('Could not revoke guest link.');
}

export function isMarkdown(revision: ArtifactRevision): boolean {
  const mime = revision.mime.split(';')[0].trim().toLowerCase();
  return ['text/markdown','text/x-markdown'].includes(mime) || (['text/plain','application/octet-stream'].includes(mime) && /\.(md|markdown)$/i.test(revision.filename));
}

export function artifactThumbnail(id: string, revision: string): string {
  return revisionPath(id, revision) + '/thumbnail';
}
