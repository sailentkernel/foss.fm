const appearanceDefaults = { mode:'light', theme:'maloja', font:'system', accent:null, background:null, foreground:null };
const themePresets = {
  maloja:{name:'Maloja', light:['#ffffff','#272727','#444444'],dark:['#242424','#eeeeee','#d8d8d8']},
  gruvbox:{name:'Gruvbox',light:['#fbf1c7','#3c3836','#076678'],dark:['#282828','#ebdbb2','#83a598']},
  nord:{name:'Nord',light:['#eceff4','#2e3440','#426780'],dark:['#2e3440','#eceff4','#88c0d0']},
  catppuccin:{name:'Catppuccin',light:['#eff1f5','#4c4f69','#8839ef'],dark:['#1e1e2e','#cdd6f4','#cba6f7']},
  everforest:{name:'Everforest',light:['#f3f3df','#414a3e','#48683a'],dark:['#2d353b','#d3c6aa','#a7c080']},
};
const interfaceFonts = {
  system:{name:'System sans',value:'Arial, Helvetica, sans-serif'},
  dm:{name:'DM Sans',value:'"DM Sans", Arial, sans-serif'},
  serif:{name:'Serif',value:'Georgia, "Times New Roman", serif'},
  mono:{name:'Monospace',value:'"Courier New", monospace'},
};
const isHex = value => /^#[0-9a-f]{6}$/i.test(value || '');
const navigationLayouts = {sidebar:'Sidebar',top:'Top navigation'};
function loadNavigationLayout() {
  let saved;try{saved=localStorage.getItem('maloja-demo-navigation');}catch{}
  const url=new URL(location.href),legacy=url.searchParams.get('layout');
  const layout=Object.hasOwn(navigationLayouts,saved)?saved:Object.hasOwn(navigationLayouts,legacy)?legacy:'sidebar';
  if(url.searchParams.has('layout')) {
    url.searchParams.delete('layout');
    history.replaceState(history.state,'',url);
    try{localStorage.setItem('maloja-demo-navigation',layout);}catch{}
  }
  return layout;
}
let navigationLayout = loadNavigationLayout();
function loadNavigationColor() {
  let saved;try{saved=localStorage.getItem('maloja-demo-navigation-color');}catch{}
  return isHex(saved)?saved:'#000000';
}
let navigationColor = loadNavigationColor();
function applyNavigationColor(save=false) {
  const bg=navigationColor,ink=contrastRatio(bg,'#000000')>=contrastRatio(bg,'#ffffff')?'#000000':'#ffffff';
  const surface=weight=>{
    const candidate=mixedColor(bg,ink,weight);
    return contrastRatio(candidate,ink)>=4.5?candidate:mixedColor(bg,ink==='#000000'?'#ffffff':'#000000',weight);
  };
  const hover=surface(.9),active=surface(.82),muted=mixedColor(ink,bg,.8);
  const vars={bg,ink,muted:[bg,hover,active].every(color=>contrastRatio(color,muted)>=4.5)?muted:ink,hover,active,line:mixedColor(bg,ink,.75)};
  Object.entries(vars).forEach(([key,value])=>document.documentElement.style.setProperty('--nav-'+key,value));
  if(save)try{localStorage.setItem('maloja-demo-navigation-color',navigationColor);}catch{}
  const picker=document.querySelector('#navigation-color'),field=document.querySelector('#navigation-color-hex');
  if(picker)picker.value=navigationColor;
  if(field&&document.activeElement!==field){field.value=navigationColor.toUpperCase();field.removeAttribute('aria-invalid');}
}
function applyNavigationLayout() {
  document.documentElement.dataset.layout=navigationLayout;
}
function navigationMarkup() {
  return `<section class="preference-section" aria-labelledby="navigation-title"><h2 id="navigation-title">Navigation</h2><label class="preference-row"><span>Layout</span><select id="navigation-layout">${Object.entries(navigationLayouts).map(([key,label])=>`<option value="${key}" ${navigationLayout===key?'selected':''}>${label}</option>`).join('')}</select></label><div class="preference-row color-row"><label for="navigation-color">Color</label><div class="color-control"><input id="navigation-color" type="color" value="${navigationColor}" aria-label="Navigation color"><input id="navigation-color-hex" class="hex-field" type="text" value="${navigationColor.toUpperCase()}" spellcheck="false" maxlength="7" pattern="#[0-9A-Fa-f]{6}" aria-label="Navigation hex color"></div></div><button type="button" class="text-button" id="reset-navigation-color">Reset navigation color</button></section>`;
}
function bindNavigationEvents() {
  document.querySelector('#navigation-layout')?.addEventListener('change',event=>{
    if(!Object.hasOwn(navigationLayouts,event.target.value))return;
    navigationLayout=event.target.value;
    try{localStorage.setItem('maloja-demo-navigation',navigationLayout);}catch{}
    applyNavigationLayout();render();document.querySelector('#navigation-layout').focus();
    announce(navigationLayouts[navigationLayout]+' selected');
  });
  document.querySelector('#navigation-color')?.addEventListener('input',event=>{
    navigationColor=event.target.value;applyNavigationColor(true);
  });
  document.querySelector('#navigation-color-hex')?.addEventListener('input',event=>{
    const valid=isHex(event.target.value);event.target.setAttribute('aria-invalid',String(!valid));
    if(valid){navigationColor=event.target.value;applyNavigationColor(true);}
  });
  document.querySelector('#navigation-color-hex')?.addEventListener('blur',event=>{
    event.target.value=navigationColor.toUpperCase();event.target.removeAttribute('aria-invalid');
  });
  document.querySelector('#reset-navigation-color')?.addEventListener('click',()=>{
    navigationColor='#000000';applyNavigationColor(true);announce('Navigation color reset');
  });
}
applyNavigationLayout();
applyNavigationColor();
function loadAppearance() {
  let saved={};try{saved=JSON.parse(localStorage.getItem('maloja-demo-appearance')||'{}')||{};}catch{}
  return {
    mode:['light','dark','system'].includes(saved.mode)?saved.mode:appearanceDefaults.mode,
    theme:Object.hasOwn(themePresets,saved.theme)?saved.theme:'maloja',font:Object.hasOwn(interfaceFonts,saved.font)?saved.font:'system',
    ...Object.fromEntries(['accent','background','foreground'].map(key=>[key,isHex(saved[key])?saved[key]:null])),
  };
}
let appearance = loadAppearance();
const systemAppearance = matchMedia('(prefers-color-scheme: dark)');
function mixedColor(a,b,weight) {
  const aa=a.slice(1).match(/../g).map(n=>parseInt(n,16)),bb=b.slice(1).match(/../g).map(n=>parseInt(n,16));
  return '#'+aa.map((n,i)=>Math.round(n*weight+bb[i]*(1-weight)).toString(16).padStart(2,'0')).join('');
}
function resolvedColors() {
  const mode=appearance.mode==='system'?(systemAppearance.matches?'dark':'light'):appearance.mode;
  const preset=themePresets[appearance.theme][mode];
  return {mode,bg:appearance.background||preset[0],ink:appearance.foreground||preset[1],accent:appearance.accent||preset[2]};
}
function applyAppearance(save=false) {
  const {mode,bg,ink,accent}=resolvedColors(),root=document.documentElement;
  root.dataset.theme=mode;
  const vars={bg,ink,accent,sidebar:mixedColor(bg,ink,.97),muted:mixedColor(ink,bg,.72),line:mixedColor(ink,bg,.17),plot:mixedColor(ink,bg,.08),bar:mixedColor(accent,bg,.68),hover:mixedColor(ink,bg,.045),'accent-soft':mixedColor(accent,bg,.12),'ui-font':interfaceFonts[appearance.font].value};
  Object.entries(vars).forEach(([key,value])=>root.style.setProperty('--'+key,value));
  if(save)try{localStorage.setItem('maloja-demo-appearance',JSON.stringify(appearance));}catch{}
  Object.entries({accent,background:bg,foreground:ink}).forEach(([key,value])=>{
    const picker=document.querySelector('#color-'+key),field=document.querySelector('#hex-'+key);
    if(picker)picker.value=value;
    if(field&&document.activeElement!==field){field.value=value.toUpperCase();field.removeAttribute('aria-invalid');}
  });
  updateContrastNote();
}
function contrastRatio(a,b) {
  const luminance=hex=>{const c=hex.slice(1).match(/../g).map(n=>parseInt(n,16)/255).map(n=>n<=.04045?n/12.92:((n+.055)/1.055)**2.4);return .2126*c[0]+.7152*c[1]+.0722*c[2];};
  const x=luminance(a),y=luminance(b);return (Math.max(x,y)+.05)/(Math.min(x,y)+.05);
}
function updateContrastNote() {
  const note=document.querySelector('#contrast-note');if(!note)return;
  const c=resolvedColors(),ratio=contrastRatio(c.bg,c.ink),accentRatio=contrastRatio(c.bg,c.accent);
  note.textContent=`Text contrast ${ratio.toFixed(1)}:1. Accent contrast ${accentRatio.toFixed(1)}:1.${ratio<4.5?' Text may be hard to read. Try a lighter or darker text color.':''}${accentRatio<4.5?' Links may be hard to read. Choose a stronger accent.':''}`;
}
function appearanceMarkup() {
  const c=resolvedColors();
  return `<section class="appearance-section" aria-labelledby="appearance-title"><div class="preference-intro"><h2 id="appearance-title">Appearance</h2><p>Choose your colors and type. Changes are saved on this device.</p></div>
    <fieldset class="mode-options"><legend>Mode</legend>${['system','light','dark'].map(mode=>`<button class="mode-option" data-appearance-mode="${mode}" aria-pressed="${appearance.mode===mode}"><span class="mode-preview ${mode}" aria-hidden="true"><i></i><b></b><em></em></span><span>${mode[0].toUpperCase()+mode.slice(1)}</span></button>`).join('')}</fieldset>
    <label class="preference-row"><span>Theme</span><select id="theme-select">${Object.entries(themePresets).map(([key,p])=>`<option value="${key}" ${appearance.theme===key?'selected':''}>${p.name}</option>`).join('')}</select></label>
    <label class="preference-row"><span>Font</span><select id="font-select">${Object.entries(interfaceFonts).map(([key,p])=>`<option value="${key}" ${appearance.font===key?'selected':''}>${p.name}</option>`).join('')}</select></label>
    <details class="custom-colors"><summary>Custom colors <span>Accent, background and text</span></summary><div>${[['accent','Accent',c.accent],['background','Background',c.bg],['foreground','Text',c.ink]].map(([key,label,value])=>`<div class="preference-row color-row"><label for="color-${key}">${label}</label><div class="color-control"><input id="color-${key}" type="color" data-custom-color="${key}" value="${value}" aria-label="${label} color"><input id="hex-${key}" class="hex-field" data-custom-hex="${key}" type="text" value="${value.toUpperCase()}" spellcheck="false" maxlength="7" pattern="#[0-9A-Fa-f]{6}" aria-label="${label} hex color"></div></div>`).join('')}<p class="contrast-note" id="contrast-note"></p><button class="text-button" id="reset-colors">Use theme colors</button></div></details>
    <div class="preference-actions"><button class="quiet-button" id="reset-appearance">Reset appearance</button></div></section>`;
}
function bindAppearanceEvents() {
  document.querySelectorAll('[data-appearance-mode]').forEach(button=>button.addEventListener('click',()=>{
    appearance.mode=button.dataset.appearanceMode;applyAppearance(true);render();document.querySelector(`[data-appearance-mode="${appearance.mode}"]`).focus();announce(appearance.mode+' mode selected');
  }));
  document.querySelector('#theme-select')?.addEventListener('change',event=>{
    appearance.theme=event.target.value;appearance.accent=null;appearance.background=null;appearance.foreground=null;applyAppearance(true);render();document.querySelector('#theme-select').focus();announce(themePresets[appearance.theme].name+' theme selected');
  });
  document.querySelector('#font-select')?.addEventListener('change',event=>{appearance.font=event.target.value;applyAppearance(true);announce(interfaceFonts[appearance.font].name+' selected');});
  document.querySelectorAll('[data-custom-color]').forEach(input=>input.addEventListener('input',()=>{
    appearance[input.dataset.customColor]=input.value;applyAppearance(true);document.querySelector('#hex-'+input.dataset.customColor).value=input.value.toUpperCase();
  }));
  document.querySelectorAll('[data-custom-hex]').forEach(input=>{
    input.addEventListener('input',()=>{const valid=isHex(input.value);input.setAttribute('aria-invalid',String(!valid));if(valid){appearance[input.dataset.customHex]=input.value;document.querySelector('#color-'+input.dataset.customHex).value=input.value;applyAppearance(true);}});
    input.addEventListener('blur',()=>{if(!isHex(input.value)){const key=input.dataset.customHex,c=resolvedColors();input.value=({accent:c.accent,background:c.bg,foreground:c.ink})[key].toUpperCase();input.removeAttribute('aria-invalid');}});
  });
  document.querySelector('#reset-colors')?.addEventListener('click',()=>{appearance.accent=null;appearance.background=null;appearance.foreground=null;applyAppearance(true);render();document.querySelector('.custom-colors').open=true;document.querySelector('#reset-colors').focus();announce('Theme colors restored');});
  document.querySelector('#reset-appearance')?.addEventListener('click',()=>{appearance={...appearanceDefaults};applyAppearance(true);render();document.querySelector('#reset-appearance').focus();announce('Default appearance restored');});
  updateContrastNote();
}
systemAppearance.addEventListener('change',()=>{if(appearance.mode==='system')applyAppearance();});
applyAppearance();
