const { readFileSync } = require('node:fs');
const { join } = require('node:path');
const test = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');

const html=readFileSync(join(__dirname, 'index.html'), 'utf8');
const script = html.split('<script>')[1].split('</script>')[0];
const startup = "persist();selectUI();refresh();";
assert.ok(script.includes(startup));
const methods = script.slice(0, script.indexOf(startup));
const base = 1796652800;
function element(tag = '') {
  const classes = new Set();
  return {
    tag, textContent: '', children: [], dataset: {}, style: {}, attributes: {},
    setAttribute(name, value) { this.attributes[name] = value; },
    classList: {
      add: name => classes.add(name), remove: name => classes.delete(name),
      contains: name => classes.has(name),
      toggle: (name, on) => on ? classes.add(name) : classes.delete(name)
    },
    querySelectorAll: () => [],
    addEventListener() {}, focus() {}, select() {},
    replaceChildren() { this.children.length = 0; this.textContent = ''; },
    append(...children) { this.children.push(...children); for (const child of children) child.parent = this; },
    remove() { if (this.parent) this.parent.children = this.parent.children.filter(child => child !== this); }
  };
}
function render(windows, now, { minutes, mode = 'live', click, select, saved, windowsByCrossing, conflicts, timingPending, page = 'http://localhost/', browser = {}, fetchImpl, plotWidth, recent, validatedGateCycles } = {}) {
  const elements = new Map();
  const document = {
    querySelectorAll: () => [],
    createElement: element,
    getElementById(id) { if(!elements.has(id)) elements.set(id, element()); return elements.get(id); }
  };
  if(plotWidth)document.getElementById('timeline').clientWidth=plotWidth;
  const storage = new Map(saved ? [['crossingwatch.v4',JSON.stringify(saved)]] : []);
  const clock={now};
  const ctx = vm.createContext({
    localStorage: {getItem:key=>storage.get(key),setItem:(key,value)=>storage.set(key,value),removeItem:key=>storage.delete(key)},
    document, URL, URLSearchParams, location: new URL(page), navigator: browser,
    AbortController, setTimeout, clearTimeout, fetch: fetchImpl,
    Date: class extends Date { static now() { return clock.now*1000; } },
    windows, mode, windowsByCrossing, conflicts, timingPending, recent, validatedGateCycles, fetched: now
  });
  vm.runInContext(methods + `
    snap={mode, fetched, validatedGateCycles, windows:windowsByCrossing??{serpentine:windows},crossingConflicts:{serpentine:conflicts},timingPending:{serpentine:timingPending},recentClosures:recent?{serpentine:recent}:undefined};
    selectUI();
  `, ctx);
  const picker=elements.get('crossing-select');
  const initial=picker.value;
  if(select){picker.value=select; picker.onchange({currentTarget:picker});}
  const text = n => [n.textContent, ...n.children.map(text)].join(' ');
  return {
    elements, ctx, clock, initial, crossing: picker.value, saved:{crossing:storage.get('crossingwatch.crossing')}, storage,
    rows: elements.get('windows').children.filter(n => n.className === 'window'),
    listed: text(elements.get('windows')),
    headline: elements.get('headline').textContent,
    detail: elements.get('explain').textContent,
    counts: elements.get('timeline').children.filter(n=>n.className.startsWith('chart-count')),
    bands: elements.get('timeline').children.filter(n=>n.tag==='i')
  };
}
const windowAt = (start, end, riskEnd) => ({
  start: base+start, end: base+end, riskStart: base+start-60, riskEnd: base+riskEnd,
  trains: [{direction:'N', kind:'DART', eta:base+end-45}]
});
test('an expired closure estimate does not show a delay row while its timing risk remains', () => {
  const v = render([windowAt(-180, -10, 30)], base);
  assert.equal(v.rows.length, 0);
  assert.equal(v.headline, 'No delay time to show');
});

test('a modeled reopening stays visible as a chart gap without extra text', () => {
  const second={...windowAt(215,430,490),estimatedBreakBefore:20};
  const v=render([windowAt(0,195,255),second],base);
  assert.equal(v.rows.length,2);
  assert.doesNotMatch(v.listed,/20-second break/);
  assert.equal(v.headline,'Delay expected now');
  assert.match(v.detail,/Estimated until/);
  const seconds = p=>Math.round(Number.parseFloat(p)*18);
  assert.deepEqual(v.bands.map(n=>[seconds(n.style.left),seconds(n.style.width)]),[[0,195],[215,215]]);
  assert.ok(v.bands.every(n=>n.className==='chart-band'));
});
test('an active estimated break is not advertised as open', () => {
  const second={...windowAt(215,430,490),estimatedBreakBefore:20};
  const v=render([windowAt(0,195,255),second],base+200);
  assert.equal(v.headline,'Short break estimated');
  assert.doesNotMatch(v.detail,/gates open|safe/i);
});
test('conflicting times show no combined end, wait countdown, or unearned break', () => {
  const v=render([windowAt(0,195,255),windowAt(160,420,480),windowAt(405,643,703)],base,{minutes:1});
  assert.equal(v.rows.length,1);
  assert.equal(v.headline,'Delay expected now');
  assert.equal(v.detail,'');
  assert.doesNotMatch(v.listed,/uncertain|reopening/i);
  assert.doesNotMatch(v.listed,/ – |second break/);
  assert.equal(v.bands.filter(n=>n.className==='chart-band overlap').length,1);
  assert.equal(v.bands.find(n=>n.className==='chart-band overlap').title,undefined);

});
test('separate cycles show just the number of trains expected', () => {
  const one=windowAt(0,195,255);
  const two={...windowAt(215,430,490),trains:[{direction:'N'},{direction:'S'}]};
  const v=render([one,two],base);
  const counts=v.rows.map(row=>row.children.at(-1).children.find(x=>x.className==='window-trains')?.textContent);
  assert.deepEqual(counts,['1 train','2 trains']);
  assert.deepEqual(v.bands.map(n=>n.dataset.trains),['1','2']);
  assert.deepEqual(v.counts.map(n=>n.textContent),['1','2']);
  assert.doesNotMatch(v.listed,/northbound|southbound/i);
});
test('overlapping cycles do not masquerade as one multi-train closure', () => {
  const v=render([windowAt(0,195,255),windowAt(170,390,450)],base);
  assert.equal(v.rows.length,1);
  assert.doesNotMatch(v.listed,/\d trains?/);
  assert.ok(v.bands.filter(n=>n.className.includes('overlap')).every(n=>!n.textContent&&!n.dataset.trains));
  assert.match(v.listed,/Around/);
});
test('a short bar still shows its number without changing its duration', () => {
  const v=render([windowAt(0,20,90)],base);
  assert.equal(v.bands[0].dataset.trains,'1');
  assert.equal(v.counts[0].textContent,'1');
  assert.equal(v.counts[0].className,'chart-count compact');
  assert.equal(Math.round(parseFloat(v.bands[0].style.width)*18),20);
  assert.match(v.listed,/1 train/);
});
test('the graph clips to thirty minutes and does not plot unavailable data', () => {
  const v=render([windowAt(-40,100,140),windowAt(1700,1900,2000)],base,{minutes:8});
  const seconds=p=>Math.round(Number.parseFloat(p)*18);
  assert.deepEqual(v.bands.map(n=>[seconds(n.style.left),seconds(n.style.width)]),[[0,100],[1700,100]]);
  const bad=render([windowAt(0,200,240)],base,{mode:'unavailable'});
  assert.equal(bad.bands.length,0);
  assert.equal(bad.elements.get('timeline').attributes['aria-disabled'],'true');
});

test('no expired estimates or estimates beyond thirty minutes appear in the display', () => {
  const v = render([windowAt(-180, -10, 30),windowAt(1800,2000,2100)], base+30);
  const noEst = render([windowAt(-180,-10,30),windowAt(1900,2000,2100)],base+30);
  assert.equal(noEst.rows.length,0);
  assert.equal(noEst.headline, 'No trains expected');
  assert.equal(noEst.detail, 'Next 30 minutes');
});
test('fresh empty crossing forecast distinguishes no trains from missing estimates', () => {
  for (const mode of ['live','degraded']) {
    const v=render([],base,{mode,validatedGateCycles:true});
    assert.equal(v.headline,'No trains expected');
    assert.equal(v.detail,'Next 30 minutes');
    assert.equal(v.bands.length,0);
    assert.equal(v.rows.length,0);
  }
  for (const mode of ['unavailable','partial']) {
    const v=render([],base,{mode,validatedGateCycles:true});
    assert.equal(v.headline,'No forecast available');
  }
  const unresolved=render([],base,{mode:'degraded',conflicts:['missing movement'],validatedGateCycles:true});
  assert.equal(unresolved.headline,'No forecast available');
});
test('limited coverage still shows the schedule and does not give confident trip advice', () => {
  const partial = render([windowAt(-135, 60, 120)], base, {mode:'partial'});
  assert.equal(partial.headline, 'Delay possible now');
  assert.equal(partial.rows.length,1);
  assert.doesNotMatch(partial.listed,/missing|uncertain/);
  const unresolved = render([windowAt(-135, 60, 120)], base, {conflicts:['uncertain'], minutes:0});
  assert.equal(unresolved.headline, 'Delay possible now');
  assert.equal(unresolved.rows.length,1);
  assert.doesNotMatch(unresolved.listed,/missing|uncertain/);
  const limitedEmpty=render([],base,{conflicts:['uncertain']});
  assert.equal(limitedEmpty.headline,'No forecast available');
  assert.equal(limitedEmpty.rows.length,0);
});
test('multiple unresolved cycles do not add a separate banner', () => {
  const v=render([windowAt(60,240,300),windowAt(210,390,450),windowAt(600,780,840),windowAt(740,920,980)],base,
    {conflicts:['missing movement']});
  assert.equal(v.rows.length,2);
  assert.match(v.listed,/Around/);
  assert.doesNotMatch(v.listed,/uncertain|missing|reopening/i);
});
test('the schedule stays in the crossing card at all widths', () => {
  const card=html.split('<section class="panel forecast"')[1].split('<footer')[0];
  assert.match(card, /<\/select>[\s\S]*<section class="schedule"[\s\S]*id="windows"[\s\S]*<\/section>[\s\S]*id="updated"[\s\S]*<\/section>/);
  assert.ok(card.indexOf('id="timeline"')<card.indexOf('id="windows"'));
  assert.doesNotMatch(html,/grid-template-areas/);
});
test('there is one labelled native crossing selector with five in-order options', () => {
  assert.match(html, /<label for="crossing-select">Which crossing\?<\/label>/);
  assert.equal((html.match(/<select id="crossing-select"/g)||[]).length,1);
  assert.doesNotMatch(html,/data-crossing=/);
  const options=html.split('<select id="crossing-select"')[1].split('</select>')[0];
  assert.deepEqual([...options.matchAll(/<option value="([^"]+)"/g)].map(x=>x[1]),
    ['lansdowne','serpentine','sandymount','sydney','merrion']);
});
test('changing any crossing refreshes the forecast and saves the selection', () => {
  for(const id of ['lansdowne','serpentine','sandymount','sydney','merrion']){
    const initial=id==='serpentine'?'lansdowne':'serpentine';
    const v=render([],base,{select:id,saved:{crossing:initial},
      windowsByCrossing:{[id]:[windowAt(-75,65,125)]}});
    assert.equal(v.initial,initial);
    assert.equal(v.crossing,id);
    assert.equal(v.saved.crossing,id);
    assert.equal(v.headline,'Delay expected now');
    assert.equal(v.rows.length,1);
  }
});




test('first visit shows a usable crossing estimate without a trip or location permission', () => {
  const v = render([windowAt(-20,60,120)],base);
  assert.equal(v.headline,'Delay expected now');
  assert.equal(v.rows.length,1);
  assert.doesNotMatch(html,/Check my arrival|Clear preferences|navigator.geolocation|routing.openstreetmap.de/);
});
test('Share sends only the root HTTPS address, not query, fragment, or saved places', async () => {
  const sent=[];
  const v=render([],base,{
    page:'https://example.test/path?lat=53.3#private',
    browser:{share:async payload=>sent.push(payload)},
    saved:{points:{home:{lat:53.3,lon:-6.2}}}
  });
  await v.elements.get('share').onclick();
  assert.equal(JSON.stringify(sent),JSON.stringify([{title:'Crossing Watch',url:'https://example.test/'}]));
});
test('Share copies when native sharing is missing; cancelling does not copy', async () => {
  const copied=[];
  const clipboard={writeText:async value=>copied.push(value)};
  const v=render([],base,{page:'https://example.test/?trip=local',browser:{clipboard}});
  await v.elements.get('share').onclick();
  assert.deepEqual(copied,['https://example.test/']);
  assert.equal(v.elements.get('share-status').textContent,'Link copied.');
  const cancel=render([],base,{page:'https://example.test/',browser:{clipboard,share:async()=>{throw Object.assign(new Error(),{name:'AbortError'});}}});
  await cancel.elements.get('share').onclick();
  assert.equal(copied.length,1);
});
test('Share exposes copyable text if unavailable and is hidden in demo', async () => {
  const v=render([],base,{page:'https://example.test/extra'});
  await v.elements.get('share').onclick();
  assert.equal(v.elements.get('share-link').value,'https://example.test/');
  const demo=render([],base,{page:'https://example.test/?demo=1'});
  assert.equal(demo.elements.has('share'),false);
});
test('real startup renders the schedule and graph from the forecast API', async () => {
  const elements=Object.fromEntries([...html.split('<script>')[0].matchAll(/id="([^"]+)"/g)]
    .map(([,id])=>[id,element()]));
  const document={querySelectorAll:()=>[],createElement:element,addEventListener(){},
    getElementById:id=>elements[id]??null};
  const ctx=vm.createContext({document,URL,URLSearchParams,location:new URL('https://example.test/'),
    localStorage:{getItem:()=>null,setItem(){}},navigator:{},AbortController,setTimeout,clearTimeout,setInterval(){},
    Date:class extends Date {static now(){return base*1000;}},
    fetch:async (url,options)=>{
      assert.equal(url,'/api/forecast');
      assert.equal(options.cache,'no-store');
      return {ok:true,json:async()=>({mode:'live',fetched:base,windows:{serpentine:[windowAt(0,195,255)]}})};
    }});
  vm.runInContext(script,ctx);
  await new Promise(resolve=>setImmediate(resolve));
  assert.equal(elements.headline.textContent,'Delay expected now');
  assert.equal(elements.timeline.children.filter(n=>n.tag==='i').length,1);
  assert.equal(elements.timeline.children.find(n=>n.className==='chart-count').textContent,'1');
  assert.equal(elements.windows.children.length,1);
});
test('forecast fetch works with AbortController, even without AbortSignal.timeout', async () => {
  let got;
  const v=render([],base,{fetchImpl:async(url,options)=>{
    got=options; return {ok:true,json:async()=>({mode:'live'})};
  }});
  const value=await vm.runInContext("fetchDeadline('/api/forecast',{cache:'no-store'})",v.ctx);
  assert.equal(value.mode,'live');
  assert.equal(got.cache,'no-store');
  assert.ok(got.signal);
});
test('a failed refresh keeps a fresh plot and the original timestamp, then expires it', async () => {
  const view=render([windowAt(180,360,400)],base,{
    fetchImpl:async()=>{throw new Error('network failure');}
  });
  const {ctx,clock,elements}=view;
  clock.now+=30;
  await vm.runInContext('refresh()',ctx);
  assert.equal(elements.get('updated').textContent,'Updated 30s ago');
  assert.equal(elements.get('timeline').children.filter(n=>n.tag==='i').length,1);
  assert.match(elements.get('headline').textContent,/Next estimated delay/);

  clock.now=base+120;
  vm.runInContext('render()',ctx);
  assert.equal(elements.get('updated').textContent,'Last update · 120s ago');
  assert.equal(elements.get('timeline').children.filter(n=>n.tag==='i').length,1);
  assert.match(elements.get('headline').textContent,/Next estimated delay/);
  clock.now=base+300;
  vm.runInContext('render()',ctx);
  assert.equal(elements.get('headline').textContent,'No forecast available');
  assert.equal(elements.get('timeline').children.filter(n=>n.tag==='i').length,0);
});
test('failed startup is unavailable, and a successful refresh clears the warning', async () => {
  let payload;
  const {ctx,elements}=render([],base,{mode:'loading',fetchImpl:async()=>{
    if(!payload)throw new Error('network failure');
    return {ok:true,json:async()=>payload};
  }});
  await vm.runInContext('refresh()',ctx);
  payload={mode:'live',fetched:base,windows:{serpentine:[windowAt(180,360,400)]}};
  await vm.runInContext('refresh()',ctx);
  assert.equal(elements.get('timeline').children.filter(n=>n.tag==='i').length,1);
});
test('an upstream outage retains the earlier forecast without refreshing its timestamp', async () => {
  let outage=false;
  const {ctx,elements}=render([windowAt(180,360,400)],base,{fetchImpl:async()=>{
    if(!outage)throw new Error('network failure');
    return {ok:true,json:async()=>({mode:'unavailable',fetched:base,windows:{}})};
  }});
  await vm.runInContext('refresh()',ctx);
  outage=true;
  await vm.runInContext('refresh()',ctx);
  assert.equal(elements.get('updated').textContent,'Last update · 0s ago');
  assert.equal(elements.get('timeline').children.filter(n=>n.tag==='i').length,1);
});
test('a cw3.1 empty live feed clears the previous road forecast', async () => {
  let seq=0;
  const {ctx,elements}=render([],base,{mode:'loading',fetchImpl:async()=>{
    seq++;
    if(seq>2)throw new Error('network failure');
    return {ok:true,json:async()=>seq===1
      ? {mode:'live',forecastModel:'cw3.1',fetched:base,windows:{serpentine:[windowAt(180,360,400)]}}
      : {mode:'unavailable',forecastModel:'cw3.1',fetched:base+1,windows:{}}};
  }});
  await vm.runInContext('refresh()',ctx);
  assert.equal(elements.get('timeline').children.filter(n=>n.tag==='i').length,1);
  await vm.runInContext('refresh()',ctx);
  await vm.runInContext('refresh()',ctx);
  assert.equal(elements.get('timeline').children.filter(n=>n.tag==='i').length,0);
  assert.doesNotMatch(elements.get('headline').textContent,/clear|open/i);
});
test('a modeled three-train cycle shows three trains and its own graph color', () => {
  const x={...windowAt(0,195,255), nominalCount:3, trains:[
    {direction:'S',kind:'Intercity'}, {direction:'N',kind:'DART'}, {direction:'S',kind:'DART'}
  ]};
  const v=render([x],base);
  assert.equal(v.rows.length,1);
  assert.match(v.listed,/3 trains/);
  assert.equal(v.counts[0].textContent,'3');
  assert.equal(v.bands[0].dataset.trains,'3');
});
test('the footer omits display mode and diagnostic links but keeps a forecast disclaimer', () => {
  const footer = html.match(/<footer[\s\S]*?<\/footer>/)[0];
  assert.doesNotMatch(footer, /Always obey crossing signals|>Demo<|>Live<|Feed diagnostics/);
  assert.match(html, /Estimates from train data, not live barrier status/);
});

test('legacy pending hints do not add standalone markers or duplicate projected trains', () => {
  const x={...windowAt(40,235,295),trains:[{id:'carried',basis:'Projected from last train movement'}]};
  const v=render([x],base,{conflicts:['carried','unplaced'],timingPending:[
    {id:'carried',start:base+90,end:base+210},{id:'unplaced',start:base+390,end:base+450}
  ]});
  assert.deepEqual(v.bands.map(n=>n.dataset.trains),['1']);
  assert.deepEqual(v.counts.map(n=>n.textContent),['1']);
  assert.equal(v.elements.get('timeline').children.some(n=>n.className==='chart-train'),false);
  assert.doesNotMatch(html,/Unconfirmed train|chart-unconfirmed-key/);
});

test('overlapping slots may identify distinct trains without promising one continuous closure', () => {
  const slot=(s,e,id)=>({...windowAt(s,e,e+60),trains:[{id}]});
  const v=render([slot(0,195,'one'),slot(160,420,'two'),slot(405,643,'two')],base);
  assert.equal(v.rows.length,1);
  assert.match(v.listed,/Around.*2 trains expected/);
  assert.doesNotMatch(v.listed,/ – /);
  assert.equal(v.bands.filter(n=>n.className==='chart-band overlap').length,1);
});

test('outage fallback shows the last forecast without promising a live wait', () => {
  const v=render([windowAt(0,195,255),windowAt(350,560,620)],base,{mode:'cached',minutes:1});
  assert.equal(v.headline,'Delay possible now');
  assert.equal(v.elements.get('updated').textContent,'Last update · 0s ago');
  assert.equal(v.rows.length,2);
  assert.doesNotMatch(v.headline,/wait|no delay/i);
  v.clock.now=base+234;
  vm.runInContext('render()',v.ctx);
  assert.equal(v.elements.get('windows').children.length,1);
  assert.equal(v.elements.get('updated').textContent,'Last update · 234s ago');
  v.clock.now=base+300;
  vm.runInContext('render()',v.ctx);
  assert.equal(v.elements.get('windows').children.length,0);
  assert.equal(v.elements.get('headline').textContent,'No forecast available');
});

test('forecast failures schedule short, bounded foreground retries', () => {
  const {ctx}=render([],base);
  const timers=[];
  ctx.setTimeout=(fn,delay)=>{timers.push(delay);return 1;};
  vm.runInContext('queueForecastRetry(); forecastRetryTimer=null; queueForecastRetry(); forecastRetryTimer=null; queueForecastRetry()',ctx);
  assert.deepEqual(timers,[4000,8000]);
});

test('a clipped edge retains the count without widening the delay bar', () => {
  const v=render([windowAt(-170,5,90),windowAt(1795,1965,2025)],base);
  assert.deepEqual(v.counts.map(n=>[n.textContent,n.className]),[['1','chart-count compact'],['1','chart-count compact']]);
  assert.deepEqual(v.bands.map(n=>Math.round(parseFloat(n.style.width)*18)),[5,5]);
  assert.ok(v.counts.every(n=>n.style.left.startsWith('clamp(4px')));
});

test('the Serpentine edge shows a single outlined cluster with the same count as its row', () => {
  const make=(s,e,ids)=>({...windowAt(s,e,e+60),trains:ids.map(id=>({id}))});
  const v=render([make(1440,1635,['prior']),make(1655,1858,['south','north']),make(1696,1891,['next']),make(1911,2080,['outside'])],base);
  assert.equal(v.rows.length,2);
  assert.match(v.rows[1].children.at(-1).children.find(n=>n.className==='window-trains').textContent,/^3 trains expected$/);
  assert.deepEqual(v.bands.map(n=>n.className),['chart-band','chart-band overlap']);
  assert.equal(v.bands[1].dataset.trains,undefined);
  assert.deepEqual(v.counts.map(n=>n.textContent),['1','3']);
  assert.equal(Math.round(parseFloat(v.bands[1].style.width)*18),145);
});

test('a same-train near-now revision does not imply the delay has gone away', async () => {
  const prior={...windowAt(-75,105,165),trains:[{id:'one'}]};
  const latest={...windowAt(45,225,285),trains:[{id:'one'}]};
  const v=render([prior],base-46,{fetchImpl:async()=>({ok:true,json:async()=>({mode:'live',fetched:base-28,windows:{serpentine:[latest]}})})});
  v.clock.now=base;
  await vm.runInContext('refresh()',v.ctx);
  assert.equal(v.elements.get('headline').textContent,'Delay possible now');
  const band=v.elements.get('timeline').children.find(e=>e.tag==='i');
  assert.equal(Math.round(parseFloat(band.style.left)*18),45,'the plot still shows the revised forecast');
});
test('a different train or a credible break does not inherit the previous delay', () => {
  const v=render([],base);
  v.ctx.old={fetched:base-45,windows:{serpentine:[{...windowAt(-70,110,170),trains:[{id:'one'}]}]}};
  v.ctx.different={...windowAt(45,225,285),trains:[{id:'two'}]};
  v.ctx.breaking={...windowAt(15,195,255),estimatedBreakBefore:20,trains:[{id:'one'}]};
  v.ctx.stale={...v.ctx.old,fetched:base-121};
  assert.equal(vm.runInContext("revisedDelayStillPossible(old,[different],'serpentine',fetched)",v.ctx),false);
  assert.equal(vm.runInContext("revisedDelayStillPossible(old,[breaking],'serpentine',fetched)",v.ctx),false);
  assert.equal(vm.runInContext("revisedDelayStillPossible(stale,[breaking],'serpentine',fetched)",v.ctx),false);
});

test('forecast card has times, counts and one update line, without status badges or warning legends', () => {
  const part=html.split('<section class="panel forecast"')[1].split('<details')[0];
  assert.doesNotMatch(part,/id="feed"|chart-note|Reopening unclear|Unconfirmed train|Overlapping estimates|Limited train data/);
  assert.match(part,/id="updated"/);
  assert.match(part,/not live barrier status/);
});

test('timeline uses the printed minute scale without drawing fake bars for ticks', () => {
  assert.doesNotMatch(html,/\.chart-track::before/);
  assert.match(html,/Now<\/span><span>\+10 min<\/span><span>\+20 min<\/span><span>\+30 min/);
  const v=render([windowAt(1650,1800,1890)],base);
  assert.equal(v.bands.length,1);
});

test('the 3-train colour key is present even when no such closure is forecast', () => {
  const marker=html.match(/<span id="chart-triple-key"[^>]*>[^<]*<i[^>]*><\/i>3 trains<\/span>/)[0];
  assert.doesNotMatch(marker.split('>')[0],/hidden/);
  const v=render([windowAt(0,195,255)],base);
  assert.equal(v.rows.length,1);
  assert.doesNotMatch(html,/chart-overlap-key|Reopening unclear/);
});

test('the clock slides existing bands one second at a time without fetching or changing forecast time', () => {
  const v=render([windowAt(75,260,300)],base);
  const oldBand=v.bands[0], oldLabel=v.counts[0], sec=x=>Math.round(parseFloat(x)*18);
  for (const elapsed of [1,2,30,50,75,76]) {
    v.clock.now=base+elapsed;
    vm.runInContext('render()',v.ctx);
    const track=v.elements.get('timeline');
    assert.equal(track.children.find(n=>n.tag==='i'),oldBand);
    assert.ok(track.children.includes(oldLabel));
    assert.equal(sec(oldBand.style.left),Math.max(0,75-elapsed));
    assert.equal(sec(oldBand.style.width),260-Math.max(75,elapsed));
    assert.equal(v.elements.get('updated').textContent,`Updated ${elapsed}s ago`);
  }
});
test('a clock tick clips both edges and removes only expired bars', () => {
  const v=render([windowAt(-2,2,60),windowAt(1799,1900,1950)],base,{mode:'demo'});
  const [expiring,incoming]=v.bands, sec=x=>Math.round(parseFloat(x)*18);
  assert.equal(sec(incoming.style.width),1);
  v.clock.now=base+1;
  vm.runInContext('render()',v.ctx);
  assert.equal(sec(expiring.style.width),1);
  assert.equal(sec(incoming.style.width),2);
  v.clock.now=base+2;
  vm.runInContext('render()',v.ctx);
  assert.deepEqual(v.elements.get('timeline').children.filter(n=>n.tag==='i'),[incoming]);
  assert.equal(sec(incoming.style.width),3);
});
test('stable train IDs keep the same bar when an actual forecast revision changes times', () => {
  const w={...windowAt(120,260,300),trains:[{id:'one'}]};
  const v=render([w],base);
  const band=v.bands[0], label=v.counts[0];
  v.clock.now+=40;
  vm.runInContext("snap={...snap,fetched:now(),windows:{serpentine:[{...windows[0],start:windows[0].start+15}]}};render()",v.ctx);
  assert.equal(v.elements.get('timeline').children.find(n=>n.tag==='i'),band);
  assert.ok(v.elements.get('timeline').children.includes(label));
  assert.equal(Math.round(parseFloat(band.style.left)*18),95);
  assert.equal(v.elements.get('updated').textContent,'Updated 0s ago');
});

test('ten and twenty minute labels align to the plot rather than flex text widths', () => {
  assert.match(html,/\.chart-ticks span:first-child \{ left: 0; \}/);
  assert.match(html,/\.chart-ticks span:nth-child\(2\) \{ left: calc\(100% \/ 3\); transform: translateX\(-50%\); \}/);
  assert.match(html,/\.chart-ticks span:nth-child\(3\) \{ left: calc\(200% \/ 3\); transform: translateX\(-50%\); \}/);
  assert.match(html,/\.chart-ticks span:last-child \{ right: 0; \}/);
});
test('narrow phone, typical phone and desktop keep the same 30-minute scale as the clock advances', () => {
  for(const plotWidth of [272,324,622]){
    const v=render([windowAt(600,690,720),windowAt(1200,1290,1320)],base,{plotWidth});
    const px=x=>parseFloat(x)*plotWidth/100;
    const close=(a,b)=>assert.ok(Math.abs(a-b)<0.00001,`${a} != ${b}`);
    const starts=v.bands.map(n=>px(n.style.left));
    close(starts[0],plotWidth/3);
    close(starts[1],2*plotWidth/3);
    v.clock.now+=30;
    vm.runInContext('render()',v.ctx);
    for(const [i,n] of v.bands.entries()){
      close(starts[i]-px(n.style.left),plotWidth/60);
      close(px(n.style.width),plotWidth/20);
    }
    assert.equal(v.elements.get('updated').textContent,'Updated 30s ago');
  }
});

test('recent estimate expires at two minutes and stays out of current forecast bars', () => {
 const recent={id:'test',start:base-180,end:base-30};
 const v=render([windowAt(60,200,230)],base,{recent});
 assert.equal(v.elements.get('recent').classList.contains('hidden'),false);
 assert.equal(v.bands.length,1);
 v.clock.now+=90;vm.runInContext('render()',v.ctx);
 assert.equal(v.elements.get('recent').classList.contains('hidden'),true);
});
test('report stays editable across time ticks and submits only the two observed times and estimate ID',async () => {
 const recent={id:'test',start:base-180,end:base-30};
 const called=[];
 const v=render([],base,{recent,fetchImpl:async (url,options)=>{
   called.push([url,options.method,JSON.parse(options.body)]);
   return {ok:true,json:async()=>({saved:true})};
 }});
 v.elements.get('report-open').onclick();
 assert.equal(v.elements.get('report-form').classList.contains('hidden'),false);
 assert.match(v.elements.get('report-close').value,/^\d{2}:\d{2}$/);
 const old=v.elements.get('report-close').value;
 v.clock.now+=2;vm.runInContext('render()',v.ctx);
 assert.equal(v.elements.get('report-close').value,old);
 await v.elements.get('report-form').onsubmit({preventDefault(){}});
 assert.equal(called.length,1);assert.equal(called[0][0],'/api/closure-report');
 assert.equal(called[0][1],'POST');assert.equal(called[0][2].id,'test');
 assert.equal(called[0][2].closed,Math.floor(recent.start/60)*60);
 assert.equal(called[0][2].opened,Math.floor(recent.end/60)*60);
 assert.equal(v.elements.get('report-status').textContent,'Report saved.');
});
test('one migration preserves the crossing without copying old saved locations',()=>{
 const v=render([],base,{select:'merrion',saved:{crossing:'sydney',points:{home:{lat:53,lon:-6}}}});
 assert.equal(v.initial,'sydney');
 assert.deepEqual(JSON.parse(v.storage.get('crossingwatch.v4')).points,{home:{lat:53,lon:-6}});
 assert.equal(v.storage.get('crossingwatch.crossing'),'merrion');
});
test('observed Dublin minutes resolve around midnight and across the repeated hour',()=>{
 const v=render([],base);
 const ref=Date.parse('2026-12-09T00:01:30Z')/1000;
 assert.equal(vm.runInContext(`observedMinute('23:59',${ref})`,v.ctx),Date.parse('2026-12-08T23:59:00Z')/1000);
 const repeated=Date.parse('2026-10-25T01:03:00Z')/1000;
 assert.equal(vm.runInContext(`observedMinute('01:02',${repeated})`,v.ctx),Date.parse('2026-10-25T01:02:00Z')/1000);
});

test('forecasts auto-refresh while visible without a manual button',()=>{
  assert.doesNotMatch(html,/id="refresh"|>Refresh<\/button>/);
  assert.match(script,/setInterval\(\(\)=>\{if\(!document\.hidden\)\{if\(!demo\)refresh\(\);else render\(\)\}\},15000\)/);
  assert.match(script,/visibilitychange.*render\(\);refresh\(\)/);
});

test('native time pickers stay inside their columns and stack on narrow phones',()=>{
  const rule=html.match(/\.report-times input\[type="time"\] \{([^}]+)\}/)[1];
  assert.match(rule,/display:\s*block;.*width:\s*100%;.*min-width:\s*0;.*max-width:\s*100%;/s);
  assert.match(rule,/box-sizing:\s*border-box;\s*padding:\s*0;/);
  assert.match(html,/@media \(max-width: 360px\)\s*\{\s*\.report-times\s*\{\s*grid-template-columns: minmax\(0, 1fr\);/);
  assert.equal((html.match(/<input id="report-(?:close|reopen)" type="time" required>/g)||[]).length,2);
});

const cw31Slot=(s,e,ids,estimatedBreakBefore=0)=>({...windowAt(s,e,e),
  riskStart:base+s,trains:ids.map(id=>({id})),estimatedBreakBefore});

test('touching cw3.1 windows show one purple two-train closure, without a divider', () => {
  const first=cw31Slot(-15,45,['A']), next=cw31Slot(45,268,['B']);
  const v=render([first,next],base);
  assert.equal(v.rows.length,1);
  assert.deepEqual(v.counts.map(n=>n.textContent),['2']);
  assert.deepEqual(v.bands.map(n=>[n.className,n.dataset.trains,n.style.clipPath]),[
    ['chart-band','2','']
  ]);
  assert.match(html,/\.chart-band\[data-trains="2"\][^}]*background: var\(--pair-band\)/);
  assert.match(v.listed,/2 trains/);
  assert.doesNotMatch(v.listed,/Around|trains expected/);
  assert.equal(v.detail,'Estimated until '+vm.runInContext('fmt('+next.end+')',v.ctx)+'.');
  const atBoundary=render([first,next],base+45);
  assert.equal(atBoundary.headline,'Delay expected now');
  assert.deepEqual(atBoundary.counts.map(n=>n.textContent),['2']);
});

test('touching windows count unique trains across the complete chain', () => {
  const windows=[cw31Slot(20,40,['A','B']),cw31Slot(40,90,['A']),cw31Slot(90,180,['C'])];
  const v=render(windows,base);
  assert.equal(v.rows.length,1);
  assert.deepEqual(v.bands.map(n=>n.dataset.trains),['3']);
  assert.match(v.listed,/3 trains/);
  const four=render([...windows,cw31Slot(180,240,['D'])],base);
  assert.deepEqual(four.counts.map(n=>n.textContent),['4']);
  assert.match(four.listed,/4 trains/);
});

test('a positive gap stays open in the forecast instead of extending the current closure', () => {
  const first=cw31Slot(-15,45,['A']), next=cw31Slot(46,268,['B'],1);
  const v=render([first,next],base,{plotWidth:300});
  assert.equal(v.rows.length,2);
  assert.deepEqual(v.bands.map(n=>n.dataset.trains),['1','1']);
  assert.match(v.bands[0].style.clipPath,/inset\(0 [1-9]/);
  assert.match(v.bands[1].style.clipPath,/[1-9]\d*(?:\.\d+)?px\)$/);
  assert.equal(v.bands[1].style.left,46/1800*100+'%');
  assert.equal(v.detail,'Estimated until '+vm.runInContext('fmt('+first.end+')',v.ctx)+'.');
  assert.equal(render([first,next],base+45).headline,'Short break estimated');
});

test('a 29-second opening keeps its natural gap while a separate zero-gap pair is purple', () => {
  const v=render([cw31Slot(453,608,['A']),cw31Slot(637,808,['B'],29),
    cw31Slot(1051,1210,['C']),cw31Slot(1210,1336,['D'])],base,{plotWidth:300});
  assert.deepEqual(v.bands.map(n=>[n.dataset.trains,n.style.clipPath]),[['1',''],['1',''],['2','']]);
  assert.equal(v.rows.length,3);
  assert.equal(v.bands[1].style.left,637/1800*100+'%');
});

const unsupportedSlot=(a,b)=>({...cw31Slot(a,b,[]), trains:[],
  candidateTrains:['up','down','third'].map(id=>({id})), nominalCount:0, gateForecastUnavailable:true});

test('a missing forecast never changes the 30-minute chart scale or hides a later closure', () => {
  const block=unsupportedSlot(620,880);
  const closed=cw31Slot(100,300,['x','y']);
  const later=cw31Slot(910,1100,['z']);
  const v=render([closed,block,later],base,{validatedGateCycles:true,plotWidth:272});
  assert.equal(v.rows.length,2);
  assert.deepEqual(v.counts.map(n=>n.textContent),['2','1']);
  assert.deepEqual(v.bands.map(n=>n.dataset.trains),['2','1']);
  assert.deepEqual(v.bands.map(n=>n.style.left),[100/1800*100+'%',910/1800*100+'%']);
  assert.doesNotMatch(html,/repeating-linear-gradient|no-gate-forecast/);
  assert.match(html,/Next 30 min · Dublin time/);
});

test('missing current forecast does not claim an opening or hide later supported bars', () => {
  const v=render([unsupportedSlot(-20,260),cw31Slot(280,480,['next'])],base,{mode:'degraded',validatedGateCycles:true});
  assert.equal(v.headline,'Next estimated delay: '+vm.runInContext('fmt('+(base+280)+')',v.ctx));
  assert.doesNotMatch(v.headline,/open|clear/i);
  assert.equal(v.detail,'');
  assert.equal(v.rows.length,1);
  assert.deepEqual(v.bands.map(n=>n.dataset.trains),['1']);
  assert.equal(v.bands[0].style.left,280/1800*100+'%');
  assert.equal(v.elements.get('timeline').attributes['aria-disabled'],'false');
});

test('an entirely unsupported interval is not a no-delay forecast', () => {
  const v=render([unsupportedSlot(10,1830)],base,{validatedGateCycles:true});
  assert.equal(v.headline,'No forecast available');
  assert.equal(v.bands.length,0);
  assert.equal(v.rows.length,0);
});

test('validated gate cycles preserve a real 20-second gap on a narrow phone', () => {
  const v=render([cw31Slot(-15,45,['A']),cw31Slot(65,268,['B'],20)],base,{validatedGateCycles:true,plotWidth:272});
  assert.equal(v.rows.length,2);
  assert.deepEqual(v.bands.map(n=>n.dataset.trains),['1','1']);
  const seconds=p=>Math.round(Number.parseFloat(p)*18);
  assert.equal(seconds(v.bands[1].style.left)-seconds(v.bands[0].style.width),20);
});
