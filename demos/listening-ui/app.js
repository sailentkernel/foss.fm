const $ = (selector, root = document) => root.querySelector(selector);
const icons = {
  overview: '<rect x="3" y="3" width="7" height="7" rx="1.5"/><rect x="14" y="3" width="7" height="7" rx="1.5"/><rect x="3" y="14" width="7" height="7" rx="1.5"/><rect x="14" y="14" width="7" height="7" rx="1.5"/>',
  history: '<circle cx="12" cy="12" r="8.5"/><path d="M12 7v5l3 2M3 4v5h5"/>',
  artists: '<circle cx="9" cy="8" r="3"/><path d="M3 21v-3a6 6 0 0 1 12 0v3M16 5a3 3 0 0 1 0 6M18 15a5 5 0 0 1 3 4v2"/>',
  calendar: '<rect x="3" y="5" width="18" height="16" rx="2"/><path d="M7 3v4M17 3v4M3 11h18M8 15h2M14 15h2M8 18h2"/>',
  settings: `<path d="${Array.from({length:32},(_,i)=>{const r=[8,10.3,10.3,8][i%4],a=i*Math.PI/16-Math.PI/2;return `${i?'L':'M'}${(12+Math.cos(a)*r).toFixed(3)} ${(12+Math.sin(a)*r).toFixed(3)}`;}).join(' ')}Z"/><circle cx="12" cy="12" r="3.1"/>`,
  search: '<circle cx="10.5" cy="10.5" r="6.5"/><path d="m16 16 5 5"/>',
  left: '<path d="m14 6-6 6 6 6"/>',
  right: '<path d="m10 6 6 6-6 6"/>',
  close: '<path d="m6 6 12 12M18 6 6 18"/>',
};
const icon = name => `<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.6" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">${icons[name]}</svg>`;
const escapeHTML = value => String(value).replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
const fmt = value => value.toLocaleString('en-GB');
const DAY = 86400000;
const dayKey = date => date.toISOString().slice(0, 10);
const albums = [
  { id:'folded', title:'Folded Maps', artist:'Glass Harbor', year:2025, songs:['Paper Satellites','Window Seat','The Way Home','Saltwater','Open Rooms'], durations:[213,246,198,267,224], color:'#bccbc1', art:'folded' },
  { id:'after', title:'After Hours', artist:'North Circuit', year:2026, songs:['Night Bus','After Hours','Low Voltage','Second Floor','Out of Range'], durations:[242,279,218,264,231], color:'#b5b8dd', art:'after' },
  { id:'signals', title:'Soft Signals', artist:'June Static', year:2024, songs:['Soft Signals','Half Awake','Late Summer','Ordinary Light','Stay a Little'], durations:[195,238,206,252,229], color:'#e2c096', art:'signals' },
  { id:'weather', title:'Small Weather', artist:'Lumen Field', year:2026, songs:['Small Weather','A Passing Cloud','Everything Moves','April, Again','Daybreak'], durations:[224,268,203,254,186], color:'#b5cbd9', art:'weather' },
  { id:'stations', title:'Between Stations', artist:'The Slow Current', year:2025, songs:['Between Stations','Somewhere Else','Morning Train','Another Window','Parallel Lines'], durations:[287,264,238,312,251], color:'#d19c91', art:'stations' },
  { id:'tide', title:'Low Tide', artist:'Glass Harbor', year:2023, songs:['Quiet Relay','Low Tide','Far From Here','Close to Shore','In the Water'], durations:[210,245,227,198,263], color:'#abc6ca', art:'tide' },
];

// Original vector artwork for fictional releases; these are not fetched album covers.
function artwork(album) {
  const base = 'xmlns="http://www.w3.org/2000/svg" width="400" height="400" viewBox="0 0 400 400"';
  const text = 'font-family="Arial, sans-serif"';
  const art = {
    folded: `<rect width="400" height="400" fill="#d9dfd3"/><path d="M0 280 101 54 193 284 288 75 400 300v100H0Z" fill="#516e61"/><path d="m0 280 101-88 92 92 95-108 112 124v100H0Z" fill="#849b87"/><path d="m101 54 32 279 60-49Zm187 21-34 273 34-172Z" fill="#c3cfb9"/><path d="m0 367 101-34 92 29 95-14 112 26v26H0Z" fill="#b4c3a7"/><text x="26" y="34" fill="#304c42" font-size="13" ${text}>Glass Harbor</text><text x="25" y="386" fill="#304c42" font-size="29" letter-spacing="-1.2" ${text}>Folded Maps</text>`,
    after: `<rect width="400" height="400" fill="#292b59"/><rect x="53" y="51" width="294" height="294" rx="147" fill="#c0c1e3"/><g fill="none" stroke="#676b9e" stroke-width="1.5">${Array.from({length:12},(_,i)=>`<ellipse cx="200" cy="200" rx="${24+i*10}" ry="147"/>`).join('')}</g><path d="M53 200h294M200 53v294" stroke="#292b59" stroke-width="2"/><rect x="0" y="311" width="400" height="89" fill="#292b59"/><text x="24" y="349" fill="#f1eefb" font-size="28" letter-spacing="-.8" ${text}>After Hours</text><text x="25" y="376" fill="#c0c1e3" font-size="13" ${text}>North Circuit</text>`,
    signals: `<rect width="400" height="400" fill="#edc89b"/><g fill="none" stroke="#a44f34" stroke-width="22" stroke-linecap="round"><path d="M-35 200C45 42 99 42 170 200s125 158 205 0 100-158 145-80"/><path d="M-35 266C45 108 99 108 170 266s125 158 205 0 100-158 145-80"/><path d="M-35 134C45-24 99-24 170 134s125 158 205 0 100-158 145-80"/></g><rect y="323" width="400" height="77" fill="#edc89b"/><text x="24" y="356" fill="#713a2a" font-size="30" letter-spacing="-.8" ${text}>Soft Signals</text><text x="25" y="382" fill="#713a2a" font-size="13" ${text}>June Static</text>`,
    weather: `<rect width="400" height="400" fill="#bcd1e0"/><circle cx="272" cy="113" r="58" fill="#f5ecbb"/><path d="M-20 265q100-85 205-15t235-30v180H-20Z" fill="#7899ad"/><path d="M-20 321q160-89 290-3t150-13v95H-20Z" fill="#43677c"/><g stroke="#e2eaf0" stroke-width="2" opacity=".6">${Array.from({length:10},(_,i)=>`<path d="m${38+i*33} 170-19 47"/>`).join('')}</g><text x="25" y="37" fill="#284c61" font-size="13" ${text}>Lumen Field</text><text x="24" y="379" fill="#eff3f5" font-size="30" letter-spacing="-.8" ${text}>Small Weather</text>`,
    stations: `<rect width="400" height="400" fill="#c88e80"/><g fill="#653f46"><rect x="37" y="59" width="101" height="245" rx="50"/><rect x="149" y="59" width="101" height="245" rx="50"/><rect x="261" y="59" width="101" height="245" rx="50"/></g><g fill="#efd9bd"><rect x="46" y="68" width="83" height="224" rx="41"/><rect x="158" y="68" width="83" height="224" rx="41"/><rect x="270" y="68" width="83" height="224" rx="41"/></g><path d="m46 247 83-54v99H46Zm112-44 83-46v135h-83Zm112-45 83-37v171h-83Z" fill="#9e6870"/><text x="25" y="351" fill="#452b32" font-size="26" letter-spacing="-.8" ${text}>Between Stations</text><text x="26" y="379" fill="#452b32" font-size="13" ${text}>The Slow Current</text>`,
    tide: `<rect width="400" height="400" fill="#b4d0d3"/><g fill="none" stroke="#2f6d7a" stroke-width="3">${Array.from({length:18},(_,i)=>`<path d="M-20 ${90+i*15}q100-55 200 0t240 0"/>`).join('')}</g><rect x="23" y="25" width="190" height="72" fill="#b4d0d3"/><text x="25" y="49" fill="#22515d" font-size="13" ${text}>Glass Harbor</text><text x="24" y="85" fill="#22515d" font-size="31" letter-spacing="-1" ${text}>Low Tide</text>`,
  };
  return 'data:image/svg+xml;charset=utf-8,' + encodeURIComponent(`<svg ${base}>${art[album.art]}</svg>`);
}
albums.forEach(a => a.image = artwork(a));
const albumById = Object.fromEntries(albums.map(a=>[a.id,a]));
let seed = 1061;
const random = () => { seed = (seed * 16807) % 2147483647; return (seed - 1) / 2147483646; };
const listens = [];
for (let day=1;day<=16;day++) {
  const count = day===16 ? 18 : 23 + Math.floor(random()*26);
  for (let n=0;n<count;n++) {
    const weighted = [0,0,0,1,1,2,2,3,4,5];
    const album = albums[weighted[Math.floor(random()*weighted.length)]];
    const song = Math.floor(random()*album.songs.length);
    const minute = day===16 ? 7*60+Math.floor(n/count*195) : 6*60+Math.floor(n/count*900);
    listens.push({id:`${day}-${n}`, album:album.id, title:album.songs[song], artist:album.artist, duration:album.durations[song], at:new Date(Date.UTC(2026,10,day,0,minute)), day:`2026-11-${String(day).padStart(2,'0')}`});
  }
}
listens.sort((a,b)=>b.at-a.at);
icons.download='<path d="M12 3v12m-4-4 4 4 4-4M4 16v4a1 1 0 0 0 1 1h14a1 1 0 0 0 1-1v-4"/>';
icons.labs='<path d="M9 3h6M10 3v6l-6 10a1.5 1.5 0 0 0 1.3 2h13.4a1.5 1.5 0 0 0 1.3-2L14 9V3M8 14h8"/>';
const slug = name=>name.toLowerCase().replace(/[^a-z0-9]+/g,'-').replace(/^-|-$/g,'');
const artistNames=[...new Set(albums.map(a=>a.artist))];
const artistBySlug=Object.fromEntries(artistNames.map(name=>[slug(name),name]));
const albumURL=id=>'#album/'+encodeURIComponent(id);
const artistURL=name=>'#artist/'+slug(name);
let syncMinutes=10;
try{const saved=Number(localStorage.getItem('maloja-demo-sync-minutes'));if(Number.isInteger(saved)&&saved>=1&&saved<=1440)syncMinutes=saved;}catch{}
let listeningTimeUnit='hours';
try{if(localStorage.getItem('maloja-demo-time-unit')==='minutes')listeningTimeUnit='minutes';}catch{}
const state={otherDay:null,otherExcluded:[],otherFrom:null,otherTo:null,view:'overview',entity:null,period:'week',offset:0,query:'',libraryQuery:'',searchKind:'all',day:null,limit:12,zone:'Europe/Helsinki',scopeAlbum:null,scopeArtist:null,syncMinutes};
const navLabels={overview:'Overview',history:'History',artists:'Artists',calendar:'Calendar',labs:'Labs'};
$('#navigation').innerHTML=Object.entries(navLabels).map(([key,label])=>`<a class="nav-link" href="#${key}" data-nav="${key}">${icon(key)}<span>${label}</span>${key==='search'?'<kbd aria-hidden="true">/</kbd>':''}</a>`).join('');
$('#settings-link').innerHTML=icon('settings')+'<span>Preferences</span>';
$('#previous-period').innerHTML=icon('left');$('#next-period').innerHTML=icon('right');$('#dialog-close').innerHTML=icon('close');

function bounds(){const end=new Date(Date.UTC(2026,10,17-state.offset*7));return {start:state.period==='month'?new Date('2026-11-01T00:00:00Z'):new Date(end-7*DAY),end};}
function currentRows(){const {start,end}=bounds();return listens.filter(r=>r.at>=start&&r.at<end);}
function contextRows(){if(state.view==='other')return otherChartRows();let rows=currentRows();const album=state.view==='album'?state.entity:state.scopeAlbum;const artist=state.view==='artist'?artistBySlug[state.entity]:state.scopeArtist;if(album)rows=rows.filter(r=>r.album===album);if(artist)rows=rows.filter(r=>r.artist===artist);return rows;}
function visibleRows(rows=contextRows()){const q=state.query.toLowerCase().trim();return rows.filter(r=>(!state.day||r.day===state.day)&&(!q||[r.title,r.artist,albumById[r.album].title].some(t=>t.toLowerCase().includes(q))));}
function rankArtists(rows){const counts={};rows.forEach(r=>counts[r.artist]=(counts[r.artist]||0)+1);return Object.entries(counts).sort((a,b)=>b[1]-a[1]).map(([name,count])=>({name,count,album:albums.find(a=>a.artist===name)}));}
function rankAlbums(rows){const counts={};rows.forEach(r=>counts[r.album]=(counts[r.album]||0)+1);return Object.entries(counts).sort((a,b)=>b[1]-a[1]).map(([id,count])=>({...albumById[id],count}));}
function rankTracks(rows){const map=new Map();rows.forEach(r=>{const key=r.album+'|'+r.title;const item=map.get(key)||{...r,count:0};item.count++;map.set(key,item);});return [...map.values()].sort((a,b)=>b.count-a.count);}
function duration(seconds){return `${Math.floor(seconds/60)}:${String(seconds%60).padStart(2,'0')}`;}
function listeningMinutes(rows){return Math.round(rows.reduce((sum,r)=>sum+r.duration,0)/60);}
function listeningTimeText(minutes){return listeningTimeUnit==='minutes'?`${fmt(minutes)} min`:`${Math.floor(minutes/60)} h ${minutes%60} min`;}
function listeningTime(rows){return listeningTimeText(listeningMinutes(rows));}
function listeningTimeAction(){return listeningTimeUnit==='minutes'?'Show hours and minutes':'Show total minutes';}
function listeningTimeAttributes(rows){return `data-listening-minutes="${listeningMinutes(rows)}" title="${listeningTimeAction()}" aria-label="Listening time: ${listeningTime(rows)}. ${listeningTimeAction()}"`;}
function listeningTimeButton(rows){return `<button type="button" class="time-value-toggle" ${listeningTimeAttributes(rows)}><span data-time-value>${listeningTime(rows)}</span></button>`;}
function toggleListeningTime(){
  listeningTimeUnit=listeningTimeUnit==='hours'?'minutes':'hours';
  try{localStorage.setItem('maloja-demo-time-unit',listeningTimeUnit);}catch{}
  document.querySelectorAll('[data-listening-minutes]').forEach(button=>{
    const text=listeningTimeText(Number(button.dataset.listeningMinutes));
    button.querySelector('[data-time-value]').textContent=text;
    button.title=listeningTimeAction();button.setAttribute('aria-label',`Listening time: ${text}. ${listeningTimeAction()}`);
  });
  announce('Listening time shown in '+(listeningTimeUnit==='minutes'?'total minutes':'hours and minutes'));
}
function fullDate(date){return new Intl.DateTimeFormat('en-GB',{day:'numeric',month:'short',year:'numeric',timeZone:state.zone}).format(date);}
function periodLabel(){const {start,end}=bounds(),last=new Date(end-DAY);const month=d=>d.toLocaleDateString('en-GB',{month:'long',timeZone:'UTC'});return start.getUTCMonth()===last.getUTCMonth()?`${start.getUTCDate()}–${last.getUTCDate()} ${month(last)} 2026`:`${start.getUTCDate()} ${month(start)}–${last.getUTCDate()} ${month(last)} 2026`;}
function timeLabel(date){return new Intl.DateTimeFormat('en-GB',dayKey(date)==='2026-11-16'?{hour:'2-digit',minute:'2-digit',timeZone:state.zone}:{day:'numeric',month:'short',timeZone:state.zone}).format(date);}
const announce=text=>{$('#announcement').textContent=text;};
function albumTile(a,count){return `<article class="album"><a class="album-cover-link" href="${albumURL(a.id)}" aria-label="${a.title} album"><span class="sleeve"><img src="${a.image}" alt="" width="400" height="400"></span></a><a class="album-title" href="${albumURL(a.id)}">${a.title}</a><a class="album-artist" href="${artistURL(a.artist)}">${a.artist}</a>${count===undefined?'':`<span class="album-plays">${count} plays</span>`}</article>`;}
function artistRow(a,i){return `<a class="artist-row" href="${artistURL(a.name)}"><span class="artist-rank">${i+1}</span><img class="artist-avatar" src="${a.album.image}" alt="" width="33" height="33"><span class="artist-name">${a.name}</span><span class="artist-count">${a.count} <small>plays</small></span></a>`;}
function historyURL(){if(state.view==='album')return '#history?album='+state.entity;if(state.view==='artist')return '#history?artist='+state.entity;return '#history';}

function render(){
  const profile=['album','artist'].includes(state.view),selected=['album','albums','other'].includes(state.view)?'overview':state.view==='artist'?'artists':state.view;
  document.querySelectorAll('[data-nav]').forEach(el=>{if(el.dataset.nav===selected)el.setAttribute('aria-current','page');else el.removeAttribute('aria-current');});
  if(state.view==='settings')$('#settings-link').setAttribute('aria-current','page');else $('#settings-link').removeAttribute('aria-current');
  const titles={overview:'Overview',history:'Listening history',artists:'Your artists',albums:'Your albums',calendar:'Listening calendar',settings:'Preferences',other:'Other artists',search:'Search your library',labs:state.entity?labDefinitions[state.entity]?.name:'Labs',notfound:'Page not found'};
  const title=profile?(state.view==='album'?albumById[state.entity].title:artistBySlug[state.entity]):titles[state.view];
  $('#page-title').textContent=title;document.title=title+' — Maloja Viewer';
  $('#page-description').textContent=state.view==='settings'?'Navigation, appearance and importing':state.view==='search'?'Find artists, albums and tracks across all your listening history.':state.view==='labs'?(state.entity?labDefinitions[state.entity]?.description:''):state.view==='calendar'?'November 2026':state.view==='other'?(state.otherDay==='all'?chartRangeLabel(state.otherFrom,state.otherTo):labDayTitle(state.otherDay)):periodLabel();
  $('#page-description').hidden=!$('#page-description').textContent;
  $('#standard-heading').hidden=profile;$('#profile-breadcrumb').hidden=!profile;
  if(profile)$('#profile-breadcrumb').innerHTML=`<a href="#overview">Overview</a><span aria-hidden="true">/</span><a href="${state.view==='album'?'#albums':'#artists'}">${state.view==='album'?'Albums':'Artists'}</a><span aria-hidden="true">/</span><span aria-current="page">${escapeHTML(title)}</span>`;
  $('#period-controls').hidden=['settings','calendar','search','notfound','other'].includes(state.view)||(state.view==='labs'&&(!state.entity||['pixels','activity'].includes(state.entity)));
  document.querySelectorAll('[data-period]').forEach(el=>el.setAttribute('aria-pressed',String(el.dataset.period===state.period)));
  $('#previous-period').disabled=state.period==='month'||state.offset>=2;$('#next-period').disabled=state.period==='month'||state.offset===0;
  if(state.view==='overview')renderOverview(currentRows());
  if(state.view==='other')renderOtherOverview();
  if(state.view==='history')$('#main').innerHTML=renderHistory(contextRows(),false);
  if(state.view==='artists')renderArtists(currentRows());
  if(state.view==='albums')renderAlbums(currentRows());
  if(state.view==='album')renderAlbumProfile();
  if(state.view==='artist')renderArtistProfile();
  if(state.view==='calendar')renderCalendar();
  if(state.view==='settings')renderSettings();
  if(state.view==='labs')renderLabs();
  if(state.view==='notfound')$('#main').innerHTML='<div class="empty-state"><h2>This page could not be found</h2><p>Choose an album or artist from your library.</p><a class="quiet-button" href="#overview">Back to overview</a></div>';
  bindMain();
}
function renderOverview(rows){
  const recent=[...new Set(rows.map(r=>r.album))].slice(0,5).map(id=>albumById[id]),artists=rankArtists(rows);
  $('#main').innerHTML=`<section aria-labelledby="albums-heading"><div class="section-header"><h2 id="albums-heading">Recently played albums</h2><a class="text-link" href="#albums">View all albums</a></div><div class="album-shelf">${recent.map(a=>albumTile(a,rows.filter(r=>r.album===a.id).length)).join('')}</div></section><section class="summary-strip" aria-label="Listening summary"><a class="summary-item" href="#history" title="View listening history"><strong>${fmt(rows.length)}</strong><span>Plays</span></a><button type="button" class="summary-item" ${listeningTimeAttributes(rows)}><strong data-time-value>${listeningTime(rows)}</strong><span>Listening time</span></button><a class="summary-item" href="#artists" title="View artists"><strong>${artists.length}</strong><span>Artists</span></a></section><div class="dashboard-middle"><section class="activity-section" aria-labelledby="activity-heading"><div class="section-header"><h2 id="activity-heading">Daily listening</h2><span class="chart-caption">Plays</span></div>${renderChart(rows)}</section><section class="top-artists" aria-labelledby="artists-heading"><div class="section-header"><h2 id="artists-heading">Most played artists</h2><a class="text-link" href="#artists">View all</a></div><div class="artist-ranking">${artists.slice(0,5).map(artistRow).join('')}</div></section></div>${renderOverviewHistory(rows)}`;
}
function renderTable(rows){
  if(!rows.length)return '<div class="empty-state"><h3>No tracks found</h3><p>Try another track, artist or album, or clear your filters.</p><button class="quiet-button" data-reset-search>Clear filters</button></div>';
  return `<table class="track-table"><caption class="screen-reader">Listening history</caption><thead><tr><th scope="col">Track</th><th scope="col">Album</th><th scope="col">Played</th><th scope="col">Length</th></tr></thead><tbody>${rows.map(r=>`<tr><td><div class="track-cell"><a class="track-thumb-link" href="${albumURL(r.album)}" aria-label="${albumById[r.album].title} album"><img class="track-thumb" src="${albumById[r.album].image}" alt="" width="35" height="35"></a><span class="track-name"><strong>${r.title}</strong><small><a href="${artistURL(r.artist)}">${r.artist}</a></small></span></div></td><td class="album-cell"><a href="${albumURL(r.album)}">${albumById[r.album].title}</a></td><td><time datetime="${r.at.toISOString()}" title="${escapeHTML(new Intl.DateTimeFormat('en-GB',{dateStyle:'long',timeStyle:'short',timeZone:state.zone}).format(r.at))}">${timeLabel(r.at)}</time></td><td class="track-time">${duration(r.duration)}</td></tr>`).join('')}</tbody></table>`;
}
function historyResults(rows,compact){const max=compact?5:state.limit;return `${renderTable(rows.slice(0,max))}<div class="table-toolbar"><span id="result-count">${rows.length?`Showing ${Math.min(max,rows.length)} of ${fmt(rows.length)} plays`:'No matching plays'}</span>${compact?`<a class="text-link" href="${historyURL()}">View listening history</a>`:rows.length>max?'<button class="quiet-button" data-load-more>Load more tracks</button>':''}</div>`;}
function renderHistory(rows,compact){
  const scope=state.scopeAlbum?albumById[state.scopeAlbum]?.title:state.scopeArtist;
  return `<section class="history-section" aria-labelledby="history-heading"><div class="section-header history-heading"><h2 id="history-heading">${compact?'Recently played':scope?escapeHTML(scope):'All tracks'}</h2><label class="search">${icon('search')}<input id="history-search" type="search" aria-label="Filter listening history" placeholder="Filter these plays" value="${escapeHTML(state.query)}"></label></div>${state.day?`<div class="filter-message"><span>Showing ${state.day}</span><button data-clear-day>Clear day filter</button></div>`:''}${!compact&&scope?'<p class="scope-note">Filtered to this profile. <a href="#history">Show all listening history</a></p>':''}<div id="history-results">${historyResults(visibleRows(rows),compact)}</div></section>`;
}
function renderArtists(rows){$('#main').innerHTML=`<section aria-label="Artists ranked by plays"><div class="section-header"><h2>${rankArtists(rows).length} artists in your rotation</h2><span class="chart-caption">Sorted by plays</span></div><div class="artist-grid">${rankArtists(rows).map(a=>`<a class="artist-tile" href="${artistURL(a.name)}"><img src="${a.album.image}" alt="" width="78" height="78"><span><strong>${a.name}</strong><small>${a.count} plays across ${new Set(rows.filter(r=>r.artist===a.name).map(r=>r.title)).size} tracks</small></span></a>`).join('')}</div></section>`;}
function renderAlbums(rows){$('#main').innerHTML=`<section aria-label="Albums ranked by plays"><div class="section-header"><h2>${rankAlbums(rows).length} albums in your library</h2><span class="chart-caption">Sorted by plays</span></div><div class="album-library">${rankAlbums(rows).map(a=>albumTile(a,a.count)).join('')}</div></section>`;}
function profileStats(rows,allRows){const first=allRows.at(-1);return `<p class="profile-period">Listening in ${periodLabel()}</p><dl class="profile-stats"><div><dt>Plays</dt><dd><a href="${historyURL()}" title="View listening history">${fmt(rows.length)}</a></dd></div><div><dt>Listening time</dt><dd>${listeningTimeButton(rows)}</dd></div><div><dt>First played</dt><dd>${first?fullDate(first.at):'No plays yet'}</dd></div></dl>`;}
function renderAlbumProfile(){
  const a=albumById[state.entity],rows=contextRows(),all=listens.filter(r=>r.album===a.id);
  $('#main').innerHTML=`<section class="profile-hero" aria-labelledby="profile-title"><img class="profile-artwork" src="${a.image}" alt="${a.title} album artwork" width="220" height="220"><div><h1 id="profile-title">${a.title}</h1><a class="profile-artist-link" href="${artistURL(a.artist)}">${a.artist}</a><p class="profile-meta">Released in ${a.year}, ${a.songs.length} tracks</p>${profileStats(rows,all)}</div></section><div class="profile-columns"><section><div class="section-header"><h2>Tracks</h2><span class="chart-caption">Plays in this period</span></div><table class="album-track-list"><caption class="screen-reader">${a.title} track list</caption><thead><tr><th scope="col"><span class="screen-reader">Track number</span></th><th scope="col">Track</th><th scope="col">Plays</th><th scope="col">Length</th></tr></thead><tbody>${a.songs.map((song,i)=>`<tr><td>${i+1}</td><th scope="row">${song}</th><td>${rows.filter(r=>r.title===song).length}</td><td>${duration(a.durations[i])}</td></tr>`).join('')}</tbody></table></section><section class="profile-activity"><div class="section-header"><h2>Daily listening</h2><span class="chart-caption">Plays</span></div>${renderChart(rows)}</section></div>${renderHistory(rows,true)}`;
}
function topTracksMarkup(rows,max=5){const tracks=rankTracks(rows).slice(0,max);return tracks.length?`<div class="top-track-list">${tracks.map((r,i)=>`<div class="top-track-row"><span class="artist-rank">${i+1}</span><a href="${albumURL(r.album)}" aria-label="${albumById[r.album].title} album"><img src="${albumById[r.album].image}" alt="" width="35" height="35"></a><span><a class="track-title-link" href="${albumURL(r.album)}">${r.title}</a><a class="track-subtitle-link" href="${artistURL(r.artist)}">${r.artist}</a></span><span class="artist-count">${r.count} plays</span></div>`).join('')}</div>`:'<p class="scope-note">No plays in this period. Choose another date range.</p>';}
function renderArtistProfile(){
  const name=artistBySlug[state.entity],rows=contextRows(),all=listens.filter(r=>r.artist===name),releases=albums.filter(a=>a.artist===name);
  $('#main').innerHTML=`<section class="profile-hero artist-profile" aria-labelledby="profile-title"><img class="profile-artwork" src="${releases[0].image}" alt="Artwork from ${releases[0].title}" width="220" height="220"><div><h1 id="profile-title">${name}</h1><p class="profile-meta">${releases.length} ${releases.length===1?'album':'albums'} in your library</p>${profileStats(rows,all)}</div></section><div class="profile-columns artist-columns"><section><div class="section-header"><h2>Albums</h2><span class="chart-caption">${releases.length} releases</span></div><div class="profile-albums">${releases.map(a=>albumTile(a,rows.filter(r=>r.album===a.id).length)).join('')}</div></section><section><div class="section-header"><h2>Most played tracks</h2><span class="chart-caption">${periodLabel()}</span></div>${topTracksMarkup(rows)}</section></div><section class="artist-activity"><div class="section-header"><h2>Daily listening</h2><span class="chart-caption">Plays</span></div>${renderChart(rows)}</section>${renderHistory(rows,true)}`;
}

function libraryMatches(){const query=state.libraryQuery.trim().toLowerCase();return {artists:artistNames.filter(name=>name.toLowerCase().includes(query)),albums:albums.filter(a=>[a.title,a.artist].some(s=>s.toLowerCase().includes(query))),tracks:rankTracks(listens).filter(r=>[r.title,r.artist,albumById[r.album].title].some(s=>s.toLowerCase().includes(query)))};}
function searchURL(){const params=new URLSearchParams();if(state.libraryQuery)params.set('q',state.libraryQuery);if(state.searchKind!=='all')params.set('kind',state.searchKind);return '#overview'+(params.size?'?'+params:'');}
function searchResultsMarkup(){
  if(!state.libraryQuery.trim())return `<section class="search-suggestions"><h2>Try a search</h2><div class="suggestion-list">${['Glass Harbor','After Hours','Quiet Relay'].map(q=>`<button class="quiet-button" data-suggestion="${q}">${q}</button>`).join('')}</div><p>Search your whole library, regardless of the selected dates.</p></section>`;
  const m=libraryMatches(),total=m.artists.length+m.albums.length+m.tracks.length,kind=state.searchKind;
  const tabs=`<div class="search-filters" role="group" aria-label="Result type">${[['all','All',total],['artists','Artists',m.artists.length],['albums','Albums',m.albums.length],['tracks','Tracks',m.tracks.length]].map(([key,label,count])=>`<button data-search-kind="${key}" aria-pressed="${key===kind}">${label}<span>${count}</span></button>`).join('')}</div>`;
  let content='';
  if((kind==='all'||kind==='artists')&&m.artists.length)content+=`<section class="search-section"><h2>Artists</h2><div class="search-artist-list">${m.artists.map(name=>{const a=albums.find(a=>a.artist===name);return `<a href="${artistURL(name)}" class="search-artist"><img src="${a.image}" alt="" width="48" height="48"><span>${name}<small>${listens.filter(r=>r.artist===name).length} plays in your library</small></span></a>`;}).join('')}</div></section>`;
  if((kind==='all'||kind==='albums')&&m.albums.length)content+=`<section class="search-section"><h2>Albums</h2><div class="search-album-grid">${m.albums.map(a=>albumTile(a,listens.filter(r=>r.album===a.id).length)).join('')}</div></section>`;
  if((kind==='all'||kind==='tracks')&&m.tracks.length)content+=`<section class="search-section"><h2>Tracks</h2>${topTracksMarkup(m.tracks.flatMap(r=>Array(r.count).fill(r)),30)}</section>`;
  if(!content)content=`<div class="empty-state"><h2>No ${kind==='all'?'matches':kind} found</h2><p>Try another artist, album or track name.</p><button class="quiet-button" data-clear-library>Clear search</button></div>`;
  return tabs+`<p class="search-count">${total} ${total===1?'match':'matches'} across your library</p>`+content;
}
function overviewSearchBody(rows){
  if(state.libraryQuery.trim())return `<p class="inline-search-scope">Searching all your listening history</p><div id="library-results">${searchResultsMarkup()}</div>`;
  return `${state.day?`<div class="filter-message"><span>Showing ${state.day}</span><button data-clear-day>Clear day filter</button></div>`:''}<div id="history-results">${historyResults(visibleRows(rows),true)}</div>`;
}
function renderOverviewHistory(rows){
  return `<section class="history-section overview-search" aria-labelledby="history-heading"><div class="section-header history-heading"><h2 id="history-heading">${state.libraryQuery.trim()?'Search results':'Recently played'}</h2><form class="search library-search-form overview-library-search" role="search"><label class="screen-reader" for="library-search">Search artists, albums and tracks</label>${icon('search')}<input id="library-search" type="search" placeholder="Search artists, albums, tracks" value="${escapeHTML(state.libraryQuery)}" autocomplete="off"><button type="button" class="icon-button" id="clear-library-search" aria-label="Clear search" ${state.libraryQuery?'':'hidden'}>${icon('close')}</button></form></div><div id="overview-search-body">${overviewSearchBody(rows)}</div></section>`;
}
function updateLibrarySearch(){
  history.replaceState(null,'',searchURL());
  $('#overview-search-body').innerHTML=overviewSearchBody(currentRows());
  $('#history-heading').textContent=state.libraryQuery.trim()?'Search results':'Recently played';
  $('#clear-library-search').hidden=!state.libraryQuery;
  const m=libraryMatches();announce(state.libraryQuery?`${m.artists.length} artists, ${m.albums.length} albums and ${m.tracks.length} tracks found`:'Search cleared. Showing recent plays.');
}
function focusOverviewSearch(){
  const input=$('#library-search');
  if(input){input.focus({preventScroll:true});input.select();input.closest('.overview-search').scrollIntoView({block:'start',behavior:'instant'});}
  else {state.focusSearch=true;location.hash=searchURL();}
}

function renderCalendar(){const blanks=Array.from({length:6},()=>'<div class="blank-day" aria-hidden="true"></div>').join('');$('#main').innerHTML=`<section class="calendar" aria-label="November listening calendar"><div class="calendar-header"><h2>November 2026</h2><span class="chart-caption">Your most played album each day</span></div><div class="calendar-weekdays" aria-hidden="true">${['Mon','Tue','Wed','Thu','Fri','Sat','Sun'].map(d=>`<span>${d}</span>`).join('')}</div><div class="calendar-grid">${blanks}${Array.from({length:30},(_,i)=>{const day=`2026-11-${String(i+1).padStart(2,'0')}`,rows=listens.filter(r=>r.day===day),top=rankAlbums(rows)[0];return `<button class="calendar-day ${i===15?'is-today':''}" data-calendar-day="${day}" ${rows.length?'':'disabled'} aria-label="${i+1} November: ${rows.length?rows.length+' plays, '+top.title:'no sample history'}"><b>${i+1}</b>${top?`<img src="${top.image}" alt="" width="43" height="43"><span>${rows.length} plays</span>`:''}</button>`;}).join('')}</div><p class="calendar-note">Select a day to see its listening history. Sample data ends on 16 November.</p></section>`;}
function renderSettings(){
  $('#main').innerHTML=`<div class="preferences">${navigationMarkup()}${appearanceMarkup()}<section class="preference-section sync-preferences"><h2>Importing</h2><p>How often should Viewer check for new listening history?</p><form id="sync-settings-form"><label class="preference-row" for="sync-minutes"><span>Sync interval</span><span class="number-field"><input id="sync-minutes" name="sync-minutes" type="number" min="1" max="1440" step="1" required value="${state.syncMinutes}" aria-describedby="sync-setting-note"><span>minutes</span></span></label><div class="sync-preference-actions"><button class="quiet-button" type="submit">Save interval</button><span id="sync-setting-status" role="status"></span></div></form><p class="demo-setting-note" id="sync-setting-note">Default: 10 minutes. This demo saves your preference locally; the original app's importer is unchanged.</p></section><section class="preference-section"><h2>Time display</h2><label class="preference-row">Display timezone<select id="timezone-select"><option value="Europe/Helsinki" ${state.zone==='Europe/Helsinki'?'selected':''}>Europe/Helsinki</option><option value="UTC" ${state.zone==='UTC'?'selected':''}>UTC</option><option value="America/New_York" ${state.zone==='America/New_York'?'selected':''}>America/New_York</option></select></label></section><section class="preference-section"><h2>About this demo</h2><p>A separate design study with fictional artists, albums and listening events. The original application and source settings are unchanged.</p><dl class="source-facts"><dt>History</dt><dd>${fmt(listens.length)} sample plays</dd><dt>Dates</dt><dd>1–16 November 2026</dd><dt>Connection</dt><dd>Self-contained sample data</dd></dl></section></div>`;
}
function bindMain(){
  $('#history-search')?.addEventListener('input',event=>{state.query=event.target.value;state.limit=12;$('#history-results').innerHTML=historyResults(visibleRows(),['overview','album','artist'].includes(state.view));announce(visibleRows().length+' matching plays');});
  $('#library-search')?.addEventListener('input',event=>{state.libraryQuery=event.target.value;updateLibrarySearch();});
  $('.library-search-form')?.addEventListener('submit',event=>{event.preventDefault();updateLibrarySearch();});
  $('#clear-library-search')?.addEventListener('click',()=>{state.libraryQuery='';state.searchKind='all';$('#library-search').value='';updateLibrarySearch();$('#library-search').focus();});
  $('#timezone-select')?.addEventListener('change',event=>{state.zone=event.target.value;announce('Display timezone changed to '+state.zone);});
  $('#sync-settings-form')?.addEventListener('submit',event=>{event.preventDefault();const input=$('#sync-minutes');if(!input.reportValidity())return;state.syncMinutes=Number(input.value);try{localStorage.setItem('maloja-demo-sync-minutes',String(state.syncMinutes));}catch{}$('#sync-setting-status').textContent='Saved for this demo';});
  if(state.view==='settings'){bindNavigationEvents();bindAppearanceEvents();}
  if(state.view==='labs')bindLabEvents();
}
function openDialog(content){$('#dialog-body').innerHTML=content;$('#detail-dialog').showModal();$('#dialog-close').focus();}
function showDay(day){const rows=listens.filter(r=>r.day===day);openDialog(`<div class="dialog-content"><h2 id="dialog-title">${new Date(day+'T12:00:00Z').toLocaleDateString('en-GB',{weekday:'long',day:'numeric',month:'long',timeZone:'UTC'})}</h2><p>${rows.length} plays from ${new Set(rows.map(r=>r.artist)).size} artists</p><p class="detail-caption">Most recently played</p>${renderTable(rows.slice(0,8))}<p class="detail-caption">Showing ${Math.min(8,rows.length)} of ${rows.length} plays.</p></div>`);}
function showSource(){openDialog(`<div class="dialog-content source-dialog"><h2 id="dialog-title">Sample library</h2><p>This preview uses a fictional music collection. It does not connect to your Maloja server.</p><dl class="source-facts"><dt>History</dt><dd>${fmt(listens.length)} plays across 16 days</dd><dt>Artists</dt><dd>5 fictional artists</dd><dt>Artwork</dt><dd>6 original illustrations</dd><dt>Timezone</dt><dd>${state.zone}</dd></dl><p class="demo-disclaimer">Your original Maloja Viewer remains on port 5173.</p><a class="quiet-button" href="http://127.0.0.1:5173/" target="_blank" rel="noopener">Open original viewer</a></div>`);}
function changePeriod(period){state.period=period;state.offset=0;state.day=null;state.limit=12;render();announce('Showing '+periodLabel());}
document.addEventListener('click',event=>{
  const target=event.target.closest('button');if(!target)return;
  if(target.hasAttribute('data-listening-minutes'))toggleListeningTime();
  if(target.dataset.period)changePeriod(target.dataset.period);
  if(target.hasAttribute('data-day')){state.day=state.day===target.dataset.day?null:target.dataset.day;render();$(`[data-day="${target.dataset.day}"]`)?.focus();announce(state.day?'Listening history filtered to '+state.day:'Showing all days');}
  if(target.hasAttribute('data-clear-day')){state.day=null;render();($('#library-search')||$('#history-search'))?.focus();announce('Day filter cleared');}
  if(target.hasAttribute('data-reset-search')){state.query='';state.day=null;render();($('#library-search')||$('#history-search'))?.focus();announce('Filters cleared');}
  if(target.hasAttribute('data-load-more')){state.limit+=12;const index=state.limit-12;render();$('tbody tr:nth-child('+(index+1)+') .track-thumb-link')?.focus();announce('Showing '+Math.min(state.limit,visibleRows().length)+' tracks');}
  if(target.dataset.calendarDay)showDay(target.dataset.calendarDay);
  if(target.dataset.suggestion){state.libraryQuery=target.dataset.suggestion;$('#library-search').value=state.libraryQuery;updateLibrarySearch();$('#library-search').focus();}
  if(target.dataset.searchKind){state.searchKind=target.dataset.searchKind;updateLibrarySearch();$(`[data-search-kind="${state.searchKind}"]`).focus();}
  if(target.hasAttribute('data-clear-library')){$('#clear-library-search').click();}
});
$('#previous-period').addEventListener('click',()=>{state.offset++;state.day=null;state.limit=12;render();announce('Showing '+periodLabel());});
$('#next-period').addEventListener('click',()=>{state.offset--;state.day=null;state.limit=12;render();announce('Showing '+periodLabel());});
$('#source-button').addEventListener('click',showSource);$('#dialog-close').addEventListener('click',()=>$('#detail-dialog').close());
$('#detail-dialog').addEventListener('click',event=>{if(event.target===$('#detail-dialog')){const r=event.target.getBoundingClientRect();if(event.clientX<r.left||event.clientX>r.right||event.clientY<r.top||event.clientY>r.bottom)event.target.close();}});
function navigate(){
  const hash=location.hash.slice(1);if(hash==='main')return;
  const [path,query='']=hash.split('?'),[view='overview',encoded]=path.split('/'),params=new URLSearchParams(query);let entity;try{entity=encoded?decodeURIComponent(encoded):null;}catch{entity=null;}
  const allowed=[...Object.keys(navLabels),'settings','albums','album','artist','other'];state.view=view==='search'?'overview':allowed.includes(view)?view:'overview';state.entity=entity;
  if((view==='album'&&!Object.hasOwn(albumById,entity))||(view==='artist'&&!Object.hasOwn(artistBySlug,entity))||(view==='labs'&&entity&&!Object.hasOwn(labDefinitions,entity)))state.view='notfound';
  if(view==='other'){
    const range=bounds(),day=params.get('day');
    state.otherDay=day==='all'?'all':validChartDate(day)?day:null;
    state.otherFrom=validChartDate(params.get('from'))?params.get('from'):dayKey(range.start);
    state.otherTo=validChartDate(params.get('to'))?params.get('to'):dayKey(range.end);
    const excluded=(params.get('exclude')||'').split(',').filter(id=>Object.hasOwn(artistBySlug,id)).map(id=>artistBySlug[id]);
    state.otherExcluded=excluded.length?excluded:rankArtists(currentRows()).slice(0,4).map(a=>a.name);
    if(!state.otherDay||state.otherTo<=state.otherFrom)state.view='notfound';
  }
  state.scopeAlbum=view==='history'&&Object.hasOwn(albumById,params.get('album'))?params.get('album'):null;
  state.scopeArtist=view==='history'&&Object.hasOwn(artistBySlug,params.get('artist'))?artistBySlug[params.get('artist')]:null;
  if(state.view==='overview'){state.libraryQuery=params.get('q')||'';state.searchKind=['all','artists','albums','tracks'].includes(params.get('kind'))?params.get('kind'):'all';}
  if(view==='search')history.replaceState(null,'',searchURL());
  state.query='';state.day=null;state.limit=12;if($('#detail-dialog').open)$('#detail-dialog').close();render();
}
window.addEventListener('hashchange',()=>{navigate();const search=state.view==='overview'&&(state.focusSearch||state.libraryQuery);state.focusSearch=false;if(search)focusOverviewSearch();else{$('#main').focus({preventScroll:true});window.scrollTo({top:0,behavior:'instant'});}});
document.addEventListener('keydown',event=>{const typing=event.target.matches('input,textarea,select')||event.target.isContentEditable;if(((event.ctrlKey||event.metaKey)&&event.key.toLowerCase()==='k')||(!typing&&!event.ctrlKey&&!event.metaKey&&!event.altKey&&event.key==='/')){event.preventDefault();focusOverviewSearch();}});
navigate();
if(state.view==='overview'&&state.libraryQuery)requestAnimationFrame(focusOverviewSearch);
