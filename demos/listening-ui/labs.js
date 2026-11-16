const labDefinitions = {
  activity: {name:'Activity history',description:'See your listening habits, one day at a time.'},
  quilt: {name:'Album quilt',description:'Arrange album covers and export a PNG.'},
  velocity: {name:'Artist velocity',description:'Compare cumulative artist plays.'},
  pixels: {name:'Listening grid',description:'Daily plays and artist breakdowns.'},
  bubbles: {name:'Artist bubbles',description:'Artist shares by plays or listening time.'},
  wall: {name:'Artist wall',description:'Artists ranked by plays.'},
};
const labState = {
  quiltColumns:3,quiltRows:2,quiltLabels:true,quiltOrder:'plays',quiltBackground:'#ffffff',quiltTitle:'On repeat',quiltGap:12,
  velocity:['Glass Harbor','North Circuit','June Static'],velocityDay:null,velocityRange:'',
  pixelMode:'volume',pixelDay:'2026-11-16',bubbleMeasure:'plays',bubbleArtist:null,wallLimit:10,wallLayout:'gallery',
};
function labDates(){const dates=[],{start,end}=bounds();for(let d=new Date(start);d<end;d=new Date(+d+DAY))dates.push(d);return dates;}
function labDate(date){return date.toLocaleDateString('en-GB',{day:'numeric',month:'short',timeZone:'UTC'});}
function labDayTitle(day){return new Date(day+'T12:00:00Z').toLocaleDateString('en-GB',{weekday:'long',day:'numeric',month:'long',timeZone:'UTC'});}
function labSegmented(label,attribute,items,value){return `<div class="lab-segmented" role="group" aria-label="${label}">${items.map(([key,text])=>`<button type="button" ${attribute}="${key}" aria-pressed="${key===value}">${text}</button>`).join('')}</div>`;}
function quiltAlbums(){const list=rankAlbums(currentRows());if(labState.quiltOrder==='recent'){const ids=[...new Set(currentRows().map(r=>r.album))];list.sort((a,b)=>ids.indexOf(a.id)-ids.indexOf(b.id));}return list.slice(0,labState.quiltColumns*labState.quiltRows);}
function labPreview(key){
  if(key==='activity')return activityPreview();
  const ranked=rankArtists(currentRows());
  if(key==='velocity'){
    const dates=labDates(),series=ranked.slice(0,3).map(a=>{let count=0;return dates.map(d=>{count+=currentRows().filter(r=>r.artist===a.name&&r.day===dayKey(d)).length;return count;});}),max=Math.max(1,...series.flat());
    return `<svg viewBox="0 0 480 185" aria-hidden="true" class="experiment-lines"><path class="experiment-baseline" d="M20 155H460"/>${series.map((values,i)=>`<polyline class="preview-series series-${i}" points="${values.map((v,n)=>`${20+n/(values.length-1)*440},${155-v/max*120}`).join(' ')}"/>`).join('')}<text x="20" y="177">${labDate(dates[0])}</text><text x="460" y="177" text-anchor="end">${labDate(dates.at(-1))}</text></svg>`;
  }
  if(key==='pixels')return `<div class="experiment-pixels" aria-hidden="true">${Array.from({length:35},(_,i)=>{const day=i-5,n=listens.filter(r=>r.day===`2026-11-${String(day).padStart(2,'0')}`).length;return `<i style="--tile-color:${n?mixedColor(resolvedColors().accent,resolvedColors().bg,.2+n/65):'var(--line)'}"></i>`;}).join('')}</div>`;
  if(key==='bubbles')return `<div class="experiment-bubbles" aria-hidden="true">${ranked.slice(0,5).map((a,i)=>`<i class="preview-bubble-${i}" style="background:${a.album.color}"><span>${a.name.split(' ').map(w=>w[0]).join('')}</span></i>`).join('')}</div>`;
  return `<div class="experiment-wall" aria-hidden="true">${ranked.slice(0,5).map(a=>`<div><img src="${a.album.image}" alt="" width="80" height="80"><span>${a.name}</span></div>`).join('')}</div>`;
}
function renderLabs(){
  if(!state.entity){
    const list=rankAlbums(currentRows()).slice(0,6);
    $('#main').innerHTML=`<section class="lab-featured" aria-labelledby="featured-lab-title"><div class="lab-feature-copy"><h2 id="featured-lab-title">Album quilt</h2><p>Create and download an album grid.</p><a class="lab-primary" href="#labs/quilt">Open quilt editor</a></div><a class="lab-feature-art" href="#labs/quilt" aria-label="Open album quilt editor"><div class="featured-poster"><div class="featured-poster-heading"><span>On repeat</span><small>${periodLabel()}</small></div><div>${list.map(a=>`<img src="${a.image}" alt="" width="150" height="150">`).join('')}</div><span class="featured-poster-footer">Maloja Viewer</span></div></a></section><section class="experiment-gallery" aria-label="More listening experiments">${Object.entries(labDefinitions).filter(([key])=>key!=='quilt').map(([key,lab])=>`<a href="#labs/${key}" class="experiment-link"><div class="experiment-preview">${labPreview(key)}</div><div class="experiment-caption"><span><h2>${lab.name}</h2><p>${lab.description}</p></span>${icon('right')}</div></a>`).join('')}</section>`;
    return;
  }
  $('#main').innerHTML=`<div class="lab-toolbar"><a class="lab-back" href="#labs">${icon('left')}All Labs</a><label class="lab-jump"><span class="screen-reader">Choose an experiment</span><select id="lab-switch">${Object.entries(labDefinitions).map(([key,lab])=>`<option value="${key}" ${state.entity===key?'selected':''}>${lab.name}</option>`).join('')}</select></label></div><div id="lab-tool">${({activity:activityMarkup,quilt:quiltMarkup,velocity:velocityMarkup,pixels:pixelMarkup,bubbles:bubbleMarkup,wall:wallMarkup})[state.entity]()}</div>`;
}
function quiltPreview(){
  const list=quiltAlbums(),ink=contrastRatio(labState.quiltBackground,'#252b3b')>4.5?'#252b3b':'#ffffff';
  return `<div class="quilt-poster" style="background:${labState.quiltBackground};color:${ink};--poster-gap:${labState.quiltGap}px" aria-label="Album quilt print preview"><header class="quilt-poster-heading"><h2>${escapeHTML(labState.quiltTitle)||'On repeat'}</h2><p>${periodLabel()}</p></header><div class="quilt-records" style="--quilt-columns:${labState.quiltColumns}">${list.map(a=>`<a href="${albumURL(a.id)}" class="quilt-record"><img src="${a.image}" alt="${a.title}" width="400" height="400">${labState.quiltLabels?`<span><strong>${a.title}</strong><small>${a.artist}</small></span>`:''}</a>`).join('')}</div><footer class="quilt-poster-footer"><span>Maloja Viewer</span><span>${list.length} albums</span></footer></div>`;
}
function layoutPreview(columns,rows){return `<span class="layout-miniature" style="--layout-cols:${columns}" aria-hidden="true">${'<i></i>'.repeat(columns*rows)}</span>`;}
function quiltMarkup(){
  return `<div class="quilt-editor"><form class="quilt-control-panel" id="quilt-options"><h2>Quilt settings</h2><label class="lab-field">Title<input id="quilt-title" type="text" maxlength="50" value="${escapeHTML(labState.quiltTitle)}"></label><fieldset class="quilt-layout-picker"><legend>Layout</legend>${[[2,2],[3,2],[2,3]].map(([columns,rows])=>`<button type="button" data-quilt-layout="${columns}x${rows}" aria-pressed="${columns===labState.quiltColumns&&rows===labState.quiltRows}">${layoutPreview(columns,rows)}<span>${columns} × ${rows}</span></button>`).join('')}</fieldset><label class="lab-field">Albums<select id="quilt-order"><option value="plays" ${labState.quiltOrder==='plays'?'selected':''}>Most played</option><option value="recent" ${labState.quiltOrder==='recent'?'selected':''}>Most recent</option></select></label><label class="lab-field range-field"><span>Spacing <output id="quilt-gap-label">${labState.quiltGap}</output></span><input id="quilt-gap" type="range" min="0" max="24" value="${labState.quiltGap}"></label><fieldset class="quilt-paper-picker"><legend>Paper</legend>${[['#ffffff','White'],['#252b3b','Ink']].map(([color,label])=>`<button type="button" data-quilt-paper="${color}" aria-pressed="${labState.quiltBackground===color}"><i style="background:${color}"></i>${label}</button>`).join('')}<label class="custom-paper"><input id="quilt-background" type="color" value="${labState.quiltBackground}" aria-label="Custom paper color"><span>Custom</span></label></fieldset><label class="lab-checkbox"><input id="quilt-labels" type="checkbox" ${labState.quiltLabels?'checked':''}>Show album names</label><div class="quilt-download"><button type="button" class="lab-primary" id="download-quilt">Download PNG ${icon('download')}</button><p id="quilt-export-status" role="status"></p></div></form><section class="quilt-workspace" aria-label="Quilt preview"><div class="canvas-toolbar"><span>Print preview</span><span>${quiltAlbums().length} albums</span></div><div class="quilt-stage" id="quilt-preview">${quiltPreview()}</div></section></div>`;
}
async function exportQuilt(){
  const button=$('#download-quilt'),status=$('#quilt-export-status');button.disabled=true;status.textContent='Preparing image…';
  try{
    const list=quiltAlbums(),columns=labState.quiltColumns,rows=Math.ceil(list.length/columns),size=400,gap=labState.quiltGap*2,pad=48,labelHeight=labState.quiltLabels?76:0,heading=156,footer=72;
    const canvas=document.createElement('canvas');canvas.width=columns*size+(columns-1)*gap+pad*2;canvas.height=rows*(size+labelHeight)+(rows-1)*gap+pad*2+heading+footer;
    const ctx=canvas.getContext('2d'),ink=contrastRatio(labState.quiltBackground,'#252b3b')>4.5?'#252b3b':'#ffffff';ctx.fillStyle=labState.quiltBackground;ctx.fillRect(0,0,canvas.width,canvas.height);ctx.fillStyle=ink;ctx.font='52px Arial';ctx.fillText(labState.quiltTitle||'On repeat',pad,pad+49,canvas.width-pad*2);ctx.font='22px Arial';ctx.fillText(periodLabel(),pad,pad+91);
    for(let i=0;i<list.length;i++){
      const a=list[i],image=await new Promise((resolve,reject)=>{const img=new Image();img.onload=()=>resolve(img);img.onerror=()=>reject(new Error('Artwork could not be loaded.'));img.src=a.image;});
      const x=pad+i%columns*(size+gap),y=pad+heading+Math.floor(i/columns)*(size+labelHeight+gap);ctx.drawImage(image,x,y,size,size);
      if(labState.quiltLabels){ctx.fillStyle=ink;ctx.font='bold 24px Arial';ctx.fillText(a.title,x,y+size+31,size);ctx.font='21px Arial';ctx.fillText(a.artist,x,y+size+59,size);}
    }
    ctx.fillStyle=ink;ctx.font='20px Arial';ctx.fillText('Maloja Viewer',pad,canvas.height-pad);ctx.textAlign='right';ctx.fillText(list.length+' albums from sample history',canvas.width-pad,canvas.height-pad);
    const blob=await new Promise(resolve=>canvas.toBlob(resolve,'image/png'));if(!blob)throw new Error('The image could not be created.');
    const url=URL.createObjectURL(blob),a=document.createElement('a');a.href=url;a.download='maloja-album-quilt.png';a.click();setTimeout(()=>URL.revokeObjectURL(url),10000);status.textContent='PNG ready. Check your downloads.';announce('Album quilt image downloaded');
  }catch(error){status.textContent=error.message+' Try again.';}finally{button.disabled=false;}
}
function velocityData(){
  const dates=labDates(),key=dayKey(dates[0])+'/'+dayKey(dates.at(-1));
  if(labState.velocityRange!==key){labState.velocityRange=key;labState.velocityDay=dates.length-1;}
  labState.velocityDay=Math.min(dates.length-1,Math.max(0,labState.velocityDay??dates.length-1));
  const names=[...new Set(labState.velocity.filter(Boolean))],colors=[resolvedColors().accent,resolvedColors().mode==='dark'?'#e1b783':'#a26530',resolvedColors().mode==='dark'?'#91beb4':'#397e73'];
  const series=names.map((name,i)=>{let sum=0;return {name,color:colors[i],values:dates.map(date=>{sum+=currentRows().filter(r=>r.artist===name&&r.day===dayKey(date)).length;return sum;})};});
  return {dates,series,max:Math.max(20,Math.ceil(Math.max(0,...series.flatMap(s=>s.values))/20)*20)};
}
function velocitySVG(data){
  const W=Math.max(280,Math.min(980,$('#main').clientWidth-48)),H=W<500?245:305,L=37,R=18,T=22,B=34,plotW=W-L-R,plotH=H-T-B,index=labState.velocityDay;
  const x=i=>L+i/(data.dates.length-1)*plotW,y=value=>T+plotH-value/data.max*plotH;
  const labels=W<500?[0,Math.floor((data.dates.length-1)/2),data.dates.length-1]:data.dates.map((_,i)=>i).filter(i=>i%Math.ceil(data.dates.length/6)===0||i===data.dates.length-1);
  return `<svg id="velocity-svg" class="velocity-visual" viewBox="0 0 ${W} ${H}" role="img" aria-label="Cumulative artist plays through ${labDate(data.dates[index])}">${[0,.25,.5,.75,1].map(t=>`<line x1="${L}" x2="${W-R}" y1="${y(data.max*t)}" y2="${y(data.max*t)}" class="lab-grid-line"/><text x="${L-10}" y="${y(data.max*t)+4}" text-anchor="end" class="lab-axis">${Math.round(data.max*t)}</text>`).join('')}${labels.map(i=>`<text x="${x(i)}" y="${H-9}" text-anchor="middle" class="lab-axis">${labDate(data.dates[i])}</text>`).join('')}<line x1="${x(index)}" x2="${x(index)}" y1="${T}" y2="${y(0)}" class="velocity-guide"/>${data.series.map(s=>`<polyline points="${s.values.map((n,i)=>`${x(i)},${y(n)}`).join(' ')}" fill="none" stroke="${s.color}" stroke-width="3" stroke-linejoin="round"/><circle cx="${x(index)}" cy="${y(s.values[index])}" r="5" fill="${s.color}" stroke="var(--bg)" stroke-width="2"/>`).join('')}</svg>`;
}
function velocityValues(data){return data.series.length?data.series.map(s=>`<div class="velocity-readout"><a href="${artistURL(s.name)}"><i style="background:${s.color}"></i>${s.name}</a><strong>${s.values[labState.velocityDay]} <small>plays</small></strong></div>`).join(''):'<p class="lab-empty">Choose at least one artist to start comparing.</p>';}
function velocityMarkup(){
  const data=velocityData();
  return `<section class="velocity-studio" aria-label="Artist listening comparison"><div class="velocity-selectors">${labState.velocity.map((name,i)=>`<label class="lab-field"><span>Artist ${i+1}</span><select data-velocity-index="${i}"><option value="">None</option>${artistNames.map(n=>`<option value="${n}" ${n===name?'selected':''}>${n}</option>`).join('')}</select></label>`).join('')}</div><div class="velocity-chart-frame"><div class="canvas-toolbar"><span>Cumulative plays</span><output id="velocity-inspection-date">${labDate(data.dates[labState.velocityDay])} 2026</output></div><div class="velocity-readouts" id="velocity-values">${velocityValues(data)}</div><div id="velocity-plot">${velocitySVG(data)}</div><div class="velocity-scrubber"><label for="velocity-day">Inspect day</label><input id="velocity-day" type="range" min="0" max="${data.dates.length-1}" value="${labState.velocityDay}" aria-valuetext="${labDayTitle(dayKey(data.dates[labState.velocityDay]))}"></div></div><p class="lab-footnote">Move across the chart or drag the day selector to compare. Steeper lines mean more listening in a shorter time.</p></section>`;
}
function inspectVelocity(index){
  const data=velocityData();index=Math.min(data.dates.length-1,Math.max(0,Math.round(index)));if(index===labState.velocityDay)return;
  labState.velocityDay=index;$('#velocity-plot').innerHTML=velocitySVG(data);$('#velocity-values').innerHTML=velocityValues(data);$('#velocity-inspection-date').textContent=labDate(data.dates[index])+' 2026';$('#velocity-day').value=index;$('#velocity-day').setAttribute('aria-valuetext',labDayTitle(dayKey(data.dates[index])));
}
function pixelData(){return Array.from({length:30},(_,i)=>{const day=`2026-11-${String(i+1).padStart(2,'0')}`,rows=listens.filter(r=>r.day===day);return {day,rows,count:rows.length,top:rankArtists(rows)[0]};});}
function pixelDetails(){
  const data=pixelData().find(d=>d.day===labState.pixelDay),album=rankAlbums(data.rows)[0];
  return `<div class="day-inspector-heading"><img src="${album.image}" alt="" width="76" height="76"><div><h2>${labDayTitle(data.day)}</h2><a href="${albumURL(album.id)}">${album.title}</a><a href="${artistURL(album.artist)}">${album.artist}</a></div></div><dl class="day-inspector-stats"><div><dt>Plays</dt><dd>${data.count}</dd></div><div><dt>Listening time</dt><dd>${listeningTimeButton(data.rows)}</dd></div></dl><h3>Most played tracks</h3>${topTracksMarkup(data.rows,3)}<button type="button" class="lab-secondary" data-calendar-day="${data.day}">See the day's listening</button>`;
}
function pixelMarkup(){
  const data=pixelData(),max=Math.max(...data.map(d=>d.count)),c=resolvedColors();
  return `<div class="pixel-studio"><section class="listening-month"><div class="month-tools"><h2>November 2026</h2>${labSegmented('Color days by','data-pixel-mode',[['volume','Plays'],['artist','Top artist']],labState.pixelMode)}</div><div class="listening-weekdays" aria-hidden="true">${['Mon','Tue','Wed','Thu','Fri','Sat','Sun'].map(d=>`<span>${d}</span>`).join('')}</div><div class="listening-pixels">${'<span class="pixel-spacer"></span>'.repeat(6)}${data.map((d,i)=>{const bg=d.count?(labState.pixelMode==='artist'?d.top.album.color:mixedColor(c.accent,c.bg,.15+d.count/max*.85)):c.bg,ink=contrastRatio(bg,'#000000')>=contrastRatio(bg,'#ffffff')?'#000000':'#ffffff';return `<button class="listening-day" data-pixel-day="${d.day}" ${d.count?'':'disabled'} aria-pressed="${labState.pixelDay===d.day}" title="${i+1} November, ${d.count} plays" style="--day-fill:${bg};--day-ink:${d.count?ink:'var(--muted)'}"><span>${i+1}<span class="screen-reader"> November</span></span>${d.count?`<small>${d.count}<span class="screen-reader"> plays</span></small>`:''}</button>`;}).join('')}</div><div class="listening-key">${labState.pixelMode==='volume'?`<span>Fewer plays</span>${[.2,.4,.6,.8,1].map(n=>`<i style="background:${mixedColor(c.accent,c.bg,n)}"></i>`).join('')}<span>More</span>`:rankArtists(listens).map(a=>`<a href="${artistURL(a.name)}"><i style="background:${a.album.color}"></i>${a.name}</a>`).join('')}</div><p class="lab-footnote">Select a day to explore. Dates after 16 November have no sample history.</p></section><aside class="day-inspector" id="pixel-inspector" aria-label="Selected day">${pixelDetails()}</aside></div>`;
}
function bubbleData(){
  const rows=currentRows(),ranked=rankArtists(rows).map(a=>({...a,value:labState.bubbleMeasure==='time'?rows.filter(r=>r.artist===a.name).reduce((n,r)=>n+r.duration,0):a.count}));
  return ranked.sort((a,b)=>b.value-a.value).slice(0,10);
}
function packBubbles(data){
  const max=data[0]?.value||1,placed=[];
  data.forEach((item,index)=>{
    const r=100*Math.sqrt(item.value/max);let best={x:0,y:0,score:Infinity};
    if(index)for(const around of placed)for(let step=0;step<72;step++){
      const angle=step*Math.PI/36,distance=around.r+r+7,x=around.x+Math.cos(angle)*distance,y=around.y+Math.sin(angle)*distance;
      if(placed.some(p=>Math.hypot(p.x-x,p.y-y)<p.r+r+6.9))continue;
      const all=[...placed,{x,y,r}],left=Math.min(...all.map(p=>p.x-p.r)),right=Math.max(...all.map(p=>p.x+p.r)),top=Math.min(...all.map(p=>p.y-p.r)),bottom=Math.max(...all.map(p=>p.y+p.r)),width=right-left,height=bottom-top;
      const score=width*height+Math.abs(width/height-1.4)*9000+Math.hypot(x,y)*4;
      if(score<best.score)best={x,y,score};
    }
    placed.push({...item,x:best.x,y:best.y,r});
  });return placed;
}
function bubbleValue(value){if(labState.bubbleMeasure==='plays')return fmt(value)+' plays';const minutes=Math.round(value/60);return `${Math.floor(minutes/60)} h ${minutes%60} min`;}
function bubbleBreakdown(data){
  const total=data.reduce((n,a)=>n+a.value,0),selected=data.find(a=>a.name===labState.bubbleArtist)||data[0];
  return `<h2>Artist breakdown</h2><div class="bubble-share-list">${data.map(a=>`<a class="bubble-share-row ${selected?.name===a.name?'is-selected':''}" href="${artistURL(a.name)}" data-bubble-hover="${a.name}"><img src="${a.album.image}" alt="" width="32" height="32"><span><strong>${a.name}</strong><small>${bubbleValue(a.value)}</small><i class="share-track"><i style="width:${a.value/total*100}%;background:${a.album.color}"></i></i></span><span>${Math.round(a.value/total*100)}%</span></a>`).join('')}</div><p class="bubble-detail-note"><strong id="bubble-selected-name">${selected?.name||'No artist'}</strong><span id="bubble-selected-detail">${selected?`${(selected.value/total*100).toFixed(1)}% of your ${labState.bubbleMeasure==='time'?'listening time':'plays'}`:'Choose a period with listening history.'}</span></p>`;
}
function bubbleMarkup(){
  const data=bubbleData(),packed=packBubbles(data),left=Math.min(...packed.map(a=>a.x-a.r))-12,top=Math.min(...packed.map(a=>a.y-a.r))-12,width=Math.max(...packed.map(a=>a.x+a.r))-left+12,height=Math.max(...packed.map(a=>a.y+a.r))-top+12;
  if(!data.some(a=>a.name===labState.bubbleArtist))labState.bubbleArtist=data[0]?.name;
  return `<div class="bubble-studio"><section class="bubble-canvas"><div class="month-tools"><h2>Share of listening</h2>${labSegmented('Size circles by','data-bubble-measure',[['plays','Plays'],['time','Time']],labState.bubbleMeasure)}</div><svg class="packed-bubbles" viewBox="${left} ${top} ${width} ${height}" role="group" aria-label="Artists, sized by ${labState.bubbleMeasure==='time'?'listening time':'play count'}">${packed.map(a=>{const font=Math.min(18,a.r*.3),parts=a.name.split(' '),middle=Math.ceil(parts.length/2);return `<a href="${artistURL(a.name)}" data-bubble-hover="${a.name}" class="${a.name===labState.bubbleArtist?'is-selected':''}"><title>${a.name}, ${bubbleValue(a.value)}</title><circle cx="${a.x}" cy="${a.y}" r="${a.r}" fill="${a.album.color}"/><text x="${a.x}" y="${a.y-font*.55}" text-anchor="middle" style="font-size:${font}px"><tspan x="${a.x}">${parts.slice(0,middle).join(' ')}</tspan><tspan x="${a.x}" dy="${font*1.2}">${parts.slice(middle).join(' ')}</tspan></text><text class="bubble-number" x="${a.x}" y="${a.y+font*2.1}" text-anchor="middle" style="font-size:${font*.67}px">${labState.bubbleMeasure==='plays'?fmt(a.value)+' plays':Math.round(a.value/60)+' min'}</text></a>`;}).join('')}</svg><p class="lab-footnote">Circle area represents ${labState.bubbleMeasure==='time'?'time listened':'plays'}. Hover to compare, or select an artist to open their profile.</p></section><aside class="bubble-breakdown">${bubbleBreakdown(data)}</aside></div>`;
}
function selectBubble(name){
  labState.bubbleArtist=name;document.querySelectorAll('[data-bubble-hover]').forEach(el=>el.classList.toggle('is-selected',el.dataset.bubbleHover===name));
  const data=bubbleData(),item=data.find(a=>a.name===name),total=data.reduce((n,a)=>n+a.value,0);if(item){$('#bubble-selected-name').textContent=name;$('#bubble-selected-detail').textContent=`${(item.value/total*100).toFixed(1)}% of your ${labState.bubbleMeasure==='time'?'listening time':'plays'}`;}
}
function wallMarkup(){
  const ranked=rankArtists(currentRows()).slice(0,labState.wallLimit);
  return `<div class="wall-options"><span>${ranked.length} artists in ${periodLabel()}</span><div>${labSegmented('Artist wall layout','data-wall-layout',[['gallery','Gallery'],['list','List']],labState.wallLayout)}<label class="wall-limit-label">Show<select id="wall-limit">${[5,10,25,50].map(n=>`<option value="${n}" ${n===labState.wallLimit?'selected':''}>${n} artists</option>`).join('')}</select></label></div></div><section class="artist-poster-wall ${labState.wallLayout==='list'?'wall-list-mode':''}" aria-label="Artists ranked by plays">${ranked.map((a,i)=>`<a class="artist-poster" href="${artistURL(a.name)}"><img src="${a.album.image}" alt="" width="400" height="400"><div><span class="wall-rank">${i+1}</span><span><strong>${a.name}</strong><small>${a.count} plays</small></span></div></a>`).join('')}</section><p class="lab-footnote">Artists are ranked by plays. Select a name to open the profile.</p>`;
}
function updateQuiltPreview(){
  $('#quilt-preview').innerHTML=quiltPreview();$('.canvas-toolbar span:last-child').textContent=quiltAlbums().length+' albums';
  document.querySelectorAll('[data-quilt-layout]').forEach(b=>b.setAttribute('aria-pressed',String(b.dataset.quiltLayout===`${labState.quiltColumns}x${labState.quiltRows}`)));
  document.querySelectorAll('[data-quilt-paper]').forEach(b=>b.setAttribute('aria-pressed',String(b.dataset.quiltPaper===labState.quiltBackground)));$('#quilt-background').value=labState.quiltBackground;
}
function bindLabEvents(){
  if(state.entity==='activity')bindActivityEvents();
  $('#lab-switch')?.addEventListener('change',event=>{location.hash='labs/'+event.target.value;});
  $('#quilt-options')?.addEventListener('submit',event=>event.preventDefault());
  $('#quilt-title')?.addEventListener('input',event=>{labState.quiltTitle=event.target.value;updateQuiltPreview();});
  document.querySelectorAll('[data-quilt-layout]').forEach(b=>b.addEventListener('click',()=>{[labState.quiltColumns,labState.quiltRows]=b.dataset.quiltLayout.split('x').map(Number);updateQuiltPreview();}));
  $('#quilt-order')?.addEventListener('change',event=>{labState.quiltOrder=event.target.value;updateQuiltPreview();});
  $('#quilt-gap')?.addEventListener('input',event=>{labState.quiltGap=Number(event.target.value);$('#quilt-gap-label').textContent=labState.quiltGap;updateQuiltPreview();});
  $('#quilt-labels')?.addEventListener('change',event=>{labState.quiltLabels=event.target.checked;updateQuiltPreview();});
  document.querySelectorAll('[data-quilt-paper]').forEach(b=>b.addEventListener('click',()=>{labState.quiltBackground=b.dataset.quiltPaper;updateQuiltPreview();}));
  $('#quilt-background')?.addEventListener('input',event=>{labState.quiltBackground=event.target.value;updateQuiltPreview();});
  $('#download-quilt')?.addEventListener('click',exportQuilt);
  document.querySelectorAll('[data-velocity-index]').forEach(select=>select.addEventListener('change',()=>{const index=select.dataset.velocityIndex;labState.velocity[index]=select.value;render();document.querySelector(`[data-velocity-index="${index}"]`).focus();announce('Artist comparison updated');}));
  $('#velocity-day')?.addEventListener('input',event=>inspectVelocity(Number(event.target.value)));
  $('#velocity-plot')?.addEventListener('pointermove',event=>{if(event.pointerType!=='mouse')return;const rect=$('#velocity-svg').getBoundingClientRect(),W=$('#velocity-svg').viewBox.baseVal.width;inspectVelocity(((event.clientX-rect.left)/rect.width*W-37)/(W-55)*(labDates().length-1));});
  document.querySelectorAll('[data-pixel-mode]').forEach(b=>b.addEventListener('click',()=>{labState.pixelMode=b.dataset.pixelMode;render();$(`[data-pixel-mode="${labState.pixelMode}"]`).focus();}));
  document.querySelectorAll('[data-pixel-day]').forEach(b=>b.addEventListener('click',()=>{labState.pixelDay=b.dataset.pixelDay;$('#pixel-inspector').innerHTML=pixelDetails();document.querySelectorAll('[data-pixel-day]').forEach(day=>day.setAttribute('aria-pressed',String(day.dataset.pixelDay===labState.pixelDay)));announce(labDayTitle(labState.pixelDay)+' selected');}));
  document.querySelectorAll('[data-bubble-measure]').forEach(b=>b.addEventListener('click',()=>{labState.bubbleMeasure=b.dataset.bubbleMeasure;render();$(`[data-bubble-measure="${labState.bubbleMeasure}"]`).focus();}));
  document.querySelectorAll('[data-bubble-hover]').forEach(el=>{el.addEventListener('pointerenter',()=>selectBubble(el.dataset.bubbleHover));el.addEventListener('focus',()=>selectBubble(el.dataset.bubbleHover));});
  document.querySelectorAll('[data-wall-layout]').forEach(b=>b.addEventListener('click',()=>{labState.wallLayout=b.dataset.wallLayout;render();$(`[data-wall-layout="${labState.wallLayout}"]`).focus();}));
  $('#wall-limit')?.addEventListener('change',event=>{labState.wallLimit=Number(event.target.value);render();$('#wall-limit').focus();});
}
let labResizeTimer;
window.addEventListener('resize',()=>{clearTimeout(labResizeTimer);labResizeTimer=setTimeout(()=>{if($('#velocity-plot'))render();},120);});
