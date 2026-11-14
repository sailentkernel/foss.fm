const albums=[
 {id:'rainbows',artist:'Radiohead',title:'In Rainbows',year:2007,plays:124,genre:'art rock'},
 {id:'heaven',artist:'Cocteau Twins',title:'Heaven or Las Vegas',year:1990,plays:96,genre:'dream pop'},
 {id:'vespertine',artist:'Björk',title:'Vespertine',year:2001,plays:73,genre:'art pop'},
 {id:'souvlaki',artist:'Slowdive',title:'Souvlaki',year:1993,plays:59,genre:'shoegaze'},
 {id:'longseason',artist:'Fishmans',title:'LONG SEASON',year:1996,plays:47,genre:'neo-psychedelia'},
 {id:'velocity',artist:'Sweet Trip',title:'Velocity : Design : Comfort',year:2003,plays:41,genre:'glitch pop'},
 {id:'death',artist:'Have a Nice Life',title:'Deathconsciousness',year:2008,plays:27,genre:'post-punk'},
 {id:'cherry',artist:'Beach House',title:'Depression Cherry',year:2015,plays:34,genre:'dream pop'},
 {id:'music',artist:'Boards of Canada',title:'Music Has the Right to Children',year:1998,plays:31,genre:'IDM'},
 {id:'dummy',artist:'Portishead',title:'Dummy',year:1994,plays:27,genre:'trip hop'},
 {id:'ambient',artist:'Aphex Twin',title:'Selected Ambient Works 85–92',year:1992,plays:23,genre:'ambient techno'},
 {id:'disintegration',artist:'The Cure',title:'Disintegration',year:1989,plays:19,genre:'gothic rock'},
 {id:'adan',artist:'Ichiko Aoba',title:'Windswept Adan',year:2020,plays:16,genre:'chamber folk'},
 {id:'dots',artist:'Stereolab',title:'Dots and Loops',year:1997,plays:14,genre:'art pop'}
];
const trackData=[['Nude',0,'Now listening'],['Heaven or Las Vegas',1,'4 min ago'],['Cherry-coloured Funk',1,'8 min ago'],['Reckoner',0,'13 min ago'],['Unison',2,'18 min ago'],['Alison',3,'25 min ago'],['LONG SEASON',4,'31 min ago'],['Dsco',5,'1 hour ago'],['Bloodhail',6,'1 hour ago'],['Space Song',7,'1 hour ago'],['Everything You Do Is a Balloon',8,'2 hours ago'],['Roads',9,'2 hours ago'],['Xtal',10,'2 hours ago'],['Plainsong',11,'3 hours ago'],['Porcelain',12,'3 hours ago'],['Brakhage',13,'3 hours ago'],['Weird Fishes / Arpeggi',0,'4 hours ago'],['Pagan Poetry',2,'4 hours ago'],['When the Sun Hits',3,'5 hours ago'],['Levitation',7,'5 hours ago'],['Lorelei',1,'Yesterday'],['Chocolate Matter',5,'Yesterday'],['Sour Times',9,'Yesterday'],['Dayvan Cowboy',8,'Yesterday']];
const tracks=trackData.map(([title,a,time],i)=>({id:i,title,album:albums[a],time}));
// Shared fictional catalogue. All analytics are derived in model.js.
