'use strict';
const fs=require('node:fs');
const path=require('node:path');
const vm=require('node:vm');
const context=vm.createContext({console});
vm.runInContext(['data.js','model.js'].map(file=>fs.readFileSync(path.join(__dirname,'../dist',file),'utf8')).join('\n'),context);
const result=vm.runInContext(`(()=>{
  let checks=0;
  function assert(ok,message){checks++;if(!ok)throw Error(message);}
  for(const day of listeningDays){
    assert(day.total===day.artists.reduce((n,a)=>n+a.count,0),'Daily artist counts must equal scrobbles: '+day.key);
    assert(day.total===daySegments(day).reduce((n,s)=>n+s.count,0),'Stack segments must equal the daily total: '+day.key);
    assert(day.seconds===day.artists.reduce((n,a)=>n+a.seconds,0),'Daily listening duration must equal artist durations');
    assert(day.topAlbum.id===day.artists[0].album.id,'Calendar must show the actual most-played album');
    for(const artist of day.artists){
      assert(artist.count===artist.songs.reduce((n,s)=>n+s.count,0),'Artist counts must equal song counts');
      assert(artist.seconds===artist.songs.reduce((n,s)=>n+s.seconds,0),'Artist duration must equal song durations');
    }
    const events=dayEvents(day);
    assert(events.length===day.total,'Feed must include exactly the daily scrobbles');
    assert(events.reduce((n,e)=>n+e.track.seconds,0)===day.seconds,'Feed duration must match the stats');
    assert(new Set(events.map(e=>e.id)).size===events.length,'Feed IDs must be unique');
    assert(events.every((e,i)=>!i||events[i-1].clock>=e.clock),'Feed must be chronological');
  }
  for(const preset of ['week','month','year','custom']){
    const range=selectedRange(preset,'2026-10-28','2026-11-05');
    const summary=summarizeDays(daysInRange(range));
    assert(summary.total===feedForRange(range).length,'Range feed must match range stats: '+preset);
    assert(summary.total===summary.artists.reduce((n,a)=>n+a.count,0),'Range artist totals must reconcile');
    assert(summary.total===summary.genres.reduce((n,g)=>n+g.count,0),'Range genre totals must reconcile');
    assert(summary.seconds===summary.genres.reduce((n,g)=>n+g.seconds,0),'Genre durations must reconcile');
    const seen=[];
    for(let offset=0;offset<60;offset++){
      const window=chartWindow(range,offset);
      if(!window.days.length)break;
      seen.push(...window.days.map(d=>d.key));
    }
    assert(new Set(seen).size===seen.length,'Week navigation must not repeat days');
    assert(seen.length===summary.days,'Week navigation must cover the entire chosen timeframe');
  }
  assert(summarizeDays(daysInRange(selectedRange('week'))).total===687,'Reference week must remain 687 scrobbles');
  assert(summarizeDays(daysInRange(selectedRange('month'))).total===1462,'Reference month must remain 1462 scrobbles');
  const firstWeek=chartWindow(selectedRange('month'),1);
  assert(firstWeek.start==='2026-11-01'&&firstWeek.end==='2026-11-07','Previous week must use the right dates');
  assert(firstWeek.days.reduce((n,d)=>n+d.total,0)===775,'Previous week must use its own listening data');
  assert(feedForRange(selectedRange('week'),'no-such-track-xyz').length===0,'Search must return a genuine empty result');
  assert(feedForRange(selectedRange('week'),'radiohead').every(e=>e.track.album.artist==='Radiohead'),'Artist search must filter exactly');
  const single={start:'2026-11-14',end:'2026-11-14'};
  assert(chartWindow(single,0).days.length===1,'A one-day range must display one bar');
  assert(summarizeDays(daysInRange(single)).total===85,'A one-day range must use its own total');
  return {passed:true,checks,days:listeningDays.length};
})()`,context);
console.log(JSON.stringify(result));
