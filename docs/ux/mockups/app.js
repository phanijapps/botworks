const icons = {
  check:'<path d="m5 12 4 4L19 6"/>', lock:'<rect x="5" y="10" width="14" height="11" rx="2"/><path d="M8 10V7a4 4 0 0 1 8 0v3"/>',
  files:'<path d="M14 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V8z"/><path d="M14 2v6h6M8 13h8M8 17h6"/>',
  message:'<path d="M21 11.5a8.5 8.5 0 0 1-9 8.5 10 10 0 0 1-4-.9L3 21l1.9-5A9 9 0 1 1 21 11.5Z"/><path d="M8 10h8M8 14h6"/>',
  search:'<circle cx="10.5" cy="10.5" r="6.5"/><path d="m16 16 5 5"/>',
  plan:'<rect x="4" y="4" width="16" height="17" rx="2"/><path d="M8 4V2h8v2M8 10l1 1 2-2m2 1h4M8 16l1 1 2-2m2 1h4"/>',
  design:'<rect x="3" y="4" width="18" height="16" rx="2"/><path d="M3 8h18M9 8v12m4-7h5m-5 3h5"/>',
  folder:'<path d="M3 7a2 2 0 0 1 2-2h5l2 2h7a2 2 0 0 1 2 2v10H3z"/>',
  cloud:'<path d="M5 16a4 4 0 0 1 0-8 7 7 0 0 1 13-1 5 5 0 0 1 0 10H5"/>',
  local:'<rect x="3" y="4" width="18" height="13" rx="2"/><path d="M12 17v4M8 21h8"/>',
  key:'<circle cx="8" cy="8" r="4"/><path d="m11 11 9 9m-5-5 3-3m0 6 3-3"/>',
  chevron:'<path d="m6 9 6 6 6-6"/>', arrow:'<path d="M5 12h14m-6-6 6 6-6 6"/>',
  send:'<path d="M22 2 15 22l-4-9-9-4 20-7ZM22 2 11 13"/>',
  spark:'<path d="m12 3 2.1 6.9L21 12l-6.9 2.1L12 21l-2.1-6.9L3 12l6.9-2.1z"/>',
};
const icon = name => '<svg viewBox="0 0 24 24" aria-hidden="true">'+(icons[name]||icons.spark)+'</svg>';
const $ = id => document.getElementById(id);
const stages = ['Connect your AI','Make it yours','Choose skills','Start working'];
const params = new URLSearchParams(location.search);
let step = ({provider:0,personal:1,skills:2,chat:3})[params.get('step')] ?? 0;
let farthest = step, provider = 'chatgpt', connected = step>0, model = 'GPT chat model', assistant = 'My Assistant', person = '', role = '', interests = '', preferences = '', expanded = new Set(), draft = '', demoSent = false;
const selection = new Set(collections.filter(c=>c.recommended).flatMap(c=>c.skills.map(s=>s.name)));
const total = collections.flatMap(c=>c.skills).length;
const escape = s => String(s).replace(/[&<>"']/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'})[c]);
function setStep(next){step=Math.max(0,Math.min(3,next));farthest=Math.max(farthest,step);render();window.scrollTo({top:0,behavior:'instant'});$('heading')?.focus({preventScroll:true});}
function renderSteps(){
  $('steps').innerHTML=stages.map((s,i)=>'<button class="step '+(i===step?'active':i<step?'completed':'')+'" data-step="'+i+'" '+(i>farthest?'disabled':'')+' '+(i===step?'aria-current="step"':'')+'><span class="number">'+(i<step?icon('check'):i+1)+'</span>'+s+'</button>').join('');
  $('mobile-progress').innerHTML='<span>Step '+(step+1)+' of 4</span><div class="segments">'+stages.map((_,i)=>'<span class="'+(i<=step?'active':'')+'"></span>').join('')+'</div>';
  $('steps').querySelectorAll('button').forEach(b=>b.onclick=()=>setStep(Number(b.dataset.step)));
}
function intro(title,description){return '<div class="intro"><h1 id="heading" tabindex="-1">'+title+'</h1><p>'+description+'</p></div>';}
function footer(left,right){$('footer').innerHTML='<div class="footer-inner">'+left+'<div class="right-actions">'+right+'</div></div>';}
function primary(label,disabled=false){return '<button class="primary" id="next" '+(disabled?'disabled':'')+'>'+label+' '+icon('arrow')+'</button>';}
function providerScreen(){
 const choices=[['chatgpt','Sign in with ChatGPT','Use your supported ChatGPT account.','cloud'],['local','On this device','Connect an existing local AI service, such as Ollama.','local'],['online','Another AI service','Connect an online provider using an API key.','key']];
 $('surface').innerHTML=intro('Connect your AI','Choose the service that will power your assistant. You can change it later in Settings.')+'<div class="provider-list">'+choices.map(([id,title,desc,glyph])=>'<button class="provider '+(provider===id?'chosen':'')+'" data-provider="'+id+'" aria-pressed="'+(provider===id)+'"><span class="provider-icon">'+icon(glyph)+'</span><span><strong>'+title+'</strong><small>'+desc+'</small></span><span class="radio"></span></button>').join('')+'</div><div class="provider-details">'+(provider==='local'?'<label class="field"><span>Local service</span><input value="http://localhost:11434/v1" aria-label="Local service"></label>':provider==='online'?'<label class="field"><span>Provider</span><select><option>OpenAI-compatible service</option><option>OpenRouter</option><option>Other provider</option></select></label><label class="field"><span>API key</span><input type="password" placeholder="Enter key (demo only)" autocomplete="off"></label><details class="advanced"><summary>Advanced connection settings</summary><label class="field"><span>Service address</span><input value="" placeholder="https://example.com/v1"></label></details>':'')+(connected?'<div class="success">'+icon('check')+' Demo connection successful</div><label class="field"><span>Chat model</span><select id="model"><option>'+escape(model)+'</option><option>Another verified chat model</option></select></label>':'')+'<p class="notice">'+icon('lock')+'<span>Connection is simulated in this prototype. No credentials are collected or sent.</span></p></div>';
 footer('<span class="dim">About 5 minutes to get started</span>',primary(connected?'Continue':provider==='chatgpt'?'Continue with ChatGPT':'Connect and test'));
 document.querySelectorAll('[data-provider]').forEach(b=>b.onclick=()=>{provider=b.dataset.provider;connected=false;model=provider==='local'?'Local chat model':provider==='online'?'Online chat model':'GPT chat model';render();});
 if($('model'))$('model').onchange=e=>model=e.target.value;
 $('next').onclick=()=>{if(connected)setStep(1);else{connected=true;render();}};
}
function personalScreen(){
 $('surface').innerHTML=intro('Make it yours','Give your assistant a name and tell it a little about how you work. You can edit this anytime.')+'<div class="person-preview"><span class="avatar" id="avatar">'+escape(assistant.trim()[0]||'A')+'</span><div><strong id="preview-name">'+escape(assistant||'My Assistant')+'</strong><p class="dim" style="font-size:12px">Personal assistant · '+escape(model)+'</p></div></div><div class="form-grid"><label class="field full"><span>What should we call your assistant?</span><input id="assistant" value="'+escape(assistant)+'" placeholder="My Assistant" maxlength="60"></label><label class="field"><span>Your preferred name <small>(optional)</small></span><input id="person" value="'+escape(person)+'" placeholder="Alex"></label><label class="field"><span>Your role <small>(optional)</small></span><input id="role" value="'+escape(role)+'" placeholder="Product manager"></label><label class="field full"><span>What are you interested in? <small>(optional)</small></span><input id="interests" value="'+escape(interests)+'" placeholder="Product design, research, finance…"></label><label class="field full"><span>How do you like to work? <small>(optional)</small></span><textarea id="preferences" placeholder="Short summaries, clear action items, practical examples…">'+escape(preferences)+'</textarea></label></div><p class="notice">'+icon('lock')+'<span>Saved in your local assistant configuration. An online AI provider may receive these preferences when you use the assistant.</span></p>';
 footer('<button class="quiet" id="back">Back</button>',primary('Continue',!assistant.trim()));
 $('assistant').oninput=e=>{assistant=e.target.value;$('preview-name').textContent=assistant||'My Assistant';$('avatar').textContent=assistant.trim()[0]||'A';$('next').disabled=!assistant.trim()};
 $('person').oninput=e=>person=e.target.value;$('role').oninput=e=>role=e.target.value;$('interests').oninput=e=>interests=e.target.value;$('preferences').oninput=e=>preferences=e.target.value;
 $('back').onclick=()=>setStep(0);$('next').onclick=()=>setStep(2);
}
function skillsScreen(){
 $('surface').classList.add('skills-surface');
 $('surface').innerHTML=intro('Give your assistant skills','Choose useful collections for '+escape(assistant)+'. Explore individual skills if you want to tailor the starter pack.')+'<div class="packs-layout"><div><div class="pack-toolbar"><span class="counts">'+selection.size+' of '+total+' selected</span><button class="quiet" id="select-all">'+(selection.size===total?'Use recommended':'Select all')+'</button></div><div class="pack-list">'+collections.map((pack,i)=>{const count=pack.skills.filter(s=>selection.has(s.name)).length;return '<section class="pack"><div class="pack-row"><input type="checkbox" id="pack-'+i+'" data-pack="'+i+'" aria-label="Select '+pack.name+'" '+(count===pack.skills.length?'checked':'')+'><span class="pack-icon">'+icon(pack.icon)+'</span><label class="pack-main" for="pack-'+i+'"><strong>'+pack.name+'</strong><small>'+pack.description+'</small></label><span class="pack-count">'+count+'/'+pack.skills.length+'</span><button class="expand" aria-label="Show '+pack.name+' skills" aria-expanded="'+expanded.has(i)+'" data-expand="'+i+'">'+icon('chevron')+'</button></div>'+(expanded.has(i)?'<div class="skill-rows">'+pack.skills.map(s=>'<label class="skill-row"><input type="checkbox" data-skill="'+s.name+'" '+(selection.has(s.name)?'checked':'')+'><span><strong>'+s.label+'</strong><small>'+s.description+'</small></span></label>').join('')+'</div>':'')+'</section>'}).join('')+'</div></div><aside class="summary"><h2>Your starter pack</h2><div class="summary-num">'+selection.size+'</div><p>skills selected</p><hr><div class="summary-line">'+icon('check')+'<span>Curated from known skill sources</span></div><div class="summary-line">'+icon('check')+'<span>Bundled with Botworks after review</span></div><div class="summary-line">'+icon('check')+'<span>Manage anytime in Settings</span></div><hr><p class="summary-note">Some skills may need a local runtime or online access when first used.</p></aside></div>';
 footer('<button class="quiet" id="back">Back</button>','<span class="dim">'+selection.size+' selected</span>'+primary('Create my assistant'));
 document.querySelectorAll('[data-pack]').forEach(el=>{const pack=collections[+el.dataset.pack],count=pack.skills.filter(s=>selection.has(s.name)).length;el.indeterminate=count>0&&count<pack.skills.length;el.onchange=()=>{pack.skills.forEach(s=>el.checked?selection.add(s.name):selection.delete(s.name));skillsScreen();document.querySelector('[data-pack="'+el.dataset.pack+'"]')?.focus();};});
 document.querySelectorAll('[data-expand]').forEach(el=>el.onclick=()=>{const i=+el.dataset.expand;expanded.has(i)?expanded.delete(i):expanded.add(i);skillsScreen();document.querySelector('[data-expand="'+i+'"]')?.focus();});
 document.querySelectorAll('[data-skill]').forEach(el=>el.onchange=()=>{el.checked?selection.add(el.dataset.skill):selection.delete(el.dataset.skill);skillsScreen();document.querySelector('[data-skill="'+el.dataset.skill+'"]')?.focus();});
 $('select-all').onclick=()=>{const all=selection.size===total;selection.clear();collections.filter(c=>!all||c.recommended).flatMap(c=>c.skills).forEach(s=>selection.add(s.name));skillsScreen();$('select-all').focus()};
 $('back').onclick=()=>setStep(1);$('next').onclick=()=>setStep(3);
}
function chatScreen(){
 const suggestions=[['Summarize a meeting','Turn these sample meeting notes into decisions and action items.','message'],['Create a presentation','Create a five-slide overview of a new product idea.','files'],['Plan a product idea','Help me turn a new idea into a practical product plan.','plan'],['Prototype an idea','Make a clickable HTML prototype for a personal dashboard.','design'],['Research a question','Research a topic and give me a concise answer with sources.','search']];
 $('surface').innerHTML='<div class="welcome"><span class="avatar">'+escape(assistant.trim()[0]||'A')+'</span>'+intro('Hi'+(person?', '+escape(person):'')+'. I’m '+escape(assistant)+'.','I’m ready to help you write, understand, plan and create. Choose a first task or ask your own question.')+'<h2>Try something</h2><div class="suggestions">'+suggestions.map(([s,p,i],n)=>'<button class="suggestion" data-prompt="'+n+'">'+icon(i)+escape(s)+'</button>').join('')+'</div><div class="composer"><textarea id="draft" placeholder="Ask '+escape(assistant)+' anything…">'+escape(draft)+'</textarea><div class="composer-actions"><span>'+escape(model)+' · '+selection.size+' skills</span><button class="send" id="send" aria-label="Send demo message">'+icon('send')+'</button></div></div>'+(demoSent?'<div class="demo-result">Your message would now be sent to your assistant in Botworks. This prototype does not run a model or create files.</div>':'')+'</div>';
 footer('<button class="quiet" id="back">Back</button>','<button class="outline" id="restart">Restart prototype</button>');
 document.querySelectorAll('[data-prompt]').forEach(b=>b.onclick=()=>{draft=suggestions[+b.dataset.prompt][1];$('draft').value=draft;$('draft').focus()});
 $('draft').oninput=e=>draft=e.target.value;$('send').onclick=()=>{if(draft.trim()){demoSent=true;chatScreen()}};
 $('back').onclick=()=>setStep(2);$('restart').onclick=()=>{location.href=location.pathname};
}
function render(){renderSteps();$('surface').className='surface';[providerScreen,personalScreen,skillsScreen,chatScreen][step]();$('skip').hidden=step===3;}
$('skip').onclick=()=>setStep(3);
document.querySelectorAll('[data-icon]').forEach(el=>el.innerHTML=icon(el.dataset.icon));
render();
