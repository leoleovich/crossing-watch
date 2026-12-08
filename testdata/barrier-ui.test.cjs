const { readFileSync } = require('node:fs');
const { join } = require('node:path');
const test = require('node:test');
const assert = require('node:assert/strict');
const vm = require('node:vm');

const html=readFileSync(join(__dirname, '..', 'index.html'), 'utf8');
const script = html.split('<script>')[1].split('</script>')[0];
const startup = "$('refresh').onclick=refresh;persist();selectUI();refresh();";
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
    append(...children) { this.children.push(...children); }
  };
}
function render(windows, now, { minutes, mode = 'live', click, select, saved, windowsByCrossing, conflicts, timingPending, page = 'http://localhost/', browser = {}, fetchImpl } = {}) {
  const elements = new Map();
  const buttons = [...html.matchAll(/<button[^>]*data-(mode|origin)="([^"]+)"/g)]
    .map(([, key, value]) => {const el=element('button'); el.dataset[key]=value; return el;});
  const document = {
    querySelectorAll: selector => buttons.filter(b => b.dataset[selector.slice(6,-1)]),
    createElement: element,
    getElementById(id) { if(!elements.has(id)) elements.set(id, element()); return elements.get(id); }
  };
  const storage = new Map(saved ? [['crossingwatch.v4',JSON.stringify(saved)]] : []);
  const clock={now};
  const ctx = vm.createContext({
    localStorage: {getItem:key=>storage.get(key),setItem:(key,value)=>storage.set(key,value)},
    document, URL, URLSearchParams, location: new URL(page), navigator: browser,
    AbortController, setTimeout, clearTimeout, fetch: fetchImpl,
    Date: class extends Date { static now() { return clock.now*1000; } },
    windows, minutes, mode, windowsByCrossing, conflicts, timingPending, fetched: now
  });
  vm.runInContext(methods + `
    snap={mode, fetched, windows:windowsByCrossing??{serpentine:windows},crossingConflicts:{serpentine:conflicts},timingPending:{serpentine:timingPending}};
    if (minutes !== undefined) {pref.mode='manual'; pref.minutes.serpentine=minutes;}
    selectUI();
  `, ctx);
  const picker=elements.get('crossing-select');
  const initial=picker.value;
  if(select){picker.value=select; picker.onchange({currentTarget:picker});}
  if (click) buttons.find(b => b.dataset[click[0]]===click[1]).onclick();
  const text = n => [n.textContent, ...n.children.map(text)].join(' ');
  return {
    buttons, elements, ctx, clock, initial, crossing: picker.value, saved: JSON.parse(storage.get('crossingwatch.v4')||'null'),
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
  assert.equal(v.headline, 'Timing uncertain');
});
test('an arrival exactly at the nominal end is not a nominal wait', () => {
  const v = render([windowAt(-135, 60, 120)], base, {minutes:1});
  assert.equal(v.headline, 'Timing uncertain');
});
test('a modeled reopening has one plain-language break label', () => {
  const second={...windowAt(215,430,490),estimatedBreakBefore:20};
  const v=render([windowAt(0,195,255),second],base);
  assert.equal(v.rows.length,2);
  assert.match(v.listed,/Estimated 20-second break before this delay/);
  assert.equal(v.headline,'Delay expected now');
  assert.match(v.detail,/Estimated until/);
  const seconds = p=>Math.round(Number.parseFloat(p)*18);
  assert.deepEqual(v.bands.map(n=>[seconds(n.style.left),seconds(n.style.width)]),[[0,195],[215,215]]);
  assert.ok(v.bands.every(n=>n.className==='chart-band'));
  assert.equal(v.elements.get('chart-note').classList.contains('hidden'),true);
});
test('an active estimated break is not advertised as open', () => {
  const second={...windowAt(215,430,490),estimatedBreakBefore:20};
  const v=render([windowAt(0,195,255),second],base+200);
  assert.equal(v.headline,'Short break estimated');
  assert.doesNotMatch(v.detail,/gates open|safe/i);
  const trip=render([windowAt(0,195,255),second],base+140,{minutes:1});
  assert.equal(trip.headline,'Short break estimated');
  assert.match(trip.detail,/Timing may change/);
});
test('conflicting times show no combined end, wait countdown, or unearned break', () => {
  const v=render([windowAt(0,195,255),windowAt(160,420,480),windowAt(405,643,703)],base,{minutes:1});
  assert.equal(v.rows.length,1);
  assert.equal(v.headline,'Delay possible at your arrival');
  assert.equal(v.detail,'');
  assert.equal(v.elements.get('chart-note').classList.contains('hidden'),true);
  assert.doesNotMatch(v.listed,/uncertain|reopening/i);
  assert.doesNotMatch(v.listed,/ – |second break/);
  assert.equal(v.bands.filter(n=>n.className==='chart-band overlap').length,1);
  assert.match(v.bands.find(n=>n.className==='chart-band overlap').title,/reopening between trains isn’t estimated/);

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
  assert.equal(v.elements.get('chart-arrival-key').classList.contains('hidden'),false);
  const bad=render([windowAt(0,200,240)],base,{mode:'unavailable'});
  assert.equal(bad.bands.length,0);
  assert.equal(bad.elements.get('timeline').attributes['aria-disabled'],'true');
});
test('a single predicted cycle still gives an estimated wait', () => {
  const v=render([windowAt(0,195,255)],base,{minutes:1});
  assert.equal(v.headline,'Possible wait ~3 min');
  assert.equal(v.rows.length,1);
});
test('no expired estimates or estimates beyond thirty minutes appear in the display', () => {
  const v = render([windowAt(-180, -10, 30),windowAt(1800,2000,2100)], base+30);
  const noEst = render([windowAt(-180,-10,30),windowAt(1900,2000,2100)],base+30);
  assert.equal(noEst.rows.length,0);
  assert.equal(noEst.headline, 'No delay estimated');
});
test('limited coverage still shows the schedule and does not give confident trip advice', () => {
  const partial = render([windowAt(-135, 60, 120)], base, {mode:'partial'});
  assert.equal(partial.headline, 'Delay possible now');
  assert.equal(partial.rows.length,1);
  assert.match(partial.elements.get('chart-note').textContent, /Feed coverage is limited/);
  assert.doesNotMatch(partial.listed,/missing|uncertain/);
  const unresolved = render([windowAt(-135, 60, 120)], base, {conflicts:['uncertain'], minutes:0});
  assert.equal(unresolved.headline, 'Arrival timing uncertain');
  assert.equal(unresolved.elements.get('feed').textContent, 'Live train data');
  assert.equal(unresolved.rows.length,1);
  assert.equal(unresolved.elements.get('chart-unconfirmed-key').classList.contains('hidden'),true);
  assert.doesNotMatch(unresolved.listed,/missing|uncertain/);
  const limitedEmpty=render([],base,{conflicts:['uncertain']});
  assert.equal(limitedEmpty.headline,'Timing uncertain');
  assert.match(limitedEmpty.listed,/No reliable estimate/);
  assert.equal(limitedEmpty.elements.get('chart-note').classList.contains('hidden'),true);
});
test('multiple unresolved cycles do not add a separate banner', () => {
  const v=render([windowAt(60,240,300),windowAt(210,390,450),windowAt(600,780,840),windowAt(740,920,980)],base,
    {conflicts:['missing movement']});
  assert.equal(v.rows.length,2);
  assert.match(v.listed,/Around/);
  assert.doesNotMatch(v.listed,/uncertain|missing|reopening/i);
  assert.equal(v.elements.get('chart-note').classList.contains('hidden'),true);
});
test('the schedule stays in the crossing card at all widths, above optional arrival settings', () => {
  const card=html.split('<section class="panel forecast"')[1].split('<details class="panel journey"')[0];
  assert.match(card, /<\/select>[\s\S]*<section class="schedule"[\s\S]*id="windows"[\s\S]*<\/section>[\s\S]*id="refresh"[\s\S]*<\/section>/);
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
test('switching crossing recalls its own manual travel time', () => {
  const v=render([],base,{select:'merrion',saved:{
    crossing:'serpentine',mode:'manual',minutes:{serpentine:3,merrion:9}
  }});
  assert.equal(v.elements.get('minutes').value,9);
  assert.match(v.elements.get('arrival').textContent,/ · 9 min$/);
  assert.equal(v.saved.minutes.serpentine,3);
});
test('Manual mode shows travel time and hides the origin controls', () => {
  const v=render([],base,{click:['mode','manual']});
  assert.equal(v.elements.get('manualPanel').classList.contains('hidden'),false);
  assert.equal(v.elements.get('originPanel').classList.contains('hidden'),true);
});


test('first visit shows a usable crossing estimate without a trip or location permission', () => {
  const v = render([windowAt(-20,60,120)],base);
  assert.equal(v.headline,'Delay expected now');
  assert.equal(v.rows.length,1);
  assert.equal(v.elements.get('arrival').classList.contains('hidden'),true);
  assert.match(html, /<details class="panel journey" id="journey">/);
  assert.ok(html.indexOf('id="schedule-label"')<html.indexOf('id="journey"'));
  assert.equal(v.elements.get('minutes').value,'');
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
  assert.equal(elements.get('feed').textContent,'Reconnecting…');
  assert.equal(elements.get('updated').textContent,'Updated 30s ago');
  assert.equal(elements.get('timeline').children.filter(n=>n.tag==='i').length,1);
  assert.match(elements.get('headline').textContent,/Next estimated delay/);

  clock.now=base+120;
  vm.runInContext('render()',ctx);
  assert.equal(elements.get('feed').textContent,'Last forecast');
  assert.equal(elements.get('updated').textContent,'Updated 120s ago');
  assert.equal(elements.get('timeline').children.filter(n=>n.tag==='i').length,1);
  assert.equal(elements.get('headline').textContent,'Showing the last forecast');
  clock.now=base+300;
  vm.runInContext('render()',ctx);
  assert.equal(elements.get('feed').textContent,'Train data unavailable');
  assert.equal(elements.get('headline').textContent,'No reliable forecast');
  assert.equal(elements.get('timeline').children.filter(n=>n.tag==='i').length,0);
});
test('failed startup is unavailable, and a successful refresh clears the warning', async () => {
  let payload;
  const {ctx,elements}=render([],base,{mode:'loading',fetchImpl:async()=>{
    if(!payload)throw new Error('network failure');
    return {ok:true,json:async()=>payload};
  }});
  await vm.runInContext('refresh()',ctx);
  assert.equal(elements.get('feed').textContent,'Train data unavailable');
  payload={mode:'live',fetched:base,windows:{serpentine:[windowAt(180,360,400)]}};
  await vm.runInContext('refresh()',ctx);
  assert.equal(elements.get('feed').textContent,'Live train data');
  assert.equal(elements.get('timeline').children.filter(n=>n.tag==='i').length,1);
});
test('an upstream outage retains the earlier forecast without refreshing its timestamp', async () => {
  let outage=false;
  const {ctx,elements}=render([windowAt(180,360,400)],base,{fetchImpl:async()=>{
    if(!outage)throw new Error('network failure');
    return {ok:true,json:async()=>({mode:'unavailable',fetched:base,windows:{}})};
  }});
  await vm.runInContext('refresh()',ctx);
  assert.equal(elements.get('feed').textContent,'Reconnecting…');
  outage=true;
  await vm.runInContext('refresh()',ctx);
  assert.equal(elements.get('feed').textContent,'Last forecast');
  assert.equal(elements.get('updated').textContent,'Updated 0s ago');
  assert.equal(elements.get('timeline').children.filter(n=>n.tag==='i').length,1);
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
  assert.equal(v.elements.get('chart-triple-key').classList.contains('hidden'),false);
  assert.equal(render([windowAt(0,195,255)],base).elements.get('chart-triple-key').classList.contains('hidden'),true);
});
test('the footer omits display mode and diagnostic links but keeps a forecast disclaimer', () => {
  const footer = html.match(/<footer[\s\S]*?<\/footer>/)[0];
  assert.doesNotMatch(footer, /Always obey crossing signals|>Demo<|>Live<|Feed diagnostics/);
  assert.match(html, /Estimates from train data, not live barrier status/);
});

test('a dashed train occupies its last estimated spot until revised or off the timeline', () => {
  const hint={id:'one',start:base+90,end:base+210,station:'LDWNE'};
  const v=render([],base,{conflicts:['one'],timingPending:[hint]});
  const markers=()=>v.elements.get('timeline').children.filter(n=>n.className.split(' ').includes('chart-train'));
  assert.equal(markers().length,1);
  assert.equal(Math.round(parseFloat(markers()[0].style.left)*18),150);
  assert.match(markers()[0].title,/last seen at Lansdowne Road/);
  assert.equal(v.elements.get('chart-unconfirmed-key').classList.contains('hidden'),false);
  assert.match(html, /class="chart-key"[^\n]*Unconfirmed train/);
  assert.equal(v.rows.length,0);
  vm.runInContext('snap.timingPending.serpentine[0]={id:"one", start:fetched+210, end:fetched+330}; render()',v.ctx);
  assert.equal(Math.round(parseFloat(markers()[0].style.left)*18),270);
  v.clock.now=base+300;
  vm.runInContext('snap.fetched=fetched+300; render()',v.ctx);
  assert.equal(markers().length,0); // Never move a past ETA to Now.
  assert.equal(v.elements.get('chart-unconfirmed-key').classList.contains('hidden'),true);
  vm.runInContext('snap.crossingConflicts.serpentine=[]; render()',v.ctx);
  assert.equal(markers().length,0);
  assert.equal(v.elements.get('chart-unconfirmed-key').classList.contains('hidden'),true);
});
test('missing or out-of-range estimates never fabricate a marker', () => {
  const v=render([],base,{conflicts:['one','later'],timingPending:[{id:'one',station:'SMONT'},{id:'later',start:base+1840,end:base+1900}]});
  assert.equal(v.elements.get('timeline').children.some(n=>n.className==='chart-train'),false);
  assert.equal(v.elements.get('chart-unconfirmed-key').classList.contains('hidden'),true);
  assert.notEqual(v.headline,'No delay estimated');
});

test('multiple pending markers remain distinct from the train count per closure', () => {
  const hints=[{id:'one',start:base+90,end:base+210},{id:'two',start:base+210,end:base+330},{id:'three',start:base+360,end:base+480}];
  const v=render([windowAt(600,150,45)],base,{conflicts:hints.map(h=>h.id),timingPending:hints});
  assert.equal(v.elements.get('timeline').children.filter(n=>n.className==='chart-train').length,3);
  assert.equal(v.elements.get('chart-unconfirmed-key').classList.contains('hidden'),false);
  assert.doesNotMatch(html, /id="pending-row"|Timing updates pending/);
  assert.match(v.listed,/1 train/);
});

test('a known train with a forecast slot gets one solid bar and no duplicate dashed marker', () => {
  const x={...windowAt(40,235,295),trains:[{id:'one'},{id:'two'}]};
  const v=render([x],base,{conflicts:['one','two','unplaced'],timingPending:[
    {id:'one',start:base+90,end:base+210},{id:'two',start:base+100,end:base+220},{id:'unplaced',start:base+390,end:base+450}
  ]});
  assert.deepEqual(v.bands.map(n=>n.dataset.trains),['2']);
  assert.deepEqual(v.counts.map(n=>n.textContent),['2']);
  assert.equal(v.elements.get('timeline').children.filter(n=>n.className==='chart-train').length,1);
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
  assert.equal(v.headline,'Showing the last forecast');
  assert.equal(v.elements.get('feed').textContent,'Last forecast');
  assert.equal(v.rows.length,2);
  assert.doesNotMatch(v.headline,/wait|no delay/i);
  v.clock.now=base+234;
  vm.runInContext('render()',v.ctx);
  assert.equal(v.elements.get('windows').children.length,1);
  assert.equal(v.elements.get('updated').textContent,'Updated 234s ago');
  v.clock.now=base+300;
  vm.runInContext('render()',v.ctx);
  assert.equal(v.elements.get('windows').children.length,0);
  assert.equal(v.elements.get('headline').textContent,'No reliable forecast');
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
  assert.equal(v.elements.get('chart-overlap-key').classList.contains('hidden'),false);
  assert.equal(v.elements.get('chart-triple-key').classList.contains('hidden'),true);
});
