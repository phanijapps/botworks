import { createServer } from 'node:http';
import { readFile } from 'node:fs/promises';
import { extname, resolve, dirname } from 'node:path';
import { fileURLToPath } from 'node:url';

const base = dirname(fileURLToPath(import.meta.url));
const dist = process.argv[2];
const stamp = '2026-12-15T14:00:00Z';
const makeSession = (id, title, agent, status = 'completed') => ({
  id, title, agent, type: agent ? 'research' : 'chat', status, is_warden: false,
  ward: agent ? 'community' : undefined, created_at: stamp, updated_at: stamp,
});
const sessions = [makeSession('venue','Repair café venue','local-research'),
  makeSession('hours','Tool library hours','local-research'), makeSession('default','Quick Chat')];
const root = 'exec-root-venue';
const agents = [
  { name:'local-research', type:'ward', display_name:'Local Research', ward:'community', model:'local/qwen3:32b', description:'Compares sources and prepares evidence.' },
  { name:'project-planner', type:'ward', display_name:'Project Planner', ward:'community', description:'Turns decisions into plans.' },
  { name:'reviewer', type:'companion', description:'Checks sources.' },
];
const blocks = [
  {id:'summary',component:'Summary',title:'Venue comparison',text:'Cedar Library'},
  {id:'metrics',component:'Metrics',title:'Cedar Library details',columns:['Room fee','Seats'],rows:[['$30','40']]},
  {id:'venues',component:'Table',title:'Venue details',columns:['Venue','Room fee','Seats'],rows:[['Cedar Library','$30','40'],['Union Hall','$65','55'],['Market Annex','$90','30']]},
  {id:'sources',component:'Sources',title:'View 3 sources',columns:['Source','Finding'],rows:[['Cedar Library listing','Room fee and access'],['Union Hall listing','Room fee and seating'],['Market Annex listing','Room fee and seating']]},
];
const surface = { message:{version:'1.0',createSurface:{surfaceId:'msg-answer',catalogId:'https://karta.local/ui/catalog/v2',components:[{id:'root',component:'Column',children:blocks.map(b=>b.id)},...blocks]}} };
const row = (sid, id, seq, role, content, extra = {}) => ({
  id, seq, role, content, created_at:stamp, execution_id:'exec-root-'+sid, ...extra,
});
const call = (id, name, args) => ({id,type:'function',function:{name,arguments:JSON.stringify(args)}});
const messages = new Map([
  ['venue',[
    row('venue','msg-question',1,'user','Compare the three venues and pick the best one for our first repair café.'),
    row('venue','msg-lookup',2,'assistant','',{tool_calls:JSON.stringify([call('lookup','bash',{command:'karta mcp call venues list'})])}),
    row('venue','msg-evidence',3,'tool','Compared three venue listings.',{tool_name:'bash',tool_call_id:'lookup'}),
    row('venue','msg-answer',4,'assistant','**Book Cedar Library.** It has the lowest room fee and a level entrance. Confirm the number of power outlets before you reserve it.',{surface,agent:'local-research'}),
  ]],
  ['hours',[row('hours','hours-question',1,'user','What are the tool library hours?'),row('hours','hours-answer',2,'assistant','The tool library is open Saturday from 10 a.m. to 2 p.m.')]],
  ['default',[row('default','quick-question',1,'user','What should I bring to the repair café?'),row('default','quick-answer',2,'assistant','Bring the item, its accessories, and any manuals you have.')]],
]);
const productionPreview = process.env.PREVIEW_PRODUCTION === '1';
const prefs = {
  epoch:1,
  layout:{left_width:214,right_width:productionPreview ? 255 : 280,left_mode:'expanded',left_last_shown:'expanded',right_mode:'docked',right_tab:'work'},
  appearance:{theme:productionPreview ? 'signature' : 'graphite',scheme:'light'},
};
const types={'.js':'text/javascript','.css':'text/css','.html':'text/html','.webmanifest':'application/manifest+json','.png':'image/png','.ico':'image/x-icon','.woff2':'font/woff2','.svg':'image/svg+xml'};
const sendJSON=(res,value,status=200)=>{res.writeHead(status,{'Content-Type':'application/json','Cache-Control':'no-store'});res.end(JSON.stringify(value));};
const payload=async req=>{let body='';for await(const chunk of req)body+=chunk;return body?JSON.parse(body):{};};
const sse=(res,event,data)=>{res.writeHead(200,{'Content-Type':'text/event-stream','Cache-Control':'no-store'});res.end('event: '+event+'\ndata: '+JSON.stringify(data)+'\n\n');};

createServer(async (req,res)=>{
  try {
    const url=new URL(req.url,'http://localhost');
    const p=url.pathname;
    if(p==='/healthz') return sendJSON(res,{status:'ok'});
    if(p==='/preview.css') {res.writeHead(200,{'Content-Type':'text/css'});return res.end(await readFile(resolve(base,'preview.css')));}
    if(p==='/api/models') return sendJSON(res,{models:[
      {provider:'local',id:'qwen3:32b',context_window:32768},
      {provider:'local',id:'gemma3:12b',context_window:32768},
      {provider:'cloud',id:'claude-sonnet',context_window:200000},
    ]});
    if(p==='/api/chat/default-model') return sendJSON(res,{model:'local/qwen3:32b'});
    if(p==='/api/providers') return sendJSON(res,{providers:[]});
    if(p==='/api/agents' && req.method==='GET') return sendJSON(res,{agents,load_errors:[]});
    if(p.startsWith('/api/agents/') && req.method==='GET') {
      const agent=agents.find(item=>item.name===p.split('/').at(-1));
      if(agent) return sendJSON(res,{...agent,system_prompt:'Review sources and prepare a concise recommendation.',memory_recall:true,skills:true});
    }
    if(p==='/api/wards') return sendJSON(res,{wards:[{name:'community',lint_status:'clean',archetype:'research'}],vault_root:'/preview'});
    if(p.startsWith('/api/ui/preferences')) {
      if(req.method==='PUT') {const data=await payload(req); if(data.layout)prefs.layout=data.layout;if(data.appearance)prefs.appearance=data.appearance;}
      return sendJSON(res,prefs);
    }
    if(p==='/api/sessions') {
      if(req.method==='POST') {
        const body=await payload(req);const session=makeSession('preview-'+Date.now(),'New chat',body.agent,'created');
        sessions.unshift(session);return sendJSON(res,session,201);
      }
      return sendJSON(res,{sessions,truncated:false});
    }
    if(p.endsWith('/state')&&p.startsWith('/api/sessions/')) {
      const session=sessions.find(s=>s.id===p.split('/')[3]);
      return sendJSON(res,session?{session,executions:session.id==='venue'?[{id:root,agent:'local-research',role:'root',status:'completed',started_at:stamp,finished_at:'2026-12-15T14:00:28Z',tokens_in:760,tokens_out:238}]:[]}:{},session?200:404);
    }
    if(p.endsWith('/events')&&p.startsWith('/api/sessions/')) {
      res.writeHead(200,{'Content-Type':'text/event-stream','Cache-Control':'no-store'});res.write('event: replay_done\ndata: {}\n\n');
      const pulse=setInterval(()=>res.write(': preview\n\n'),15000);
      res.on('close',()=>clearInterval(pulse)); return;
    }
    if(p==='/api/chat/messages' && req.method==='GET') {
      const rows=messages.get(url.searchParams.get('session_id')||'default')||[];
      return sendJSON(res,{messages:rows.filter(item=>item.seq>Number(url.searchParams.get('after_seq')||0)),next_cursor:rows.at(-1)?.seq||0,truncated:false});
    }
    if((p==='/api/chat/messages'||p==='/api/chat/send')&&req.method==='POST') {
      const body=await payload(req),sid=body.session_id||'default';
      const rows=messages.get(sid)||[],start=rows.length;
      const addition=[row(sid,'msg-prompt-'+Date.now(),start+1,'user',body.text),row(sid,'msg-response-'+Date.now(),start+2,'assistant','This is a sample reply from the mockup.')];
      messages.set(sid,[...rows,...addition]);
      const exchange={messages:addition,end_cursor:start+2};
      return p.endsWith('/send')?sse(res,'chat_exchange',exchange):sendJSON(res,exchange);
    }
    if(p.startsWith('/api/')) return sendJSON(res,{},404);
    if(p==='/sw.js') {res.writeHead(200,{'Content-Type':'text/javascript'});return res.end('self.addEventListener("install",()=>self.skipWaiting());');}
    const requested=resolve(dist,'.'+p);
    if(p!=='/'&&requested.startsWith(dist+'/')&&types[extname(requested)]) {
      try {const data=await readFile(requested);res.writeHead(200,{'Content-Type':types[extname(requested)]});return res.end(data);}catch{}
    }
    const html=await readFile(resolve(dist,'index.html'),'utf8');
    res.writeHead(200,{'Content-Type':'text/html'});
    res.end(productionPreview ? html : html.replace('</head>','<link rel="stylesheet" href="/preview.css"></head>'));
  } catch(err) {
    console.error(err);
    if(!res.headersSent)sendJSON(res,{error:'Mockup request failed'},500);
    else res.end();
  }
}).listen(Number(process.env.PREVIEW_PORT||9258),'127.0.0.1');
