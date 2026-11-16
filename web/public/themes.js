'use strict';
// Shared by the first-paint bootstrap, app, and appearance previews.
const THEME_BASES={
  dark:{bg:'#20231f',surface:'#252b21','surface-2':'#2b3325',ink:'#e1e5d9',muted:'#a0ad91',subtle:'#8e9e7b',line:'#414d35','line-strong':'#63734e',accent:'#c9df8c','segment-1':'#c9df8c','segment-2':'#9cae76','segment-3':'#73875a','segment-4':'#46563a','map-line':'#6c8052','map-active':'#d9b579',heart:'#cdad79'},
  light:{bg:'#f6f6ee',surface:'#fafaf4','surface-2':'#eaf0df',ink:'#2c3827',muted:'#586d46',subtle:'#64764e',line:'#d4ddc7','line-strong':'#a7b895',accent:'#4e6b32','segment-1':'#4e6c34','segment-2':'#7d955c','segment-3':'#a6b68b','segment-4':'#d4dec3','map-line':'#a1b28a','map-active':'#916c33',heart:'#926b34'}
};
function themeLuminance(hex){const rgb=hex.slice(1).match(/../g).map(v=>parseInt(v,16)/255).map(v=>v<=.04045?v/12.92:((v+.055)/1.055)**2.4);return rgb[0]*.2126+rgb[1]*.7152+rgb[2]*.0722;}
function themeContrast(a,b){const x=themeLuminance(a),y=themeLuminance(b);return (Math.max(x,y)+.05)/(Math.min(x,y)+.05);}
function themeInk(background){return themeContrast(background,'#000000')>=themeContrast(background,'#ffffff')?'#000000':'#ffffff';}
function palette(id,label,mode,overrides={}){
  const colors={...THEME_BASES[mode],...overrides};
  colors['accent-ink']=themeInk(colors.accent);
  colors['cover-border']=colors.bg;
  colors.hover=colors.accent+'0c';
  colors.dot=colors['line-strong']+'45';
  for(let i=1;i<=4;i++)colors['segment-'+i+'-ink']=themeInk(colors['segment-'+i]);
  return {id,label,mode,colors};
}
const THEMES=[
  palette('dark','Signal','dark'),
  palette('graphite','Graphite','dark',{bg:'#242527',surface:'#2b2d30','surface-2':'#34373b',ink:'#e5e6e8',muted:'#b1b5bc',subtle:'#9fa5ae',line:'#41454b','line-strong':'#656d77',accent:'#d1d6df','segment-1':'#d1d6df','segment-2':'#a8b0bd','segment-3':'#7c8797','segment-4':'#47515f','map-line':'#757f8e','map-active':'#dde2eb',heart:'#d1d6df'}),
  palette('obsidian','Obsidian','dark',{bg:'#141414',surface:'#1c1b19','surface-2':'#2b2721',ink:'#eee8dc',muted:'#bdaf97',subtle:'#a99b85',line:'#40382d','line-strong':'#736045',accent:'#e9bb77','segment-1':'#e9bb77','segment-2':'#b99058','segment-3':'#8d704b','segment-4':'#514432','map-line':'#8a704b','map-active':'#e9bb77',heart:'#e9bb77'}),
  palette('forest','Forest','dark',{bg:'#14281f',surface:'#1b3026','surface-2':'#253e30',ink:'#e0ede1',muted:'#aec8b4',subtle:'#95b39e',line:'#355140','line-strong':'#5c8268',accent:'#a6dfb8','segment-1':'#a6dfb8','segment-2':'#7dbb94','segment-3':'#548665','segment-4':'#32533f','map-line':'#689577','map-active':'#c1d997',heart:'#b5d79d'}),
  palette('dusk','Dusk','dark',{bg:'#2a2331',surface:'#312a39','surface-2':'#403247',ink:'#eee2ee',muted:'#c6afca',subtle:'#b79fbd',line:'#55405d','line-strong':'#886891',accent:'#dfb2e2','segment-1':'#dfb2e2','segment-2':'#ba8fbe','segment-3':'#8e6c99','segment-4':'#5a4566','map-line':'#9879a2','map-active':'#e6be98',heart:'#e6be98'}),
  palette('light','Daylight','light'),
  palette('sand','Sand','light',{bg:'#f5eddf',surface:'#faf5eb','surface-2':'#eee1cb',ink:'#493a27',muted:'#7c5e3e',subtle:'#806344',line:'#deceb7','line-strong':'#bba17d',accent:'#98602c','segment-1':'#98602c','segment-2':'#ba905c','segment-3':'#cfb48a','segment-4':'#e6d8bf','map-line':'#baa17d','map-active':'#98602c',heart:'#a46439'}),
  palette('sage','Sage','light',{bg:'#edf3e7',surface:'#f7faf2','surface-2':'#e0ebd4',ink:'#2c412d',muted:'#526c4c',subtle:'#5b7353',line:'#c7d9bc','line-strong':'#98b185',accent:'#456d42','segment-1':'#456d42','segment-2':'#7c9a67','segment-3':'#a4b990','segment-4':'#d0dfbf','map-line':'#9aaf8a','map-active':'#607334',heart:'#6b7137'}),
  palette('lavender','Lavender','light',{bg:'#f2eef8',surface:'#faf7fd','surface-2':'#e8def2',ink:'#40304f',muted:'#6d517f',subtle:'#765c86',line:'#d7c9e5','line-strong':'#af93c4',accent:'#775194','segment-1':'#775194','segment-2':'#a07eba','segment-3':'#bba4ce','segment-4':'#dfd2eb','map-line':'#b39cc3','map-active':'#8c6175',heart:'#95627d'}),
  palette('rose','Rose','light',{bg:'#fbf0ef',surface:'#fff7f5','surface-2':'#f2e0df',ink:'#503038',muted:'#80545f',subtle:'#86616a',line:'#e6cbd0','line-strong':'#c19aa3',accent:'#9d4d65','segment-1':'#9d4d65','segment-2':'#bd8293','segment-3':'#d4a7b1','segment-4':'#efd7dc','map-line':'#c39ba7','map-active':'#9d4d65',heart:'#9d4d65'})
];
function applyThemeChoice(id){
  const theme=THEMES.find(t=>t.id===id)||THEMES[0];
  const root=document.documentElement;
  root.dataset.theme=theme.id;root.dataset.themeMode=theme.mode;
  root.style.colorScheme=theme.mode;
  for(const [key,value] of Object.entries(theme.colors))root.style.setProperty('--'+key,value);
  const meta=document.querySelector('meta[name="theme-color"]');
  if(meta)meta.content=theme.colors.bg;
  return theme;
}

applyThemeChoice('dark');
