const win=document.querySelector('#window');
const modeButtons=[...document.querySelectorAll('[data-mode]')];
const modes=['pocket','focus','workbench','monitor'];
const notes={
  pocket:['450 × 104','A quick prompt stays within reach while the rest of the desktop remains yours.'],
  focus:['560 × 680','A single conversation. Expand whenever you need a larger workspace.'],
  workbench:['1280 × 740','A full workspace with a title bar that belongs to the app.'],
  monitor:['390 × 210','Contract a live run to this compact monitor while it continues working.']
};
let mode='workbench',runTimers=[],pinned=false;
function setMode(next){
  if(!modes.includes(next))return;
  mode=next;
  win.hidden=false;
  document.querySelector('#reopen').hidden=true;
  win.className='window '+next;
  document.querySelector('#dimensions').textContent=notes[next][0];
  document.querySelector('#mode-note').textContent=notes[next][1];
  for(const button of modeButtons.filter(b=>b.closest('.mode-switch')))button.setAttribute('aria-pressed',String(button.dataset.mode===next));
  document.querySelector('#context-pop').hidden=true;
  document.querySelector('#context-trigger').setAttribute('aria-expanded','false');
}
function selectTab(tab){
  document.querySelector('#output-pane').hidden=tab!=='outputs';
  document.querySelector('#log-pane').hidden=tab!=='log';
  document.querySelectorAll('.tabs button').forEach(button=>button.classList.toggle('active',button.dataset.tab===tab));
  if(mode!=='workbench')setMode('workbench');
}
function run(){
  runTimers.forEach(clearTimeout);
  const prompt=document.querySelector(mode==='pocket'?'#pocket-prompt':'#prompt');
  if(prompt.value.trim()){
    document.querySelector('.user-message').textContent=prompt.value.trim();
    prompt.value='';
  }
  setMode('monitor');
  const steps=[['Reading source material',25],['Comparing available options',52],['Preparing the context',76],['Result ready',100]];
  const tick=(step)=>{document.querySelector('#run-step').textContent=step[0];document.querySelector('#run-percent').textContent=step[1]+'%';document.querySelector('#run-fill').style.width=step[1]+'%';document.querySelector('#run-status').textContent=step[1]===100?'Completed · result ready':'Working in the background';};
  tick(steps[0]);
  runTimers=steps.slice(1).map((step,i)=>setTimeout(()=>tick(step),1200*(i+1)));
}
document.addEventListener('click',e=>{
  const b=e.target.closest('button');if(!b)return;
  if(b.dataset.mode){setMode(b.dataset.mode);return;}
  if(b.dataset.tab){selectTab(b.dataset.tab);return;}
  switch(b.dataset.action){
    case 'toggle':setMode(mode==='workbench'?'focus':'workbench');break;
    case 'contract':setMode(mode==='workbench'?'focus':'pocket');break;
    case 'expand':setMode(mode==='pocket'||mode==='monitor'?'focus':'workbench');break;
    case 'maximize':win.classList.toggle('maximized');break;
    case 'pin':pinned=!pinned;b.setAttribute('aria-pressed',String(pinned));document.querySelector('#mode-note').textContent=pinned?'Pinned above other windows (native behavior preview).':notes[mode][1];break;
    case 'close':win.hidden=true;document.querySelector('#reopen').hidden=false;break;
    case 'context':{const pop=document.querySelector('#context-pop');pop.hidden=!pop.hidden;document.querySelector('#context-trigger').setAttribute('aria-expanded',String(!pop.hidden));break;}
    case 'detach':{const panel=document.querySelector('#floating');panel.hidden=!panel.hidden;break;}
    case 'outputs':selectTab('outputs');break;
    case 'run':run();break;
    case 'stop':runTimers.forEach(clearTimeout);document.querySelector('#run-status').textContent='Stopped';document.querySelector('#run-step').textContent='Task stopped';break;
    case 'notice':b.textContent='Saved';break;
    case 'close-brand':document.querySelector('#icon-study').close();break;
  }
  if(b.id==='brand-preview')document.querySelector('#icon-study').showModal();
});
document.addEventListener('keydown',e=>{
  if(e.key==='Escape'){document.querySelector('#context-pop').hidden=true;document.querySelector('#context-trigger').setAttribute('aria-expanded','false');document.querySelector('#floating').hidden=true;}
  if(e.key==='Enter'&&e.target.id==='pocket-prompt'){e.preventDefault();run();}
});
