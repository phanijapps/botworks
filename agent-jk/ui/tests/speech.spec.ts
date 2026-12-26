import { test, expect } from './helpers';

function wav() {
  const frames = 24000 * 2;
  const b = Buffer.alloc(44 + frames * 2);
  b.write('RIFF', 0); b.writeUInt32LE(b.length - 8, 4); b.write('WAVEfmt ', 8);
  b.writeUInt32LE(16, 16); b.writeUInt16LE(1, 20); b.writeUInt16LE(1, 22);
  b.writeUInt32LE(24000,24); b.writeUInt32LE(48000,28); b.writeUInt16LE(2,32); b.writeUInt16LE(16,34);
  b.write('data',36); b.writeUInt32LE(frames*2,40);
  return b;
}

test('read aloud uses the saved reply ID and supports selecting another installed profile', async ({ page }) => {
  const profiles = ['kokoro-v1','kokoro-v2'].map(id=>({id,name:id,engine:'sherpa-onnx',model:'Kokoro',version:id,voices:[{id:'0',name:'Maple'}],ready:true}));
  let selected={profile_id:'kokoro-v1',voice_id:'0',speed:1};
  let requested=0, cancelled=0;
  await page.route('**/api/models', r=>r.fulfill({json:{models:[{provider:'local',id:'fixture'}]}}));
  await page.route('**/api/chat/default-model',r=>r.fulfill({json:{model:'local/fixture'}}));
  await page.route(url=>url.pathname==='/api/chat/messages',r=>r.fulfill({json:{messages:[
    {id:'question',seq:1,role:'user',content:'Question',created_at:'2026-12-18T00:00:00Z'},
    {id:'reply',seq:2,role:'assistant',content:'A saved reply.',created_at:'2026-12-18T00:00:00Z'},
  ],next_cursor:2,truncated:false}}));
  await page.route('**/api/speech/status',r=>r.fulfill({json:{profiles,selected}}));
  await page.route('**/api/speech/default',r=>{selected=r.request().postDataJSON(); return r.fulfill({json:{profiles,selected}});});
  await page.route('**/api/speech/preview',r=>r.fulfill({status:202,json:{id:'job',token:'opaque',state:'preparing',ready_segments:0,total_segments:1}}));
  await page.route('**/api/sessions/default/messages/reply/speech',r=>{requested++; return r.fulfill({status:202,json:{id:'job',token:'opaque',state:'preparing',ready_segments:0,total_segments:1}});});
  await page.route('**/api/speech/jobs/job',r=>{
    expect(r.request().headers()['x-speech-token']).toBe('opaque');
    if(r.request().method()==='DELETE'){cancelled++;return r.fulfill({status:204});}
    return r.fulfill({json:{id:'job',state:'completed',ready_segments:1,total_segments:1}});
  });
  await page.route('**/api/speech/jobs/job/segments/0',r=>r.fulfill({contentType:'audio/wav',body:wav()}));
  await page.goto('/');
  await page.getByRole('button',{name:'Read aloud',exact:true}).click();
  await expect.poll(()=>requested).toBe(1);
  await expect(page.getByRole('button',{name:'Pause speech'})).toBeVisible();
  await page.getByRole('button',{name:'Pause speech'}).click();
  await expect(page.getByRole('button',{name:'Resume speech'})).toBeVisible();
  await page.getByRole('button',{name:'Resume speech'}).click();
  await page.getByRole('button',{name:'Stop speech'}).click();
  await expect.poll(()=>cancelled).toBeGreaterThan(0);
  await page.getByRole('button',{name:'Settings',exact:true}).click();
  await page.getByRole('button',{name:'Speech',exact:true}).click();
  await page.getByLabel('Engine and model').selectOption('kokoro-v2');
  await expect(page.getByRole('button',{name:'Use as default'})).toBeDisabled();
  await page.getByRole('button',{name:'Preview voice'}).click();
  await expect(page.getByText('Preview complete', {exact:true})).toBeVisible({timeout:10000});
  await page.getByRole('button',{name:'Use as default'}).click();
  await expect(page.getByRole('status').getByText('Default voice updated.')).toBeVisible();
  expect(selected.profile_id).toBe('kokoro-v2');
});
