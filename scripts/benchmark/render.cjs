const fs=require("fs"),sharp=require("sharp"),path=require('path'),assert=require('node:assert/strict')
// Run node render.cjs <quack version>. Needs sharp, Inter and JetBrains Mono.
const root=__dirname,repo=path.join(root,'../..')
function read(n){return fs.readFileSync(path.join(root,n),"utf8").trim()}
const ids=["single","spread","dense","m65536","m262144","line"]
const sizes=[134217729,134217738,134217729,2162688,8650752,33554433]
const E=[['subl','Sublime Text','ST'],['zed','Zed','Z'],['codium','VSCodium','VC']]
const labels=[["128 MiB","One edit, 128-byte lines"],["128 MiB, 10 edits","Spread through the file"],["128 MiB dense","One edit, 8-byte lines"],["65,536 edits","2 MiB file"],["262,144 edits","8 MiB file"],["32 MiB","Single line"]]
const rows=n=>read(n).split(/\r?\n/).map(x=>JSON.parse(x))
const trials=rows('results.jsonl').filter(t=>!t.superseded)
assert(trials.every(t=>!t.timeline||['save8k','save8m'].includes(t.case)))
const median=l=>{l=[...l].sort((a,b)=>a-b);return l[(l.length-1)/2]}
const cell=(disk,id,editor)=>{
 const list=trials.filter(t=>t.storage==disk&&t.case==ids[id]&&t.editor==editor)
 assert(list.length)
 if(list.some(t=>!t.ok||t.ms==null)){const t=list.find(t=>!t.ok||t.ms==null);return {fail:t}}
 assert.equal(list.length,3)
 for(const t of list){assert.equal(t.size,sizes[id]+(t.final_newline?1:0));assert(t.alive)}
 return {ms:median(list.map(t=>t.ms))}
}
const tests=['tmpfs','SSD'].map(disk=>labels.map((label,i)=>{
 const q=cell(disk,i,'quack').ms
 const flushed=['quack','zed'].map(e=>disk=='SSD'?median(trials.filter(t=>t.storage==disk&&t.case==ids[i]&&t.editor==e).map(t=>{assert(t.flushed_ms>=t.ms);return t.flushed_ms})):0)
 // On the SSD, compare the times at which the save was on disk.
 return {label,q,flushed,o:E.map(([e])=>{const c=cell(disk,i,e);return c.ms?{ms:c.ms,x:disk=='SSD'?(e=='zed'?flushed[1]:c.ms)/flushed[0]:c.ms/q}:c})}
}))
const startup=[['startup','Small file','8 KB of text'],['startup128','128 MiB file','128-byte lines']].map(([id,...label])=>{
 const time=editor=>{
  const list=trials.filter(t=>t.case==id&&t.editor==editor)
  assert.equal(list.length,5)
  for(const t of list)assert(t.ok&&t.alive&&t.ms&&t.size==t.expected)
  return median(list.map(t=>t.ms))
 }
 const q=time('quack')
 return {label,q,o:E.map(([e])=>({ms:time(e),x:time(e)/q}))}
})
const why=(t,short)=>t.changed==10000?(short?'10,000-cursor cap':'hit its default 10,000-cursor cap'):t.ready===false?(short?'Not ready':'never became ready to edit'):t.ms==null?(short?'Over 45 s':'did not finish saving within 45 s'):(short?'Wrong bytes':'saved the wrong bytes')
const [ram,ssd]=tests,fmt=x=>x.toLocaleString('en-US',{maximumFractionDigits:1,minimumFractionDigits:1})+' ms',whole=x=>Math.round(x).toLocaleString('en-US')+' ms',ratio=x=>x.toFixed(2)+'×'
console.table([...startup,...ram,...ssd].map(({label,q,o})=>[label[0],fmt(q),...o.flatMap(c=>c.ms?[fmt(c.ms),ratio(c.x)]:[why(c.fail,1),''])]))
// Geometric mean of every completed benchmark.
const overall=E.map((_,j)=>{
 const xs=[...startup,...ram,...ssd].map(t=>t.o[j].x).filter(Boolean)
 return {x:Math.exp(xs.reduce((a,x)=>a+Math.log(x),0)/xs.length),n:xs.length}
})
const total=startup.length+ram.length+ssd.length
console.log('Overall',overall,'of',total)
// These paired saves are separate from the 14 baseline speedups.
const editors=[['quack','Quack'],...E]
const saves=[['save8k','8 KiB',8192],['save8m','8 MiB',8388608]].map(([id,size,bytes])=>{
 const times=editors.map(([editor])=>{
  const supported=editor==='quack'||editor==='codium'
  return [false,true].map(on=>{
   const list=trials.filter(t=>t.case===id&&t.editor===editor&&t.timeline===on&&t.storage==='SSD')
   if(on&&!supported){assert.equal(list.length,0);return null}
   assert.equal(list.length,3,editor+' '+id+' timeline='+on)
   for(const t of list){
    assert(t.ok&&t.alive&&t.ms>0&&t.size===bytes+1)
    if(supported)assert(t.history_verified)
   }
   return median(list.map(t=>t.ms))
  })
 })
 console.log(size,times)
 return {size,times}
})
const QV=process.argv[2]
assert(QV,'Pass the Quack version to print')
let els=[]
const W=1560,SH=330,historyHeight=532,H=historyHeight+2370+36+SH+150+55,M=68,R=W-M
let bg='#10141d',fg='#f7f8fb',light='#d1d9e7',sub='#a5b3c9',grid='#304053',gold='#ffd356',blue='#6bd9f4',purple='#c0a3ff',pink='#ff9cc8',green='#62e0b0',red='#ff9387'
const font='Inter',display='Inter Display',mono='JetBrains Mono'
function out(s){els.push(s)}
function esc(x){return (''+x).replaceAll('&','&amp;').replaceAll('<','&lt;').replaceAll('>','&gt;')}
function text(x,y,t,z,color=fg,w=500,anchor='start',f=font,sp=0,style=''){out('<text x="'+x+'" y="'+y+'" font-size="'+z+'" font-weight="'+w+'" font-family="'+f+'" fill="'+color+'" text-anchor="'+anchor+'" letter-spacing="'+sp+'" '+style+'>'+esc(t)+'</text>')}
function rect(x,y,w,h,fill,r=0,a=1){out('<rect x="'+x+'" y="'+y+'" width="'+w+'" height="'+h+'" rx="'+r+'" fill="'+fill+'" opacity="'+a+'"/>')}
function line(x1,y1,x2,y2,c=grid,sw=1.5,a=1,dash=''){out('<path d="M'+x1+' '+y1+'L'+x2+' '+y2+'" fill="none" stroke="'+c+'" stroke-width="'+sw+'" opacity="'+a+'" stroke-dasharray="'+(dash||'none')+'"/>')}
function circ(x,y,r,f,alpha=1){out('<circle cx="'+x+'" cy="'+y+'" r="'+r+'" fill="'+f+'" opacity="'+alpha+'"/>')}
function pathD(d,f,a=1){out('<path d="'+d+'" fill="'+f+'" opacity="'+a+'"/>')}
const cols=[blue,pink,purple]
function dot(x,y,c,r=9){if(c==pink){rect(x-r+1,y-r+1,2*r-2,2*r-2,c,2);return}if(c==purple)pathD('M'+x+' '+(y-r-1)+'l'+(r+1)+' '+(r+1)+' -'+(r+1)+' '+(r+1)+' -'+(r+1)+' -'+(r+1)+'Z',c);else circ(x,y,r,c)}
function over(x,y,s,c=sub,side='start',z=21){text(x,y,s,z,c,700,side,mono,1.6)}
function label(x,y,s,c,sz=27){dot(x+9,y-9,c);text(x+32,y,s,sz,c,650,'start',display,-.1)}
function rule(y){line(M,y,R,y)}
function heading(y,n,title,note){text(M,y,n,28,gold,700,'start',mono,-.6);line(M+53,y-27,M+53,y+1,'#686d79',2);text(M+76,y,title,44,fg,710,'start',display,-.9);text(R,y-2,note,24,light,500,'end',font,-.2)}
function icon(x,y,yes){let c=yes?green:red
 circ(x,y,16,c,.12)
 out('<path transform="translate('+x+' '+y+')" d="'+(yes?'M-7 0l5 5 10 -11':'M-6 -6L6 6M6 -6L-6 6')+'" stroke="'+c+'" stroke-width="3.6" stroke-linecap="round" stroke-linejoin="round" fill="none"/>')
}
const wordmark=read('../../assets/icons/quack/in-app/wordmark.svg').replace(/^<svg[^>]*>/,'').replace(/<\/svg>$/,'')
out('<defs><linearGradient id="header" x1="0%" y1="0%" x2="95%" y2="100%"><stop stop-color="#1f2c3b"/><stop offset="1" stop-color="#151a25"/></linearGradient><linearGradient id="ray"><stop stop-color="#ebb34a" stop-opacity="0"/><stop offset=".52" stop-color="#ffce4d" stop-opacity=".85"/><stop offset="1" stop-color="#ffeeb2" stop-opacity=".36"/></linearGradient><linearGradient id="water"><stop stop-color="#1a2433"/><stop offset="1" stop-color="#171f2d"/></linearGradient></defs>')
rect(0,0,W,H,bg)
rect(0,0,W,342,'url(#header)')
// A set of tapering lines follows the top edge of the headline.
for(let i=0;i<13;i++){
 let x=365+i*7,y=39+i*5
 out('<path d="M'+x+' '+y+'H'+(642+i*16)+'c165 0 174 -149 368 -149h570" fill="none" stroke="url(#ray)" stroke-width="'+(i==6?4:1.55)+'" opacity="'+(i==6?.98:.32)+'"/>')
}
out('<g transform="translate('+(M-2)+' 38) scale(.076) translate(0 -16)">'+wordmark+'</g>')
over(R,85,"LINUX   /   EDITOR STRESS TEST",light,'end',23)
text(M,208,'Overall speedup',73,fg,790,'start',display,-2)
text(M,266,''+total+' benchmarks with local history off',27,light,500,'start',display,-.2)
text(M,306,'Geometric mean of completed tests  •  SSD times include the flush',19.5,light,500,'start',display)
line(690,149,690,299,'#425168',1.8)
E.forEach(([,name],i)=>{const x=[832,1100,1366][i]
 text(x,226,ratio(overall[i].x),72,cols[i],780,'middle',display,-2.4)
 text(x,266,'as fast as',23,light,500,'middle',display,-.2)
 text(x,298,name,27,fg,600,'middle',display,-.3)
 if(overall[i].n<total)text(x,326,overall[i].n+' of '+total+' completed',19,sub,500,'middle',display)
})
line(0,342,W,342,'#3b495d',1.6)
// Startup sits between the header and the sections below, which shift down by SH.
rect(0,342,W,SH,'url(#water)')
heading(414,'01','Startup → edit','Median of 5 warm starts   •   RAM disk')
over(M,473,'WORKLOAD')
over(530,473,'QUACK',gold,'end')
const tx=[562,872,1182]
E.forEach(([,name],j)=>label(tx[j]+22,473,name,cols[j],26))
rule(494)
startup.forEach(({label:[t1],q,o},i)=>{
 const y=537+i*55
 text(M,y,t1,29,fg,600,'start',display,-.1)
 text(530,y,fmt(q),25,gold,630,'end',mono,-.95)
 o.forEach((c,j)=>{
  text(tx[j]+185,y,fmt(c.ms),24,light,530,'end',mono,-.95)
  text(tx[j]+298,y,ratio(c.x),29,c.x<1?sub:cols[j],700,'end',display,-.4)
 })
 if(!i)rule(y+17)
})
for(const x of tx)line(x,450,x,611,'#364357',1.6)
text(M,648,'From launching the app with a file to the first typed character being saved. × is the other editor’s time ÷ Quack’s time.',24,sub,470,'start',display)
out('<g transform="translate(0 '+SH+')">')
heading(414,'02','RAM disk','Median of 3 runs per completed test')
text(M,460,'Quack speedup',27,light,600,'start',display)
text(M+211,460,'=',26,sub,500)
text(M+245,460,'other editor’s time ÷ Quack’s time',27,light,450,'start',display)
E.forEach(([,name],i)=>label([866,1140,1280][i],460,(i?'':'vs ')+name,cols[i],26))
const FOOT='Each tick doubles the speedup. Zed’s split-into-lines action has no default Linux shortcut, so we bound one.'
const base=530,pitch=78,X=r=>base+pitch*Math.log2(r)
over(M,524,'WORKLOAD')
over(488,524,'QUACK',gold,'end')
const top=546,rowH=150,bottom=top+rowH*6
for(let pow=0;pow<=9;pow++){
 const x=X(2**pow)
 text(x,524,2**pow+'×',22,pow?sub:gold,600,'middle',mono)
 line(x,top,x,bottom,pow?'#324254':gold,pow?1.4:2.6,pow?.95:.65,pow?'4 6':'')
}
rule(545)
ram.forEach(({label:[t1,t2],q,o},i)=>{
 let y=top+rowH*i+rowH/2
 text(M,y-2,t1,33,fg,670,'start',display,-.3)
 text(M,y+32,t2,24,sub,480,'start',font,-.1)
 text(488,y+10,fmt(q),29,gold,670,'end',mono,-1.15)
 o.forEach((c,j)=>{
   const b=y-44+j*44,col=cols[j]
   if(c.fail){
     line(base,b,base+36,b,'#827c9a',2,.9,'4 4')
     const t=E[j][1]+' '+why(c.fail)
     rect(base+42,b-17,t.length*11.6,34,bg)
     text(base+50,b+8,t,24,'#c3bad9',500,'start',display)
     return
   }
   const x=X(c.x),x0=Math.min(base,x)
   rect(x0,b-4.5,Math.abs(x-base),9,col,0,.81)
   dot(x,b,col,10)
   const tx=Math.max(x,base)+23
   rect(tx-4,b-19,c.x>=100?272:c.x>=10?258:236,38,bg)
   text(tx,b+11,ratio(c.x),32,col,720,'start',display,-.55)
   text(tx+(c.x>=100?134:c.x>=10?116:100),b+9,fmt(c.ms),24,light,530,'start',display,-.2)
 })
 if(i<5) rule(top+rowH*(i+1))
})
rule(bottom)
text(M,bottom+40,FOOT,24,sub,470,'start',display)
const dy=1372-1192+150
out('<g transform="translate(0 '+dy+')">')
rect(0,1192,W,591,'url(#water)')
heading(1259,'03','SSD','Median of 3 runs per completed test   •   Disk times vary')
over(M,1318,'WORKLOAD')
over(438,1318,'QUACK',gold,'end')
over(582,1318,'FLUSHED',sub,'end')
const sx=[594,846,1240],tw=[160,138,160],rx=[244,386,246]
E.forEach(([,name],j)=>label(sx[j]+16,1318,name,cols[j],26))
over(sx[1]+280,1318,'FLUSHED',sub,'end')
rule(1339)
ssd.forEach(({label:[t1],q,flushed,o},i)=>{
 let y=1382+i*55
 text(M,y,i==5?'32 MiB single line':t1,29,fg,600,'start',display,-.1)
 text(438,y,whole(q),23,gold,630,'end',mono,-.95)
 text(582,y,whole(flushed[0]),22,sub,530,'end',mono,-.95)
 o.forEach((c,j)=>{
  if(c.ms){text(sx[j]+tw[j],y,whole(c.ms),22,light,530,'end',mono,-.95);text(sx[j]+rx[j],y,ratio(c.x),27,c.x<1?sub:cols[j],700,'end',display,-.4)}
  else text(sx[j]+130,y-1,why(c.fail,1),23,sub,480,'middle',display)
 })
 text(sx[1]+280,y,whole(flushed[1]),22,sub,530,'end',mono,-.95)
 if(i<5) rule(y+17)
})
for(const x of sx)line(x,1295,x,1666,'#364357',1.6)
text(M,1713,'Ratios compare when the save was on disk. Sublime Text and VSCodium flush before their time stops, so they need no extra column.',24,sub,470,'start',display)
text(M,1747,'Quack puts large files in place, then flushes them. Zed doesn’t flush, so we did it right after each of its saves.',24,sub,470,'start',display)
out('<g transform="translate(0 1783)">')
heading(70,'04','Timeline saves','SSD   •   One edit   •   Median of 3 runs')
text(M,118,'Time from typing to file close or rename. We checked local history separately after the editor quit.',26,light,470,'start',display)
over(M,182,'FILE')
over(278,182,'HISTORY')
const centers=[633,870,1110,1360]
editors.forEach(([,name],j)=>text(centers[j],182,name,28,[gold,...cols][j],650,'middle',display))
rule(203)
saves.forEach(({size,times},i)=>{
 const y=246+i*121
 text(M,y+28,size,32,fg,650,'start',display)
 for(let k=0;k<2;k++){
  const baseline=y+k*52
  rect(278,baseline-24,54,28,k?green:grid,14)
  circ(k?318:292,baseline-10,10,k?bg:light)
  text(350,baseline,k?'On':'Off',26,k?green:light,600,'start',display)
  times.forEach((pair,j)=>{
   const ms=pair[k]
   if(ms===null)text(centers[j],baseline,'Unsupported',23,sub,500,'middle',display)
   else text(centers[j],baseline,fmt(ms),28,j?light:gold,620,'middle',mono,-.8)
  })
 }
 rule(y+78)
})
text(M,490,'Quack and VSCodium used a 16 MiB history limit. Sublime Text and Zed have no built-in local save history.',24,sub,470,'start',display)
out('</g>')
out('<g transform="translate(0 '+(135+historyHeight)+')">')
heading(1710,'05','File and display checks','No editor crashes observed')
const checks=JSON.parse(read('checks.json'))
for(let part=0;part<2;part++){
 const x=M+part*745
 const head=[['Q',gold],['ST',blue],['Z',pink],['VC',purple]]
 for(let j=0;j<4;j++)text(x+430+j*72,1774,head[j][0],23,head[j][1],680,'middle',mono)
 for(let i=0;i<3;i++){
  const [name,...vals]=checks[part*3+i],y=1820+i*52
  line(x,y-32,x+671,y-32,grid,1.2)
  text(x,y+3,name,25.5,light,530,'start',display,-.25)
  vals.forEach((v,j)=>icon(x+430+j*72,y-6,v))
 }
}
rect(0,1970,W,H-historyHeight-dy-135-SH-1970,'#1b2432')
text(M,2018,'Q  Quack '+QV,24,gold,650,'start',display)
text(330,2018,'ST  Sublime Text 4215',24,blue,650,'start',display)
text(610,2018,'Z  Zed 1.33.0',24,pink,650,'start',display)
text(800,2018,'VC  VSCodium 1.143.17232',24,purple,650,'start',display)
text(R,2018,'Core i7-6500U / Linux / Xvfb',23,light,530,'end',display)
text(M,2064,'Fresh profiles and generated files. Edit times run from the first keystroke to file close or rename, excluding file opening.',24,light,450,'start',display)
text(M,2104,'Only byte-verified saves count. The overall comparison excludes Timeline saves.',24,light,450,'start',display)
text(R,2104,'github.com/QuackEditor/Quack',24,gold,630,'end',display)
out('</g></g></g>')
const svg='<svg xmlns="http://www.w3.org/2000/svg" width="'+W+'" height="'+H+'" viewBox="0 0 '+W+' '+H+'"><title>Quack, Sublime Text, Zed and VSCodium on Linux</title>'+els.join('\n')+'</svg>'
;(async()=>{
 const png=await sharp(Buffer.from(svg),{density:144}).png().toBuffer()
 await sharp(png).resize(W).png({compressionLevel:9,palette:true,quality:95,effort:10})
  .toFile(path.join(repo,'docs/quack-benchmark.png'))
})()
