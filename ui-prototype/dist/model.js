'use strict';
// Fixed, deterministic demo history. No imported account or live listening data.
const DEMO_END='2026-11-14';
const DEMO_START='2026-01-01';
const DAY_MS=86400000;
const trackDurations=[255,298,238,290,407,231,2110,191,341,320,387,309,294,318,243,303,318,329,288,257,225,322,208,309];
const asDate=key=>new Date(key+'T12:00:00Z');
const dateKey=date=>date.toISOString().slice(0,10);
const shiftDate=(key,n)=>dateKey(new Date(asDate(key).getTime()+n*DAY_MS));
const dayLabel=(key,options={day:'numeric',month:'short'})=>asDate(key).toLocaleDateString('en-GB',{...options,timeZone:'UTC'});
const fullDay=key=>dayLabel(key,{weekday:'long',day:'numeric',month:'long',year:'numeric'});
const trackCatalogue=tracks.map(t=>({...t,seconds:trackDurations[t.id]}));
function apportioned(total,weights){
  const sum=weights.reduce((a,b)=>a+b,0);
  const values=weights.map(w=>Math.floor(total*w/sum));
  const order=weights.map((w,i)=>({i,fraction:total*w/sum-values[i]})).sort((a,b)=>b.fraction-a.fraction||a.i-b.i);
  const remaining=total-values.reduce((a,b)=>a+b,0);
  for(let i=0;i<remaining;i++)values[order[i].i]++;
  return values;
}
function createDay(key,index){
  const novemberTotals=[108,126,98,132,103,115,93,74,112,68,134,93,121,85];
  const total=key.startsWith('2026-11-')?novemberTotals[Number(key.slice(-2))-1]:34+(index*47+index%7*11)%93;
  const weights=albums.map((a,i)=>a.plays*(.65+((index*(i+3)+i*17)%19)/18)*(i===(index*3)%14?1.85:1));
  const artistCounts=apportioned(total,weights);
  const artists=albums.map((album,i)=>{
    const songs=trackCatalogue.filter(t=>t.album.id===album.id);
    const songCounts=apportioned(artistCounts[i],songs.map((_,j)=>1+(index+j*3)%4));
    const listening=songs.map((track,j)=>({track,count:songCounts[j],seconds:songCounts[j]*track.seconds})).filter(s=>s.count>0).sort((a,b)=>b.count-a.count||a.track.id-b.track.id);
    return {album,count:artistCounts[i],seconds:listening.reduce((n,s)=>n+s.seconds,0),songs:listening};
  }).filter(a=>a.count>0).sort((a,b)=>b.count-a.count||a.album.artist.localeCompare(b.album.artist));
  return {key,total,seconds:artists.reduce((n,a)=>n+a.seconds,0),artists,topAlbum:artists[0].album};
}
const listeningDays=[];
for(let key=DEMO_START,i=0;key<=DEMO_END;key=shiftDate(key,1),i++)listeningDays.push(createDay(key,i));
const daysByKey=new Map(listeningDays.map(d=>[d.key,d]));
function selectedRange(preset,start,end){
  if(preset==='month')return {start:'2026-11-01',end:DEMO_END,label:'This month'};
  if(preset==='year')return {start:DEMO_START,end:DEMO_END,label:'This year'};
  if(preset==='custom')return {start,end,label:'Custom range'};
  return {start:'2026-11-08',end:DEMO_END,label:'This week'};
}
function daysInRange(range){return listeningDays.filter(d=>d.key>=range.start&&d.key<=range.end);}
function summarizeDays(days){
  const artistMap=new Map(),genreMap=new Map();
  let total=0,seconds=0;
  for(const day of days){
    total+=day.total;seconds+=day.seconds;
    for(const artist of day.artists){
      if(!artistMap.has(artist.album.id))artistMap.set(artist.album.id,{album:artist.album,count:0,seconds:0,songMap:new Map()});
      const entry=artistMap.get(artist.album.id);entry.count+=artist.count;entry.seconds+=artist.seconds;
      for(const song of artist.songs){if(!entry.songMap.has(song.track.id))entry.songMap.set(song.track.id,{track:song.track,count:0,seconds:0});const s=entry.songMap.get(song.track.id);s.count+=song.count;s.seconds+=song.seconds;}
      if(!genreMap.has(artist.album.genre))genreMap.set(artist.album.genre,{name:artist.album.genre,count:0,seconds:0,artists:new Set()});
      const genre=genreMap.get(artist.album.genre);genre.count+=artist.count;genre.seconds+=artist.seconds;genre.artists.add(artist.album.id);
    }
  }
  const artists=[...artistMap.values()].map(a=>({...a,songs:[...a.songMap.values()].sort((x,y)=>y.count-x.count||x.track.id-y.track.id)})).sort((a,b)=>b.count-a.count||a.album.artist.localeCompare(b.album.artist));
  const genres=[...genreMap.values()].sort((a,b)=>b.count-a.count||a.name.localeCompare(b.name));
  return {total,seconds,artists,genres,days:days.length};
}
function chartWindow(range,offset){
  const end=shiftDate(range.end,-offset*7);
  const start=shiftDate(end,-6)<range.start?range.start:shiftDate(end,-6);
  return {start,end,days:daysInRange({start,end}),canPrevious:start>range.start,canNext:offset>0};
}
function daySegments(day){return [...day.artists.slice(0,3).map((artist,i)=>({id:artist.album.id,label:artist.album.artist,count:artist.count,rank:i+1})),{id:'others',label:'Others',count:day.artists.slice(3).reduce((n,a)=>n+a.count,0),rank:4}].filter(s=>s.count>0);}
const feedCache=new Map();
function dayEvents(day){
  if(feedCache.has(day.key))return feedCache.get(day.key);
  const pools=day.artists.flatMap(a=>a.songs.map(s=>({track:s.track,remaining:s.count})));
  const events=[];let clock=23*3600+45*60,turn=Number(day.key.slice(-2))*7;
  while(events.length<day.total){
    const available=pools.filter(p=>p.remaining>0),pool=available[turn%available.length];
    pool.remaining--;clock-=pool.track.seconds;
    events.push({id:day.key+'-'+events.length,day:day.key,track:pool.track,clock:Math.max(0,clock),time:Math.floor(Math.max(0,clock)/3600).toString().padStart(2,'0')+':'+Math.floor(Math.max(0,clock)%3600/60).toString().padStart(2,'0')});
    turn+=5;
  }
  feedCache.set(day.key,events);return events;
}
function feedForRange(range,query=''){
  const q=query.trim().toLocaleLowerCase();
  return daysInRange(range).slice().reverse().flatMap(day=>dayEvents(day)).filter(e=>!q||[e.track.title,e.track.album.artist,e.track.album.title,e.track.album.genre].join(' ').toLocaleLowerCase().includes(q));
}
const mapPositions=[[48,43],[23,25],[66,21],[17,58],[43,76],[73,62],[29,84],[11,37],[81,36],[65,85],[86,77],[39,14],[9,80],[88,13]];
const mapLinks=[[0,1],[0,2],[0,4],[0,5],[0,9],[1,3],[1,7],[1,11],[2,12],[2,13],[3,5],[3,6],[4,13],[5,8],[7,9],[8,10],[8,13],[9,10],[11,6]];
