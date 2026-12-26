// Deterministic approved Botworks fixture. Run against the local Vite server.
import { chromium } from '@playwright/test';
import { readFile, mkdir, writeFile } from 'node:fs/promises';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = fileURLToPath(new URL('../../../../', import.meta.url));
const reference = path.join(root, 'docs/design-docs/botworks-reference');
const output = process.env.BOTWORKS_CAPTURE_DIR || path.join(root, '.review/botworks-implementation');
const base = process.env.BOTWORKS_VISUAL_URL || 'http://127.0.0.1:9245';
await mkdir(output, { recursive: true });
const stamp = '2026-12-18T12:00:00Z';
const agent = (name, display_name) => ({ name, display_name, type: 'ward', ward: 'community', description: '', model: 'local/qwen3:32b', skills: true, memory_recall: true });
const session = { id: 'field', type: 'research', title: 'Field study', status: 'completed', agent: 'research', ward: 'community', created_at: stamp, updated_at: stamp };
const calls = ['Check Cedar Library','Check Union Hall','Check Market Annex','Write venue comparison'].map((goal,index)=>({id:'call-'+index,type:'function',function:{name:'bash',arguments:JSON.stringify({command:'echo '+goal})}}));
const rows = [
  { id: 'msg-user', seq: 1, role: 'user', content: 'Compare the three places for our weekend workshop. Which should we book?', created_at: stamp },
  { id:'tool-intents', seq:2, role:'assistant', content:'', agent:'research', tool_calls:JSON.stringify(calls), created_at:stamp },
  ...calls.map((call,index)=>({id:'tool-'+index,seq:3+index,role:'tool',agent:'research',tool_name:'bash',tool_call_id:call.id,content:'Completed',created_at:stamp})),
  { id: 'msg-output', seq: 7, role: 'assistant', content: '**Book Cedar Library.** It has the lowest fee and a step-free entrance. The main trade-off is capacity.', created_at: stamp, agent: 'research',
    surface: { message: { version: '1.0', createSurface: { surfaceId: 'msg-output', catalogId: 'https://karta.local/ui/catalog/v1', components: [
      { id: 'root', component: 'Column', children: ['block-1','sources'] },
      { id: 'block-1', component: 'Table', title: 'Venue comparison', columns: ['Venue', 'Fee', 'Seats'], rows: [['Cedar Library', '$30', '40'], ['Union Hall', '$65', '55'], ['Market Annex', '$90', '30']] },
      { id: 'sources', component: 'Sources', title:'Sources', columns:['Name','URL'], rows:[['Market Annex','https://market.example'],['Union Hall','https://union.example'],['Cedar Library','https://cedar.example']] },
    ] } } } },
];
const browser = await chromium.launch({ headless: true });
try {
  const page = await browser.newPage({ viewport: { width: 1280, height: 740 }, deviceScaleFactor: 1, colorScheme: 'light', reducedMotion: 'reduce' });
  await page.route(url=>url.pathname.startsWith('/api/'), route => route.fulfill({ status: 404, json: {} }));
  await page.route('**/api/ui/preferences**', route => route.fulfill({ json: { epoch: 1, appearance: { theme: 'signature', scheme: 'light', font_family: 'inter', font_size: 'default' }, layout: { left_width: 205, right_width: 265, left_mode: 'expanded', right_mode: 'docked', right_tab: 'outputs' } } }));
  await page.route('**/api/models', route => route.fulfill({ json: { models: [{ provider: 'local', id: 'qwen3:32b' }] } }));
  await page.route('**/api/chat/default-model', route => route.fulfill({ json: { model: 'local/qwen3:32b' } }));
  await page.route('**/api/agents', route => route.fulfill({ json: { agents: [agent('research','Research'), agent('builder','Builder'), agent('analyst','Analyst')] } }));
  await page.route(url=>url.pathname==='/api/sessions', route => route.fulfill({ json: { sessions: [session, { ...session, id: 'notes', title: 'Product notes', agent: 'builder' }], truncated: false } }));
  await page.route('**/api/sessions/field/state', route => route.fulfill({ json: { session, executions: [{ id: 'exec-root', role: 'root', agent: 'research', status: 'completed', started_at: stamp, tokens_in: 43000, tokens_out: 1000 }] } }));
  await page.route('**/api/sessions/field/draft', route => route.fulfill({ json: { text: '', revision: 0 } }));
  await page.route('**/api/chat/messages?**', route => route.fulfill({ json: { messages: rows, truncated: false, next_cursor: 7 } }));
  await page.route('**/api/sessions/field/events', route => route.fulfill({ contentType: 'text/event-stream', body: [
    'event: agent_step\ndata: '+JSON.stringify({ id: 'estimate', agent: 'root', execution_id: 'exec-root', text: 'engine: thinking · context 43000 est · budget 128000 · model local/qwen3:32b' }),
    'event: session\ndata: '+JSON.stringify({id:'terminal',kind:'session',execution_id:'exec-root',text:'run completed'}),
    'event: delegation_completed\ndata: '+JSON.stringify({id:'handoff',kind:'delegation_completed',timestamp:stamp,execution_id:'exec-child',delegation:{child_agent:'builder',execution_id:'exec-child',status:'completed',handoff:{status:'COMPLETED',outcome:'SUCCEEDED',response:{summary:'Saved venue comparison'},next_steps:[],artifacts:[{path:'outputs/venue-comparison.csv',state:'WRITE_OBSERVED'}]}}}),
    'event: replay_done\ndata: {}'
  ].join('\n\n')+'\n\n' }));
  await page.goto(base+'/research/field');
  await page.locator('[data-message-id=msg-output]').waitFor({timeout:5000});
  await page.getByRole('tabpanel',{ name:'Outputs' }).waitFor();
  await page.evaluate(()=>document.fonts.ready);
  const candidate = path.join(output,'workbench.png');
  await page.screenshot({ path:candidate, animations:'disabled' });
  const measured = await page.evaluate(() => Object.fromEntries(Object.entries({ chrome:'.workspace-brand', rail:'.nav-footer', index:'.conversation-sidebar', conversation:'.main-column', header:'.workspace-header', transcript:'.transcript', composer:'.composer', inspector:'.right-panel' }).map(([key,sel])=>{
    const node=document.querySelector(sel);const box=node?.getBoundingClientRect();return [key,box?{x:box.x,y:box.y,w:box.width,h:box.height,background:getComputedStyle(node).backgroundColor}:null];
  })));
  const images = await Promise.all([readFile(path.join(reference,'captures/workbench.png')),readFile(candidate)]);
  const diff = await page.evaluate(async ([a,b])=>{
    const load=async x=>{const i=new Image();i.src='data:image/png;base64,'+x;await i.decode();return i;};
    const [first,second]=await Promise.all([load(a),load(b)]);
    const w=1280,h=740;
    const canvas=document.createElement('canvas');canvas.width=w;canvas.height=h;
    const c=canvas.getContext('2d');c.drawImage(first,0,0);const x=c.getImageData(0,0,w,h);c.clearRect(0,0,w,h);c.drawImage(second,0,0);const y=c.getImageData(0,0,w,h);
    let count=0;for(let i=0;i<x.data.length;i+=4){const changed=Math.max(...[0,1,2].map(j=>Math.abs(x.data[i+j]-y.data[i+j])))>8;if(changed){count++;y.data[i]=255;y.data[i+1]=25;y.data[i+2]=25;}else{y.data[i]=Math.round(y.data[i]*.45);y.data[i+1]=Math.round(y.data[i+1]*.45);y.data[i+2]=Math.round(y.data[i+2]*.45);}}
    c.putImageData(y,0,0);return {fraction:count/(w*h),png:canvas.toDataURL().split(',')[1]};
  },images.map(i=>i.toString('base64')));
  await writeFile(path.join(output,'workbench-diff.png'),Buffer.from(diff.png,'base64'));
  await writeFile(path.join(output,'geometry.json'),JSON.stringify({ measured, rawPixelDifference:diff.fraction },null,2));
  await page.getByRole('button',{name:/Context window, /}).click();
  await page.locator('#composer-context-window').screenshot({path:path.join(output,'context-window.png'),animations:'disabled'});
  await page.getByRole('button',{name:'Close context window'}).click();
  await page.getByRole('tab',{name:'Log'}).click();
  await page.screenshot({path:path.join(output,'log.png'),animations:'disabled'});
  await page.getByRole('tab',{name:'Outputs'}).click();
  await page.getByRole('button',{name:'Float result',exact:true}).click();
  await page.getByRole('dialog',{name:'Venue comparison'}).screenshot({path:path.join(output,'floating-result.png'),animations:'disabled'});
  await page.keyboard.press('Escape');
  await page.locator('#composer-input').fill('Retained draft');
  for (const mode of ['focus','pocket','monitor']) {
    if (mode === 'monitor') {
      await page.getByRole('button',{name:'Choose workspace mode',exact:true}).first().click();
    }
    await page.getByRole('button',{name:'Window modes',exact:true}).click();
    await page.getByRole('button',{name:mode[0].toUpperCase()+mode.slice(1),exact:true}).click();
    await page.locator('.botworks-shell[data-window-mode="'+mode+'"]').waitFor();
    await page.locator('.botworks-shell').screenshot({path:path.join(output,mode+'.png'),animations:'disabled'});
  }
  await page.getByRole('button',{name:'Choose workspace mode',exact:true}).first().click();
  await page.getByRole('button',{name:'Window modes',exact:true}).click();
  await page.getByRole('button',{name:'Workbench',exact:true}).click();
  const draft=await page.locator('#composer-input').inputValue();
  if(draft!=='Retained draft') throw Error('Draft was lost during mode transitions');
  console.log('Captured Workbench: '+(diff.fraction*100).toFixed(2)+'% raw differing pixels; '+output);
} finally { await browser.close(); }
