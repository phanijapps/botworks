const A = 'https://github.com/anthropics/skills/blob/main/skills/';
const C = 'https://github.com/ComposioHQ/awesome-claude-skills/blob/master/';
const P = '~/.agents/skills/';
const Z = '~/.zbot/skills/';
const skill = (name, label, description, source, review = 'Adapt to Botworks and verify the workflow') => ({name,label,description,source,review});
const upstream = (base, name) => base + name + '/SKILL.md';
const collection = (name, description, icon, recommended, skills) => ({name,description,icon,recommended,skills});
const collections = [
  collection('Documents & presentations','Reports, decks, spreadsheets and readable files','files',true,[
    skill('docx','Word documents','Create and revise formatted documents.',upstream(A,'docx'),'Check license and document runtime'),
    skill('xlsx','Excel spreadsheets','Build formulas, clean data and make charts.',upstream(A,'xlsx'),'Check license and spreadsheet runtime'),
    skill('pptx','PowerPoint','Create editable slide decks and presentations.',upstream(A,'pptx'),'Check license and presentation runtime'),
    skill('pdf','PDF toolkit','Read, extract and create PDFs.',upstream(A,'pdf'),'Check license and PDF runtime'),
    skill('csv-data-summarizer','Data summaries','Find patterns and chart tabular data.','https://github.com/coffeefuelbump/csv-data-summarizer-claude-skill/blob/main/SKILL.md','Adapt automatic analysis to explicit user scope'),
    skill('book-reader','Long document reader','Work through books and long reports.',upstream(Z,'book-reader')),
  ]),
  collection('Meetings & writing','Recaps, updates, articles and better communication','message',true,[
    skill('meeting-insights-analyzer','Meeting insights','Extract insights, decisions and follow-up actions.',upstream(C,'meeting-insights-analyzer')),
    skill('internal-comms','Team updates','Draft status reports, newsletters and FAQs.',upstream(C,'internal-comms')),
    skill('content-research-writer','Research writer','Structure and refine evidence-based articles.',upstream(C,'content-research-writer')),
    skill('humanizer','Writing editor','Improve clarity and natural language.',upstream(Z,'humanizer')),
    skill('ux-writing','UX writing','Write clear interface text and helpful instructions.',upstream(P,'ux-writing')),
    skill('changelog-generator','Release notes','Translate repository changes into readable updates.',upstream(C,'changelog-generator')),
  ]),
  collection('Research & analysis','Search, investigate and compare evidence','search',true,[
    skill('duckduckgo-search','Web search','Find information and link to sources.',upstream(Z,'duckduckgo-search'),'Verify DuckDuckGo-only backend and explicit egress'),
    skill('research','Research assistant','Investigate questions with source-grounded findings.',upstream(P,'research')),
    skill('source-map','Source discovery','Identify relevant authoritative sources.',upstream(P,'source-map')),
    skill('build-outline','Research outline','Break a question into useful investigations.',upstream(P,'build-outline')),
    skill('compare-hypotheses','Compare explanations','Compare competing ideas against evidence.',upstream(P,'compare-hypotheses')),
    skill('decision-archaeology','Decision history','Reconstruct why a past decision was made.',upstream(P,'decision-archaeology')),
    skill('research-project-synthesize','Research synthesis','Turn findings into a concise decision brief.',upstream(P,'research-project-synthesize')),
  ]),
  collection('Product & planning','Shape ideas, validate needs and plan delivery','plan',true,[
    skill('frame-intent','Product intent','Clarify an outcome and the opportunity.',upstream(P,'frame-intent')),
    skill('frame-domain','Problem framing','Understand the real activity and scope the MVP.',upstream(P,'frame-domain')),
    skill('frame-situation','Situation framing','Turn observations into a defined problem.',upstream(P,'frame-situation')),
    skill('explore-options','Explore solutions','Generate and compare candidate approaches.',upstream(P,'explore-options')),
    skill('decompose-intent','Implementation planning','Break a goal into deliverable slices.',upstream(P,'decompose-intent')),
    skill('plan-validation','Validation planning','Define experiments and evidence for decisions.',upstream(P,'plan-validation')),
    skill('lean-canvas','Business model','Describe the customer, problem and value.',upstream(P,'lean-canvas')),
    skill('spec-builder','Requirements','Write actionable requirements and acceptance criteria.',upstream(Z,'spec-builder'),'Adapt ward-template dependencies'),
  ]),
  collection('Design & prototyping','Interactive concepts, layouts and visual assets','design',true,[
    skill('impeccable','Interactive prototypes','Create polished HTML prototypes and mockups.','.agents/skills/impeccable/SKILL.md','Adapt tooling to the Botworks artifact workflow'),
    skill('frontend-engineering','Interface implementation','Build and verify usable web interfaces.',upstream(P,'frontend-engineering')),
    skill('responsive-layout','Responsive design','Adapt layouts for phones and desktops.',upstream(P,'responsive-layout')),
    skill('a11y-engineering','Accessibility','Review and improve accessible interactions.',upstream(P,'a11y-engineering')),
    skill('theme-factory','Visual themes','Apply consistent typography and palettes.',upstream(C,'theme-factory'),'Check license and theme files'),
    skill('canvas-design','Graphic design','Create visual posters and illustrations.',upstream(C,'canvas-design'),'Check license and output runtime'),
    skill('eagle-eye','Visual analysis','Inspect screenshots, diagrams and visuals.',upstream(Z,'eagle-eye')),
    skill('image-enhancer','Image cleanup','Improve the readability of existing images.',upstream(C,'image-enhancer'),'Verify local tools and preserve originals'),
  ]),
  collection('Personal organization','Organize, learn and create your own workflows','folder',false,[
    skill('file-organizer','File organization','Suggest structures and identify duplicate files.',upstream(C,'file-organizer'),'Read-only plan first; scope and confirm any move'),
    skill('invoice-organizer','Receipt organization','Extract invoice details into a reviewable record.',upstream(C,'invoice-organizer'),'Preserve files; no tax advice or automatic moves'),
    skill('tailored-resume-generator','Resume assistant','Tailor a resume to an actual job description.',upstream(C,'tailored-resume-generator')),
    skill('explain-like-socrates','Learning coach','Work through concepts with guided explanations.',upstream(Z,'explain-like-socrates')),
    skill('plan-composer','Task planning','Organize work into dependencies and next steps.',upstream(Z,'plan-composer'),'Adapt ward-template dependencies'),
    skill('skill-creator','Build your own skills','Design repeatable workflows for new tasks.',upstream(Z,'skill-creator'),'Keep creation separate from execution'),
    skill('clean-code','Code quality','Review software for clarity and maintainability.',upstream(Z,'clean-code')),
  ]),
];
