const artistStackPalette=['#6f8777','#8c7e9b','#ae8856','#72929d','#a07e74','#7f8581'];
function artistStackColor(name){const index=artistNames.indexOf(name);return artistStackPalette[(index<0?0:index)%artistStackPalette.length];}
function validChartDate(value){return /^\d{4}-\d{2}-\d{2}$/.test(value||'')&&Number.isFinite(Date.parse(value+'T00:00:00Z'))&&new Date(value+'T00:00:00Z').toISOString().slice(0,10)===value;}
function chartRangeLabel(from,to){const start=new Date(from+'T12:00:00Z'),end=new Date(new Date(to+'T12:00:00Z')-DAY);const format=d=>d.toLocaleDateString('en-GB',{day:'numeric',month:'short',timeZone:'UTC'});return `${format(start)}–${format(end)} ${end.getUTCFullYear()}`;}
function artistChartModel(rows){
  const {start,end}=bounds(),top=rankArtists(rows).slice(0,4).map(a=>a.name),dates=[];
  for(let date=new Date(start);date<end;date=new Date(+date+DAY))dates.push(date);
  const days=dates.map(date=>{
    const day=dayKey(date),plays=rows.filter(r=>r.day===day),segments=top.map(name=>({name,count:plays.filter(r=>r.artist===name).length,color:artistStackColor(name),href:artistURL(name),other:false}));
    const other=plays.filter(r=>!top.includes(r.artist));
    segments.push({name:'Other',count:other.length,color:'#93968f',href:otherChartURL(day,top,start,end),other:true});
    return {day,date,total:plays.length,segments:segments.filter(segment=>segment.count>0)};
  });
  return {top,days,max:Math.max(20,Math.ceil(Math.max(0,...days.map(d=>d.total))/20)*20),hasOther:rows.some(r=>!top.includes(r.artist)),start,end};
}
function otherChartURL(day,top,start=bounds().start,end=bounds().end){
  const params=new URLSearchParams({day:day||'all',exclude:top.map(slug).join(','),from:dayKey(start),to:dayKey(end)});
  return '#other?'+params;
}
function artistChartTable(model){
  const groups=[...model.top.map(name=>({name,other:false})),...(model.hasOther?[{name:'Other',other:true}]:[])];
  return `<details class="stack-data-details"><summary>Daily breakdown</summary><div class="stack-data-scroll"><table class="stack-data-table"><caption class="screen-reader">Daily plays by artist</caption><thead><tr><th scope="col">Day</th>${groups.map(group=>`<th scope="col">${escapeHTML(group.name)}</th>`).join('')}</tr></thead><tbody>${model.days.map(day=>`<tr><th scope="row">${day.date.toLocaleDateString('en-GB',{day:'numeric',month:'short',timeZone:'UTC'})}</th>${groups.map(group=>{const segment=day.segments.find(s=>s.name===group.name),count=segment?.count||0;return `<td>${count?`<a href="${segment.href}" aria-label="${count} plays, ${escapeHTML(group.name)}, ${day.day}">${count}</a>`:'<span>0</span>'}</td>`;}).join('')}</tr>`).join('')}</tbody></table></div></details>`;
}
function renderChart(rows){
  const model=artistChartModel(rows);
  const legend=model.top.map(name=>`<a href="${artistURL(name)}"><i style="background:${artistStackColor(name)}" aria-hidden="true"></i>${name}</a>`);
  if(model.hasOther)legend.push(`<a href="${otherChartURL(null,model.top,model.start,model.end)}"><i style="background:#93968f" aria-hidden="true"></i>Other</a>`);
  return `<div class="artist-stack-chart" style="--day-count:${model.days.length}" role="group" aria-label="Daily plays by artist"><div class="stack-chart-scroll"><div class="stack-chart-plot"><div class="stack-chart-axis" aria-hidden="true"><span>${model.max}</span><span>${model.max/2}</span><span>0</span></div><div class="stack-chart-grid" aria-hidden="true"><i></i><i></i><i></i></div><div class="stack-chart-days" style="--day-count:${model.days.length}">${model.days.map(day=>`<div class="stack-chart-day" data-chart-day="${day.day}"><div class="stack-bar-area"><div class="stack-bar" style="height:${day.total/model.max*100}%" data-total="${day.total}">${day.segments.map(segment=>`<a class="stack-segment-link ${segment.other?'other-segment':''}" href="${segment.href}" style="--segment-color:${segment.color};flex-grow:${segment.count}" data-artist="${segment.other?'other':escapeHTML(segment.name)}" data-plays="${segment.count}" aria-label="${escapeHTML(segment.name)}, ${segment.count} ${segment.count===1?'play':'plays'}, ${day.date.toLocaleDateString('en-GB',{day:'numeric',month:'long',timeZone:'UTC'})}"><span class="stack-segment-tip" aria-hidden="true"><strong>${escapeHTML(segment.name)}</strong><span>${segment.count} ${segment.count===1?'play':'plays'}</span></span></a>`).join('')}</div></div><button class="stack-day-label ${state.day===day.day?'is-selected':''}" data-day="${day.day}" aria-pressed="${state.day===day.day}" aria-label="${day.date.toLocaleDateString('en-GB',{weekday:'long',day:'numeric',month:'long',timeZone:'UTC'})}, ${day.total} plays. Filter recent plays.">${model.days.length>7?day.date.getUTCDate():day.date.toLocaleDateString('en-GB',{weekday:'short',timeZone:'UTC'})}</button></div>`).join('')}</div></div></div><div class="stack-chart-legend">${legend.join('')}</div>${artistChartTable(model)}${state.day?'<div class="stack-chart-filter"><span>'+state.day+'</span><button data-clear-day>Clear day filter</button></div>':''}</div>`;
}
function otherChartRows(){
  const excluded=new Set(state.otherExcluded),from=new Date(state.otherFrom+'T00:00:00Z'),to=new Date(state.otherTo+'T00:00:00Z');
  return listens.filter(r=>r.at>=from&&r.at<to&&(state.otherDay==='all'||r.day===state.otherDay)&&!excluded.has(r.artist));
}
function renderOtherOverview(){
  const rows=otherChartRows(),artists=rankArtists(rows),range=chartRangeLabel(state.otherFrom,state.otherTo);
  $('#main').innerHTML=`<nav class="other-breadcrumb" aria-label="Breadcrumb"><a href="#overview">Overview</a><span aria-hidden="true">/</span><span aria-current="page">Other artists</span></nav><p class="other-context">Artists outside the top four for ${range}.</p><section class="summary-strip other-summary" aria-label="Other artist totals"><div class="summary-item"><strong>${fmt(rows.length)}</strong><span>Plays</span></div><button type="button" class="summary-item" ${listeningTimeAttributes(rows)}><strong data-time-value>${listeningTime(rows)}</strong><span>Listening time</span></button><div class="summary-item"><strong>${artists.length}</strong><span>Artists</span></div></section>${rows.length?`<section class="other-artists-section"><h2>Artists</h2><div class="other-artist-list">${artists.map(artistRow).join('')}</div></section>${renderHistory(rows,false)}`:'<div class="empty-state"><h2>No other artists in this selection</h2><a class="quiet-button" href="#overview">Back to Overview</a></div>'}`;
}
