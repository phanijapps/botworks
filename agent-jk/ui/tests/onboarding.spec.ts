import {test,expect} from './helpers';

test('first setup resumes after provider selection and creates the named assistant once', async ({page})=>{
  let progress:any={revision:0,status:'available',operator:true,collections:[
    {name:'Documents & presentations',description:'Create files',icon:'files',recommended:true,skills:[{name:'pptx',label:'PowerPoint',description:'Create presentations',source:'local',installed:false,runtime_note:'May need python-pptx.'}]},
    {name:'Meetings & writing',description:'Review meetings',icon:'message',recommended:true,skills:[{name:'meeting-insights-analyzer',label:'Meeting analysis',description:'Summarize decisions',source:'local',installed:false,runtime_note:''}]},
    {name:'Personal organization',description:'Organize',icon:'folder',recommended:false,skills:[{name:'file-organizer',label:'File organization',description:'Suggest changes',source:'local',installed:false,runtime_note:''}]},
  ]};
  let agent:any;
  let providerCreated=false, commits=0,chatCreated=false;
  const chat={id:'personal-chat',type:'research',agent:'nova',ward:'nova',title:'Nova',status:'created',created_at:'2026-12-19T00:00:00Z',updated_at:'2026-12-19T00:00:00Z',is_warden:false};
  await page.route(url=>url.pathname.startsWith('/api/'),route=>{
    if (new URL(route.request().url()).pathname.startsWith('/api/ui/preferences')) return route.fallback();
    return route.fulfill({status:404,json:{code:'not_found'}});
  });
  await page.route('**/api/onboarding',route=>{
    if(route.request().method()==='PUT'){
      const input=route.request().postDataJSON();
      expect(input.revision).toBe(progress.revision);
      progress={...progress,...input,revision:progress.revision+1};
    }
    return route.fulfill({json:progress});
  });
  await page.route('**/api/providers',route=>{
    if(route.request().method()==='POST'){
      expect(progress.status).toBe('in_progress');
      providerCreated=true;
      return route.fulfill({status:201,json:{name:'local-models',base_url:'http://localhost:11434/v1',origin:'file',locality:'local'}});
    }
    return route.fulfill({json:{providers:providerCreated?[{name:'local-models',base_url:'http://localhost:11434/v1',origin:'file',locality:'local'}]:[]}});
  });
  await page.route('**/api/providers/local-models/models/refresh',route=>route.fulfill({json:{models:[{id:'embed'},{id:'chat'}]}}));
  await page.route('**/api/models',route=>route.fulfill({json:{models:providerCreated?[{provider:'local-models',id:'embed',chat_capability:'non_chat'},{provider:'local-models',id:'chat',chat_capability:'chat'}]:[]}}));
  await page.route('**/api/chat/default-model',route=>route.fulfill({json:{model:providerCreated?'local-models/chat':''}}));
  await page.route('**/api/agents',route=>route.fulfill({json:{agents:agent?[agent]:[],load_errors:[]}}));
  await page.route('**/api/agents/nova',route=>route.fulfill(agent?{json:agent}:{status:404,json:{code:'not_found'}}));
  await page.route('**/api/agents/setup/inspect',route=>route.fulfill({json:{path:'/test/nova',fingerprint:'a'.repeat(64),actions:['create'],local_only:true,locality_unknown:false,has_instructions:false}}));
  await page.route('**/api/agents/setup',route=>{
    commits++;
    const data=route.request().postDataJSON();
    expect(data.agent.display_name).toBe('Nova');
    expect(data.agent.operating_instructions.identity).toContain('Alex');
    expect(data.agent.model).toBe('local-models/chat');
    expect(data.fingerprint).toBe(progress.fingerprint);
    expect(data.onboarding_revision).toBe(progress.revision);
    agent={...data.agent,system_prompt:'Personal assistant',memory_recall_limit:8};
    return route.fulfill({status:201,json:agent});
  });
  await page.route('**/api/onboarding/skills',route=>{
    expect(route.request().postDataJSON().skills.sort()).toEqual(['meeting-insights-analyzer','pptx']);
    return route.fulfill({json:{results:[{name:'pptx',status:'created'},{name:'meeting-insights-analyzer',status:'created'}]}});
  });
  await page.route('**/api/sessions',route=>{
    if(route.request().method()==='POST'){
      expect(route.request().postDataJSON().agent).toBe('nova');
      chatCreated=true;return route.fulfill({status:201,json:chat});
    }
    return route.fulfill({json:{sessions:chatCreated?[chat]:[],truncated:false}});
  });
  await page.route('**/api/sessions/personal-chat/state',route=>route.fulfill({json:{session:chat,executions:[]}}));
  await page.route('**/api/chat/messages*',route=>route.fulfill({json:{messages:[],next_cursor:0,truncated:false}}));
  await page.route('**/api/model-accounts/chatgpt',route=>route.fulfill({json:{available:true,accounts:[]}}));
  await page.goto('/');
  await expect(page.getByRole('heading',{name:'Sign in with your Provider'})).toBeVisible();
  const chatGPT = page.getByText('Sign in with ChatGPT',{exact:true});
  await expect(chatGPT).toBeVisible();
  for (const width of [1440, 320]) {
    await page.setViewportSize({width,height:900});
    const bounds = await chatGPT.evaluate(element=>{
      const text = document.createRange();
      text.selectNodeContents(element);
      const card = element.closest('label')!;
      return {lines:text.getClientRects().length,height:card.getBoundingClientRect().height,
        radioWidth:card.querySelector('input')!.getBoundingClientRect().width};
    });
    expect(bounds.lines).toBe(1);
    expect(bounds.radioWidth).toBe(18);
    expect(bounds.height).toBeLessThanOrEqual(80);
  }
  await page.setViewportSize({width:1440,height:900});
  await page.getByRole('radio',{name:/On this device/}).check();
  await page.getByRole('button',{name:'Connect and test'}).click();
  await expect(page.getByRole('combobox',{name:'Model'})).toHaveValue('chat');
  await expect(page.getByRole('option',{name:'embed'})).toHaveCount(0);
  await page.getByRole('button',{name:'Continue',exact:true}).click();
  await expect(page.getByRole('heading',{name:'Make it yours'})).toBeVisible();
  await page.reload();
  await expect(page.getByRole('heading',{name:'Make it yours'})).toBeVisible();
  await page.getByRole('textbox',{name:'What should we call your assistant?'}).fill('Nova');
  await page.getByRole('textbox',{name:'Your preferred name (optional)'}).fill('Alex');
  await page.getByRole('button',{name:'Continue',exact:true}).click();
  await expect(page.getByText('2 of 3 selected')).toBeVisible();
  await page.getByRole('button',{name:'Show Documents & presentations skills'}).click();
  await expect(page.getByRole('checkbox',{name:/PowerPoint/})).toBeChecked();
  await page.setViewportSize({width:390,height:844});
  expect(await page.evaluate(()=>document.documentElement.scrollWidth)).toBe(390);
  await page.getByRole('button',{name:'Create my assistant'}).click();
  await expect(page).toHaveURL(/\/research\/personal-chat$/);
  await expect(page.getByRole('button',{name:'Summarize a meeting'})).toBeVisible();
  await page.getByRole('button',{name:'Summarize a meeting'}).click();
  await expect(page.locator('#composer-input')).toHaveValue(/sample meeting/);
  expect(commits).toBe(1);
  expect(progress.status).toBe('completed');
});
